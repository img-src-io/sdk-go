package sdkgo

import (
	"context"
	"net/http"

	"github.com/img-src-io/sdk-go/models/components"
	"github.com/img-src-io/sdk-go/models/operations"
)

// Usage groups the usage statistics operation.
type Usage struct {
	sdk *Imgsrc
}

// Get returns the plan, its limits and the current billing period's usage
// (GET /api/v1/usage).
func (s *Usage) Get(ctx context.Context, opts ...operations.Option) (*operations.GetUsageResponse, error) {
	out, meta, err := send[components.UsageResponse](ctx, s.sdk, apiRequest{
		method: http.MethodGet,
		path:   "/api/v1/usage",
	}, opts)
	if err != nil {
		return nil, err
	}
	return &operations.GetUsageResponse{HTTPMeta: meta, UsageResponse: out}, nil
}
