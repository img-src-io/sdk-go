package apierrors

import (
	"fmt"

	"github.com/img-src-io/sdk-go/models/components"
)

// ErrorResponse is the JSON error body the API returns with a 4xx or 5xx
// status.
type ErrorResponse struct {
	Error_ components.ErrorDetail `json:"error"`
	// ExistingImage is the image that blocked an upload. The API sets it on
	// 409 responses with code DUPLICATE_IMAGE (same content already
	// uploaded) or PATH_CONFLICT (same path, extension ignored).
	ExistingImage *components.UploadResponse `json:"existing_image,omitempty"`
	// HTTPMeta holds the request and response, for headers such as
	// Retry-After and X-RateLimit-Reset.
	HTTPMeta components.HTTPMetadata `json:"-"`
}

var _ error = &ErrorResponse{}

func (e *ErrorResponse) Error() string {
	return fmt.Sprintf("%s: %s (status %d)", e.Error_.Code, e.Error_.Message, e.Error_.Status)
}
