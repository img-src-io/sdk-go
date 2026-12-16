package operations

import (
	"time"

	"github.com/img-src-io/sdk-go/internal/utils"
	"github.com/img-src-io/sdk-go/retry"
)

// Options holds per-call overrides. Build them with the With* functions.
type Options struct {
	ServerURL  *string
	Retries    *retry.Config
	Timeout    *time.Duration
	SetHeaders map[string]string
}

// Option overrides a setting for a single call.
type Option func(*Options)

// WithServerURL allows providing an alternative server URL.
func WithServerURL(serverURL string) Option {
	return func(opts *Options) {
		opts.ServerURL = &serverURL
	}
}

// WithTemplatedServerURL allows providing an alternative server URL with templated parameters.
func WithTemplatedServerURL(serverURL string, params map[string]string) Option {
	return func(opts *Options) {
		serverURL = utils.ReplaceParameters(serverURL, params)
		opts.ServerURL = &serverURL
	}
}

// WithRetries allows customizing the default retry configuration.
func WithRetries(config retry.Config) Option {
	return func(opts *Options) {
		opts.Retries = &config
	}
}

// WithOperationTimeout allows setting the request timeout applied for an operation.
func WithOperationTimeout(timeout time.Duration) Option {
	return func(opts *Options) {
		opts.Timeout = &timeout
	}
}

// WithSetHeaders takes a map of headers that will applied to a request. If the
// request contains headers that are in the map then they will be overwritten.
func WithSetHeaders(hdrs map[string]string) Option {
	return func(opts *Options) {
		opts.SetHeaders = hdrs
	}
}
