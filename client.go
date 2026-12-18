package sdkgo

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"reflect"
	"strings"

	"github.com/img-src-io/sdk-go/internal/utils"
	"github.com/img-src-io/sdk-go/models/apierrors"
	"github.com/img-src-io/sdk-go/models/components"
	"github.com/img-src-io/sdk-go/models/operations"
	"github.com/img-src-io/sdk-go/retry"
)

// defaultRetryConfig applies when neither WithRetryConfig nor
// operations.WithRetries is given.
var defaultRetryConfig = retry.Config{
	Strategy: "backoff",
	Backoff: &retry.BackoffStrategy{
		InitialInterval: 500,
		MaxInterval:     60000,
		Exponent:        1.5,
		MaxElapsedTime:  300000,
	},
	RetryConnectionErrors: true,
}

// apiRequest describes one API call.
type apiRequest struct {
	method string
	// path starts with "/" and has every parameter escaped with
	// url.PathEscape (escapePath for multi-segment parameters).
	path  string
	query url.Values
	// jsonBody, when non-nil, is sent as the JSON request body. A nil
	// pointer is sent as "{}": the API reads defaults from an empty object
	// but rejects "null".
	jsonBody any
	// body and contentType carry a pre-encoded body (multipart uploads).
	body        []byte
	contentType string
}

