package operations

import (
	"github.com/img-src-io/sdk-go/internal/utils"
	"github.com/img-src-io/sdk-go/models/components"
)

type CreatePresetResponse struct {
	HTTPMeta components.HTTPMetadata `json:"-"`
	// Preset created
	Preset *components.Preset
}

func (c CreatePresetResponse) MarshalJSON() ([]byte, error) {
	return utils.MarshalJSON(c, "", false)
}

func (c *CreatePresetResponse) UnmarshalJSON(data []byte) error {
	if err := utils.UnmarshalJSON(data, &c, "", false, nil); err != nil {
		return err
	}
	return nil
}

func (c *CreatePresetResponse) GetHTTPMeta() components.HTTPMetadata {
	if c == nil {
		return components.HTTPMetadata{}
	}
	return c.HTTPMeta
}

func (c *CreatePresetResponse) GetPreset() *components.Preset {
	if c == nil {
		return nil
	}
	return c.Preset
}
