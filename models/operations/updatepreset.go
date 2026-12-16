package operations

import (
	"github.com/img-src-io/sdk-go/internal/utils"
	"github.com/img-src-io/sdk-go/models/components"
)

type UpdatePresetResponse struct {
	HTTPMeta components.HTTPMetadata `json:"-"`
	// Preset updated
	Preset *components.Preset
}

func (u UpdatePresetResponse) MarshalJSON() ([]byte, error) {
	return utils.MarshalJSON(u, "", false)
}

func (u *UpdatePresetResponse) UnmarshalJSON(data []byte) error {
	if err := utils.UnmarshalJSON(data, &u, "", false, nil); err != nil {
		return err
	}
	return nil
}

func (u *UpdatePresetResponse) GetHTTPMeta() components.HTTPMetadata {
	if u == nil {
		return components.HTTPMetadata{}
	}
	return u.HTTPMeta
}

func (u *UpdatePresetResponse) GetPreset() *components.Preset {
	if u == nil {
		return nil
	}
	return u.Preset
}
