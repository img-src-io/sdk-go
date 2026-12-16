package operations

import (
	"github.com/img-src-io/sdk-go/internal/utils"
	"github.com/img-src-io/sdk-go/models/components"
)

type CreateSignedURLResponse struct {
	HTTPMeta components.HTTPMetadata `json:"-"`
	// Signed URL created
	SignedURLResponse *components.SignedURLResponse
}

func (c CreateSignedURLResponse) MarshalJSON() ([]byte, error) {
	return utils.MarshalJSON(c, "", false)
}

func (c *CreateSignedURLResponse) UnmarshalJSON(data []byte) error {
	if err := utils.UnmarshalJSON(data, &c, "", false, nil); err != nil {
		return err
	}
	return nil
}

func (c *CreateSignedURLResponse) GetHTTPMeta() components.HTTPMetadata {
	if c == nil {
		return components.HTTPMetadata{}
	}
	return c.HTTPMeta
}

func (c *CreateSignedURLResponse) GetSignedURLResponse() *components.SignedURLResponse {
	if c == nil {
		return nil
	}
	return c.SignedURLResponse
}
