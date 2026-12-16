package operations

import (
	"github.com/img-src-io/sdk-go/internal/utils"
	"github.com/img-src-io/sdk-go/models/components"
)

type DeleteImagePathResponse struct {
	HTTPMeta components.HTTPMetadata `json:"-"`
	// Path deleted
	PathDeleteResponse *components.PathDeleteResponse
}

func (d DeleteImagePathResponse) MarshalJSON() ([]byte, error) {
	return utils.MarshalJSON(d, "", false)
}

func (d *DeleteImagePathResponse) UnmarshalJSON(data []byte) error {
	if err := utils.UnmarshalJSON(data, &d, "", false, nil); err != nil {
		return err
	}
	return nil
}

func (d *DeleteImagePathResponse) GetHTTPMeta() components.HTTPMetadata {
	if d == nil {
		return components.HTTPMetadata{}
	}
	return d.HTTPMeta
}

func (d *DeleteImagePathResponse) GetPathDeleteResponse() *components.PathDeleteResponse {
	if d == nil {
		return nil
	}
	return d.PathDeleteResponse
}
