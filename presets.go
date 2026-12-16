package sdkgo

import (
	"context"
	"net/http"
	"net/url"

	"github.com/img-src-io/sdk-go/models/components"
	"github.com/img-src-io/sdk-go/models/operations"
)

// Presets groups the transformation preset operations. Presets require the
// Pro plan; on Free the API answers 403.
type Presets struct {
	sdk *Imgsrc
}

// ListPresets returns all presets (GET /api/v1/settings/presets).
func (s *Presets) ListPresets(ctx context.Context, opts ...operations.Option) (*operations.ListPresetsResponse, error) {
	out, meta, err := send[components.ListPresetsResponse](ctx, s.sdk, apiRequest{
		method: http.MethodGet,
		path:   "/api/v1/settings/presets",
	}, opts)
	if err != nil {
		return nil, err
	}
	return &operations.ListPresetsResponse{HTTPMeta: meta, ListPresetsResponse: out}, nil
}

// CreatePreset creates a preset (POST /api/v1/settings/presets). Use it in a
// CDN URL as ?p:<name>.
func (s *Presets) CreatePreset(ctx context.Context, request *components.CreatePresetRequest, opts ...operations.Option) (*operations.CreatePresetResponse, error) {
	out, meta, err := send[components.Preset](ctx, s.sdk, apiRequest{
		method:   http.MethodPost,
		path:     "/api/v1/settings/presets",
		jsonBody: request,
	}, opts)
	if err != nil {
		return nil, err
	}
	return &operations.CreatePresetResponse{HTTPMeta: meta, Preset: out}, nil
}

// GetPreset returns a preset by its ID (GET /api/v1/settings/presets/{id}).
func (s *Presets) GetPreset(ctx context.Context, id string, opts ...operations.Option) (*operations.GetPresetResponse, error) {
	out, meta, err := send[components.Preset](ctx, s.sdk, apiRequest{
		method: http.MethodGet,
		path:   "/api/v1/settings/presets/" + url.PathEscape(id),
	}, opts)
	if err != nil {
		return nil, err
	}
	return &operations.GetPresetResponse{HTTPMeta: meta, Preset: out}, nil
}

// UpdatePreset changes a preset by its ID (PUT /api/v1/settings/presets/{id}).
// Only the fields set in body change.
func (s *Presets) UpdatePreset(ctx context.Context, id string, body *components.UpdatePresetRequest, opts ...operations.Option) (*operations.UpdatePresetResponse, error) {
	out, meta, err := send[components.Preset](ctx, s.sdk, apiRequest{
		method:   http.MethodPut,
		path:     "/api/v1/settings/presets/" + url.PathEscape(id),
		jsonBody: body,
	}, opts)
	if err != nil {
		return nil, err
	}
	return &operations.UpdatePresetResponse{HTTPMeta: meta, Preset: out}, nil
}

// DeletePreset deletes a preset by its name, not its ID (DELETE
// /api/v1/settings/presets/{name}).
func (s *Presets) DeletePreset(ctx context.Context, name string, opts ...operations.Option) (*operations.DeletePresetResponse, error) {
	out, meta, err := send[components.DeletePresetResponse](ctx, s.sdk, apiRequest{
		method: http.MethodDelete,
		path:   "/api/v1/settings/presets/" + url.PathEscape(name),
	}, opts)
	if err != nil {
		return nil, err
	}
	return &operations.DeletePresetResponse{HTTPMeta: meta, DeletePresetResponse: out}, nil
}
