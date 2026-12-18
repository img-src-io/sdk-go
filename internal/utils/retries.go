package utils

import (
	"context"
	"errors"
	"io"
	"math"
	"math/rand"
	"net"
	"net/http"
	"net/http/httptrace"
	"net/url"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/img-src-io/sdk-go/retry"
)

// IETF RFC 7231 4.2 safe and idempotent HTTP methods for connection retries
var idempotentHTTPMethods = []string{
	http.MethodDelete,
	http.MethodGet,
	http.MethodHead,
	http.MethodOptions,
	http.MethodPut,
}

// Retry runs operation, retrying per cfg while retryable reports true for the
// response or the operation fails with a retryable connection error. When the
// retries run out on a retryable response, that response is returned with a
// nil error so the caller can report it.
func Retry(ctx context.Context, cfg *retry.Config, retryable func(*http.Response) bool, operation func() (*http.Response, error)) (*http.Response, error) {
	if cfg.Strategy != "backoff" || cfg.Backoff == nil {
		return operation()
	}

	var resp *http.Response

	err := retryWithBackoff(ctx, cfg.Backoff, func() error {
		if resp != nil {
			// Drain a little so the connection can be reused.
			_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4<<10))
			_ = resp.Body.Close()
			resp = nil
		}

		select {
		case <-ctx.Done():
			return retry.Permanent(ctx.Err())
		default:
		}

		res, err := operation()
		if err != nil {
			if !cfg.RetryConnectionErrors {
				return retry.Permanent(err)
			}
			return retryableConnectionError(err)
		}

		resp = res
		if retryable(res) {
			return retry.TemporaryFromResponse("request failed", res)
		}
		return nil
	})

	if err != nil && !retry.IsTemporaryError(err) {
		return nil, err
	}

	return resp, nil
}

// notSentError wraps a transport error that came before net/http had a
// connection for the request, so the request never left the client.
type notSentError struct{ err error }

func (e *notSentError) Error() string { return e.err.Error() }
func (e *notSentError) Unwrap() error { return e.err }

// Do sends req with do. When net/http fails before it has a connection for
// req (a dial, TLS handshake or proxy failure, or a client timeout during
// any of them), the error is marked so that the retry loop knows the request
// was never sent. A client that is not built on net/http fires no trace
// hooks, and its errors stay unmarked.
func Do(do func(*http.Request) (*http.Response, error), req *http.Request) (*http.Response, error) {
	var gettingConn, gotConn atomic.Bool
	trace := &httptrace.ClientTrace{
		GetConn: func(string) { gettingConn.Store(true) },
		GotConn: func(httptrace.GotConnInfo) { gotConn.Store(true) },
	}
	res, err := do(req.WithContext(httptrace.WithClientTrace(req.Context(), trace)))
	if err != nil && gettingConn.Load() && !gotConn.Load() {
		return nil, &notSentError{err}
	}
	return res, err
}

// retryableConnectionError returns err unchanged if a retry may help and
// wraps it as permanent otherwise. A failed dial, a temporary DNS failure,
// or a timeout, EOF or reset before net/http had a connection (see Do) never
// sent the request, so it is retried for every method. Any
// other failure may come after the server acted on the request: POST, which
// creates something, is not retried then, and broken connections are
// retried only for idempotent methods.
func retryableConnectionError(err error) error {
	urlError := new(url.Error)
	if !errors.As(err, &urlError) {
		return retry.Permanent(err)
	}

	// An unknown host stays unknown; other DNS and dial failures may pass.
	var dnsErr *net.DNSError
	if errors.As(err, &dnsErr) {
		if dnsErr.IsTemporary || dnsErr.IsTimeout {
			return err
		}
		return retry.Permanent(err)
	}
	var opErr *net.OpError
	if errors.As(err, &opErr) && opErr.Op == "dial" {
		return err
	}

	// An unsent request is safe to retry for every method, but only a
	// transient failure is worth it: a certificate or proxy authentication
	// error fails the same way next time.
	var notSent *notSentError
	sent := !errors.As(err, &notSent)

	// http.Client sets Op to the method, as in "Post".
	method := strings.ToUpper(urlError.Op)
	if sent && method == http.MethodPost {
		return retry.Permanent(err)
	}
	if urlError.Timeout() {
		return err
	}
	if sent && !slices.Contains(idempotentHTTPMethods, method) {
		return retry.Permanent(err)
	}
	msg := err.Error()
	if errors.Is(urlError.Err, io.EOF) || strings.Contains(msg, "broken pipe") || strings.Contains(msg, "connection reset") {
		return err
	}
	return retry.Permanent(err)
}

func retryWithBackoff(ctx context.Context, s *retry.BackoffStrategy, operation func() error) error {
	start := time.Now()
	maxElapsedTime := time.Duration(s.MaxElapsedTime) * time.Millisecond

	for attempt := 0; ; attempt++ {
		err := operation()
		if err == nil {
			return nil
		}

		var permanent *retry.PermanentError
		if errors.As(err, &permanent) {
			return permanent.Unwrap()
		}

		left := maxElapsedTime - time.Since(start)
		if left <= 0 {
			return err
		}

		// No wait runs past MaxElapsedTime. A Retry-After the budget cannot
		// cover ends the loop at once, so the caller gets the 429 now rather
		// than after a wait that leads nowhere.
		var next time.Duration
		var temporary *retry.TemporaryError
		if errors.As(err, &temporary) {
			next = temporary.RetryAfter()
		}
		if next > left {
			return err
		}
		if next <= 0 {
			next = min(nextInterval(s, attempt), left)
		}

		timer := time.NewTimer(next)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
	}
}

func nextInterval(s *retry.BackoffStrategy, attempt int) time.Duration {
	initialInterval := float64(time.Duration(s.InitialInterval) * time.Millisecond)
	maxInterval := float64(time.Duration(s.MaxInterval) * time.Millisecond)
	exponent := s.Exponent
	jitterFactor := float64(0.25)

	interval := initialInterval * math.Pow(float64(attempt+1), exponent)

	jitter := rand.Float64() * jitterFactor * interval
	if rand.Float64() < 0.5 {
		jitter = -1 * jitter
	}

	interval = interval + jitter

	if interval <= 0 {
		interval = initialInterval
	}

	if interval > maxInterval {
		interval = maxInterval
	}

	return time.Duration(interval)
}
