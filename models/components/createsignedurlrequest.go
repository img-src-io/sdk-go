package components

import (
	"github.com/img-src-io/sdk-go/internal/utils"
)

type CreateSignedURLRequest struct {
	// Lifetime of the signed URL in seconds, 60 to 604800 (7 days). The API
	// uses 3600 when it is nil. Transformation parameters (?w=800&...) are
	// not part of the signature: append them to the signed URL when using it.
	ExpiresInSeconds *int64 `json:"expires_in_seconds,omitzero"`
}

func (c CreateSignedURLRequest) MarshalJSON() ([]byte, error) {
	return utils.MarshalJSON(c, "", false)
}

func (c *CreateSignedURLRequest) UnmarshalJSON(data []byte) error {
	if err := utils.UnmarshalJSON(data, &c, "", false, nil); err != nil {
		return err
	}
	return nil
}

func (c *CreateSignedURLRequest) GetExpiresInSeconds() *int64 {
	if c == nil {
		return nil
	}
	return c.ExpiresInSeconds
}
