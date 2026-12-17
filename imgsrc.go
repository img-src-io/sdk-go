// Package sdkgo is the Go client for the img-src API (https://img-src.io).
//
// Create a client with New and an API key (prefix "imgsrc_"), then call the
// operations grouped under Images, Presets, Settings and Usage:
//
//	s := sdkgo.New(sdkgo.WithSecurity("imgsrc_..."))
//	res, err := s.Images.List(ctx, nil, nil, nil)
//
// Every operation returns either a response or an error, never both. API
// errors are *apierrors.ErrorResponse when the server sent its JSON error body
// and *apierrors.APIError otherwise.
package sdkgo

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"github.com/img-src-io/sdk-go/internal/utils"
	"github.com/img-src-io/sdk-go/models/components"
	"github.com/img-src-io/sdk-go/retry"
)

const sdkVersion = "0.4.1"

// The format is shared with the other img-src SDKs.
const userAgent = "speakeasy-sdk/go " + sdkVersion + " 2.795.8 1.0.0 github.com/img-src-io/sdk-go"

// ServerList contains the list of servers available to the SDK
var ServerList = []string{
	// Production
	"https://api.img-src.io",
}

// HTTPClient provides an interface for supplying the SDK with a custom HTTP client
type HTTPClient interface {
	Do(req *http.Request) (*http.Response, error)
}

// String provides a helper function to return a pointer to a string
func String(s string) *string { return &s }

// Bool provides a helper function to return a pointer to a bool
func Bool(b bool) *bool { return &b }

// Int provides a helper function to return a pointer to an int
func Int(i int) *int { return &i }

// Int64 provides a helper function to return a pointer to an int64
func Int64(i int64) *int64 { return &i }

// Float32 provides a helper function to return a pointer to a float32
func Float32(f float32) *float32 { return &f }

// Float64 provides a helper function to return a pointer to a float64
func Float64(f float64) *float64 { return &f }

// Pointer provides a helper function to return a pointer to a type
func Pointer[T any](v T) *T { return &v }

// Imgsrc is the img-src API client. Create it with New.
//
// Authenticate with an API key that starts with "imgsrc_" (create one at
// https://img-src.io/settings). The API allows 100 requests per minute on the
// Free plan and 500 on Pro; every response carries X-RateLimit-Limit,
// X-RateLimit-Remaining and X-RateLimit-Reset headers, available through each
// response's HTTPMeta.
type Imgsrc struct {
	SDKVersion string
	Settings   *Settings
	Presets    *Presets
	Usage      *Usage
	Images     *Images

	client      HTTPClient
	security    func(context.Context) (components.Security, error)
	serverURL   string
	serverIndex int
	retryConfig *retry.Config
	timeout     *time.Duration
}

type SDKOption func(*Imgsrc)

// WithServerURL allows the overriding of the default server URL
func WithServerURL(serverURL string) SDKOption {
	return func(sdk *Imgsrc) {
		sdk.serverURL = serverURL
	}
}

// WithTemplatedServerURL allows the overriding of the default server URL with a templated URL populated with the provided parameters
func WithTemplatedServerURL(serverURL string, params map[string]string) SDKOption {
	return func(sdk *Imgsrc) {
		sdk.serverURL = utils.ReplaceParameters(serverURL, params)
	}
}

// WithServerIndex allows the overriding of the default server by index
func WithServerIndex(serverIndex int) SDKOption {
	return func(sdk *Imgsrc) {
		if serverIndex < 0 || serverIndex >= len(ServerList) {
			panic(fmt.Errorf("server index %d out of range", serverIndex))
		}

		sdk.serverIndex = serverIndex
	}
}

// WithClient allows the overriding of the default HTTP client used by the SDK
func WithClient(client HTTPClient) SDKOption {
	return func(sdk *Imgsrc) {
		sdk.client = client
	}
}

// WithSecurity configures the SDK to send the given API key (or token) as a
// bearer token on every request.
func WithSecurity(bearerAuth string) SDKOption {
	return func(sdk *Imgsrc) {
		sdk.security = func(context.Context) (components.Security, error) {
			return components.Security{BearerAuth: bearerAuth}, nil
		}
	}
}

// WithSecuritySource configures the SDK to invoke the Security Source function on each method call to determine authentication
func WithSecuritySource(security func(context.Context) (components.Security, error)) SDKOption {
	return func(sdk *Imgsrc) {
		sdk.security = security
	}
}

// WithRetryConfig replaces the default retry strategy for every operation.
// By default the SDK retries connection errors, 5xx responses and 429
// responses that carry Retry-After, with exponential backoff for up to five
// minutes. POST requests are retried only when the connection failed before
// the request was sent, or on a 429 with Retry-After.
func WithRetryConfig(retryConfig retry.Config) SDKOption {
	return func(sdk *Imgsrc) {
		sdk.retryConfig = &retryConfig
	}
}

// WithTimeout Optional request timeout applied to each operation
func WithTimeout(timeout time.Duration) SDKOption {
	return func(sdk *Imgsrc) {
		sdk.timeout = &timeout
	}
}

// New creates a new instance of the SDK with the provided options
func New(opts ...SDKOption) *Imgsrc {
	sdk := &Imgsrc{SDKVersion: sdkVersion, retryConfig: &defaultRetryConfig}
	for _, opt := range opts {
		opt(sdk)
	}

	// Use WithClient to override the default client if you would like to customize the timeout
	if sdk.client == nil {
		sdk.client = &http.Client{Timeout: 60 * time.Second}
	}

	sdk.Settings = &Settings{sdk: sdk}
	sdk.Presets = &Presets{sdk: sdk}
	sdk.Usage = &Usage{sdk: sdk}
	sdk.Images = &Images{sdk: sdk}

	return sdk
}
