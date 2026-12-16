package operations

import (
	"github.com/img-src-io/sdk-go/internal/utils"
	"github.com/img-src-io/sdk-go/models/components"
)

// File is the image sent in an upload.
type File struct {
	// FileName names the stored image. The API sanitizes it and stores the
	// image at "<TargetPath>/<FileName>". Its extension also sets the part's
	// Content-Type.
	FileName string
	// Content is the image data: a []byte or an io.Reader such as *os.File.
	Content any
}

func (f *File) GetFileName() string {
	if f == nil {
		return ""
	}
	return f.FileName
}

func (f *File) GetContent() any {
	if f == nil {
		return nil
	}
	return f.Content
}

type UploadImageRequestBody struct {
	// File is the image to upload. Required.
	File *File
	// TargetPath is the folder to store the image in, such as "blog/2024".
	// It is a folder, not a file path: the API appends the file name, so
	// "blog/2024" with FileName "photo.jpg" stores "blog/2024/photo.jpg".
	// Leave it nil to store the image at the root.
	TargetPath *string
	// Visibility defaults to public. Private images require the Pro plan.
	Visibility *components.Visibility
}

func (u UploadImageRequestBody) MarshalJSON() ([]byte, error) {
	return utils.MarshalJSON(u, "", false)
}

func (u *UploadImageRequestBody) UnmarshalJSON(data []byte) error {
	if err := utils.UnmarshalJSON(data, &u, "", false, nil); err != nil {
		return err
	}
	return nil
}

func (u *UploadImageRequestBody) GetFile() *File {
	if u == nil {
		return nil
	}
	return u.File
}

func (u *UploadImageRequestBody) GetTargetPath() *string {
	if u == nil {
		return nil
	}
	return u.TargetPath
}

func (u *UploadImageRequestBody) GetVisibility() *components.Visibility {
	if u == nil {
		return nil
	}
	return u.Visibility
}

type UploadImageResponse struct {
	HTTPMeta components.HTTPMetadata `json:"-"`
	// Image uploaded successfully
	UploadResponse *components.UploadResponse
}

func (u UploadImageResponse) MarshalJSON() ([]byte, error) {
	return utils.MarshalJSON(u, "", false)
}

func (u *UploadImageResponse) UnmarshalJSON(data []byte) error {
	if err := utils.UnmarshalJSON(data, &u, "", false, nil); err != nil {
		return err
	}
	return nil
}

func (u *UploadImageResponse) GetHTTPMeta() components.HTTPMetadata {
	if u == nil {
		return components.HTTPMetadata{}
	}
	return u.HTTPMeta
}

func (u *UploadImageResponse) GetUploadResponse() *components.UploadResponse {
	if u == nil {
		return nil
	}
	return u.UploadResponse
}