// send performs r and decodes a successful JSON response into a new T. It
// returns the request/response pair as well, so callers can read headers
// such as X-RateLimit-Remaining.
func send[T any](ctx context.Context, s *Imgsrc, r apiRequest, opts []operations.Option) (*T, components.HTTPMetadata, error) {
	var none components.HTTPMetadata

	var o operations.Options
	for _, opt := range opts {
		opt(&o)
	}

	baseURL := s.serverURL
	if o.ServerURL != nil {
		baseURL = *o.ServerURL
	} else if baseURL == "" {
		baseURL = ServerList[s.serverIndex]
	}
	// Path parameters are escaped, so they cannot add a "/", but an empty,
	// "." or ".." parameter still yields such a segment. URL parsers and
	// proxies resolve dot segments, which would send the request to another
	// route (DeletePath with username ".." would delete a whole image).
	for _, segment := range strings.Split(r.path[1:], "/") {
		if segment == "" || segment == "." || segment == ".." {
			return nil, none, fmt.Errorf("invalid request path %q: a path parameter is empty, \".\" or \"..\"", r.path)
		}
	}
	opURL, err := url.Parse(strings.TrimSuffix(baseURL, "/") + r.path)
	if err != nil {
		return nil, none, fmt.Errorf("error generating URL: %w", err)
	}
	opURL.RawQuery = r.query.Encode()

	if r.jsonBody != nil {
		if v := reflect.ValueOf(r.jsonBody); v.Kind() == reflect.Pointer && v.IsNil() {
			r.body = []byte("{}")
		} else if r.body, err = utils.MarshalJSON(r.jsonBody, "", true); err != nil {
			// utils.MarshalJSON, not json.Marshal: encoding/json ignores
			// omitzero before Go 1.24 and would send unset fields as null.
			return nil, none, fmt.Errorf("error serializing request body: %w", err)
		}
		r.contentType = "application/json"
	}

	timeout := o.Timeout
	if timeout == nil {
		timeout = s.timeout
	}
	if timeout != nil {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, *timeout)
		defer cancel()
	}

	var body io.Reader
	if r.body != nil {
		body = bytes.NewReader(r.body)
	}
	req, err := http.NewRequestWithContext(ctx, r.method, opURL.String(), body)
	if err != nil {
		return nil, none, fmt.Errorf("error creating request: %w", err)
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", userAgent)
	if r.contentType != "" {
		req.Header.Set("Content-Type", r.contentType)
	}
	if s.security != nil {
		sec, err := s.security(ctx)
		if err != nil {
			return nil, none, err
		}
		if sec.BearerAuth != "" {
			req.Header.Set("Authorization", bearer(sec.BearerAuth))
		}
	}
	for k, v := range o.SetHeaders {
		req.Header.Set(k, v)
	}

	retryConfig := o.Retries
	if retryConfig == nil {
		retryConfig = s.retryConfig
	}

	retryable := func(res *http.Response) bool { return retryableResponse(r.method, res) }
	httpRes, err := utils.Retry(ctx, retryConfig, retryable, func() (*http.Response, error) {
		// Each attempt needs an unread body.
		if req.GetBody != nil {
			fresh, err := req.GetBody()
			if err != nil {
				return nil, err
			}
			req.Body = fresh
		}
		res, err := utils.Do(s.client.Do, req)
		if err != nil {
			return nil, fmt.Errorf("error sending request: %w", err)
		}
		return res, nil
	})
	if err != nil {
		return nil, none, err
	}

	meta := components.HTTPMetadata{Request: req, Response: httpRes}
	rawBody, err := io.ReadAll(httpRes.Body)
	_ = httpRes.Body.Close()
	// HTTPMeta keeps the request; drop its body so a response does not pin
	// a multi-megabyte upload in memory.
	req.Body, req.GetBody = http.NoBody, nil
	if err != nil {
		return nil, meta, fmt.Errorf("error reading response body: %w", err)
	}
	// Leave the body readable for callers that inspect HTTPMeta.
	httpRes.Body = io.NopCloser(bytes.NewReader(rawBody))

	contentType := httpRes.Header.Get("Content-Type")
	mediaType, _, _ := mime.ParseMediaType(contentType)
	isJSON := mediaType == "application/json"
	status := httpRes.StatusCode

	switch {
	case status >= 200 && status < 300:
		if !isJSON {
			return nil, meta, apierrors.NewAPIError("unknown content-type received: "+contentType, status, string(rawBody), httpRes)
		}
		out := new(T)
		if err := json.Unmarshal(rawBody, out); err != nil {
			return nil, meta, fmt.Errorf("error unmarshaling json response body: %w", err)
		}
		return out, meta, nil
	case status >= 400 && status < 600:
		if isJSON {
			var e apierrors.ErrorResponse
			if json.Unmarshal(rawBody, &e) == nil && e.Error_.Code != "" {
				e.HTTPMeta = meta
				return nil, meta, &e
			}
		}
		return nil, meta, apierrors.NewAPIError("API error occurred", status, string(rawBody), httpRes)
	default:
		return nil, meta, apierrors.NewAPIError("unknown status code returned", status, string(rawBody), httpRes)
	}
}

// retryableResponse reports whether a response to a method request is worth
// retrying. A 429 without Retry-After is a quota the next attempt would hit
// again (for example the monthly upload limit), so only a 429 with
// Retry-After, the per-minute rate limit, is retried. The API sends that 429
// from its rate limiter before any handler runs, so it is safe for POST too.
// A 5xx is not: the upload and create-preset handlers can answer 500 after
// their write committed, and the retry would then fail with 409; the
// signed-URL handler may already have revoked the previous URL. A 5xx does
// not prove that nothing changed, so POST retries no 5xx.
func retryableResponse(method string, res *http.Response) bool {
	if res.StatusCode == http.StatusTooManyRequests {
		return res.Header.Get("Retry-After") != ""
	}
	if method == http.MethodPost {
		return false
	}
	return res.StatusCode >= 500 && res.StatusCode < 600
}

func bearer(token string) string {
	if strings.HasPrefix(strings.ToLower(token), "bearer ") {
		return token
	}
	return "Bearer " + token
}

// escapePath escapes each "/"-separated segment of p.
func escapePath(p string) string {
	segments := strings.Split(p, "/")
	for i, s := range segments {
		segments[i] = url.PathEscape(s)
	}
	return strings.Join(segments, "/")
}
