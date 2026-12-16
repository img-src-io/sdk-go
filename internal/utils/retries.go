package utils

import (
	"context"
	"errors"
	"io"
	"math"
	"math/rand"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strings"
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

// retryableConnectionError returns err unchanged if a retry may help and
// wraps it as permanent otherwise. A failed dial or a temporary DNS
// failure never sent the request, so it is retried for every method. Broken connections are
// retried only for idempotent methods, because the server may already have
// acted on the request.
func retryableConnectionError(err error) error {
	urlError := new(url.Error)
	if !errors.As(err, &urlError) {
		return retry.Permanent(err)
	}
	if urlError.Timeout() {
		return err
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

	if !slices.Contains(idempotentHTTPMethods, strings.ToUpper(urlError.Op)) {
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

		if time.Since(start) >= maxElapsedTime {
			return err
		}

		var next time.Duration
		var temporary *retry.TemporaryError
		if errors.As(err, &temporary) {
			next = temporary.RetryAfter()
		}
		if next <= 0 {
			next = nextInterval(s, attempt)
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
