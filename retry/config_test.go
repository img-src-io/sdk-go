package retry_test

import (
	"net/http"
	"testing"
	"time"

	"github.com/img-src-io/sdk-go/retry"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// retryAfter returns the wait TemporaryFromResponse reads from res.
func retryAfter(t *testing.T, res *http.Response) time.Duration {
	t.Helper()
	temporary, ok := retry.TemporaryFromResponse("429", res).(*retry.TemporaryError)
	require.True(t, ok)
	return temporary.RetryAfter()
}

func withRetryAfter(value string) *http.Response {
	return &http.Response{Header: http.Header{"Retry-After": {value}}}
}

func TestTemporaryFromResponseReadsRetryAfter(t *testing.T) {
	past := time.Now().Add(-time.Hour).UTC().Format(http.TimeFormat)
	// Zero means "use the backoff policy", not "retry at once".
	for name, res := range map[string]*http.Response{
		"no response":           nil,
		"no header":             {Header: http.Header{}},
		"zero":                  withRetryAfter("0"),
		"negative":              withRetryAfter("-1"),
		"unparseable":           withRetryAfter("soon"),
		"HTTP date in the past": withRetryAfter(past),
	} {
		assert.Equal(t, time.Duration(0), retryAfter(t, res), name)
	}

	assert.Equal(t, 5*time.Second, retryAfter(t, withRetryAfter("5")), "seconds, as the API sends it")

	future := time.Now().Add(90 * time.Second).UTC().Format(http.TimeFormat)
	assert.InDelta(t, float64(90*time.Second), float64(retryAfter(t, withRetryAfter(future))), float64(2*time.Second), "HTTP date")
}
