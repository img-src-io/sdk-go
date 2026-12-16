package operations

import (
	"github.com/img-src-io/sdk-go/internal/utils"
	"github.com/img-src-io/sdk-go/models/components"
)

type UpdateVisibilityResponse struct {
	HTTPMeta components.HTTPMetadata `json:"-"`
	// Visibility updated successfully
	UpdateVisibilityResponse *components.UpdateVisibilityResponse
}

func (u UpdateVisibilityResponse) MarshalJSON() ([]byte, error) {
	return utils.MarshalJSON(u, "", false)
}

func (u *UpdateVisibilityResponse) UnmarshalJSON(data []byte) error {
	if err := utils.UnmarshalJSON(data, &u, "", false, nil); err != nil {
		return err
	}
	return nil
}

func (u *UpdateVisibilityResponse) GetHTTPMeta() components.HTTPMetadata {
	if u == nil {
		return components.HTTPMetadata{}
	}
	return u.HTTPMeta
}

func (u *UpdateVisibilityResponse) GetUpdateVisibilityResponse() *components.UpdateVisibilityResponse {
	if u == nil {
		return nil
	}
	return u.UpdateVisibilityResponse
}
