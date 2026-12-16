package operations

import (
	"github.com/img-src-io/sdk-go/internal/utils"
	"github.com/img-src-io/sdk-go/models/components"
)

type ListImagesResponse struct {
	HTTPMeta components.HTTPMetadata `json:"-"`
	// List of images
	ImageListResponse *components.ImageListResponse

	Next func() (*ListImagesResponse, error)
}

func (l ListImagesResponse) MarshalJSON() ([]byte, error) {
	return utils.MarshalJSON(l, "", false)
}

func (l *ListImagesResponse) UnmarshalJSON(data []byte) error {
	if err := utils.UnmarshalJSON(data, &l, "", false, nil); err != nil {
		return err
	}
	return nil
}

func (l *ListImagesResponse) GetHTTPMeta() components.HTTPMetadata {
	if l == nil {
		return components.HTTPMetadata{}
	}
	return l.HTTPMeta
}

func (l *ListImagesResponse) GetImageListResponse() *components.ImageListResponse {
	if l == nil {
		return nil
	}
	return l.ImageListResponse
}
