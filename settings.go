package sdkgo

import (
	"context"
	"net/http"

	"github.com/img-src-io/sdk-go/models/components"
	"github.com/img-src-io/sdk-go/models/operations"
)

// Settings groups the account settings operations.
type Settings struct {
	sdk *Imgsrc
}

// Get returns the caller's settings (GET /api/v1/settings).
func (s *Settings) Get(ctx context.Context, opts ...operations.Option) (*operations.GetSettingsResponse, error) {
	out, meta, err := send[components.SettingsResponse](ctx, s.sdk, apiRequest{
		method: http.MethodGet,
		path:   "/api/v1/settings",
	}, opts)
	if err != nil {
		return nil, err
	}
	return &operations.GetSettingsResponse{HTTPMeta: meta, SettingsResponse: out}, nil
}

// Update changes the caller's settings (PUT /api/v1/settings). Only the
// fields set in request change.
func (s *Settings) Update(ctx context.Context, request *components.UpdateSettingsRequest, opts ...operations.Option) (*operations.UpdateSettingsResponse, error) {
	out, meta, err := send[components.SettingsUpdateResponse](ctx, s.sdk, apiRequest{
		method:   http.MethodPut,
		path:     "/api/v1/settings",
		jsonBody: request,
	}, opts)
	if err != nil {
		return nil, err
	}
	return &operations.UpdateSettingsResponse{HTTPMeta: meta, SettingsUpdateResponse: out}, nil
}
