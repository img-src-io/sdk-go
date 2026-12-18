package sdkgo

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/img-src-io/sdk-go/models/components"
	"github.com/img-src-io/sdk-go/models/operations"
)

// Images groups the image operations.
type Images struct {
	sdk *Imgsrc
}

// Upload uploads an image (POST /api/v1/images).
//
// request.TargetPath is a folder: the API stores the image at
// "<TargetPath>/<File.FileName>". Uploading content that already exists, or a
// name that already exists in the folder with any extension, fails with a 409
// *apierrors.ErrorResponse whose ExistingImage describes the stored image.
func (s *Images) Upload(ctx context.Context, request *operations.UploadImageRequestBody, opts ...operations.Option) (*operations.UploadImageResponse, error) {
	body, contentType, err := encodeUpload(request)
	if err != nil {
		return nil, err
	}

	out, meta, err := send[components.UploadResponse](ctx, s.sdk, apiRequest{
		method:      http.MethodPost,
		path:        "/api/v1/images",
		body:        body,
		contentType: contentType,
	}, opts)
	if err != nil {
		return nil, err
	}
	return &operations.UploadImageResponse{HTTPMeta: meta, UploadResponse: out}, nil
}

var quoteEscaper = strings.NewReplacer("\\", "\\\\", `"`, "\\\"", "\r", "%0D", "\n", "%0A")

// encodeUpload builds the multipart/form-data body with the fields "file",
// "target_path" and "visibility".
func encodeUpload(request *operations.UploadImageRequestBody) ([]byte, string, error) {
	if request == nil {
		return nil, "", errors.New("upload request must not be nil")
	}
	file := request.File
	if file == nil || file.FileName == "" {
		return nil, "", errors.New("upload needs a File with a FileName")
	}
	var content io.Reader
	switch c := file.Content.(type) {
	case []byte:
		content = bytes.NewReader(c)
	case io.Reader:
		content = c
	default:
		return nil, "", fmt.Errorf("upload File.Content must be []byte or io.Reader, got %T", file.Content)
	}

	var buf bytes.Buffer
	if c, ok := file.Content.([]byte); ok {
		buf.Grow(len(c) + 1024) // room for the part headers and form fields
	}
	w := multipart.NewWriter(&buf)

	partType := mime.TypeByExtension(filepath.Ext(file.FileName))
	if partType == "" {
		partType = "application/octet-stream"
	}
	h := make(textproto.MIMEHeader)
	// Quote the name the way browsers and multipart.CreateFormFile do. A
	// non-ASCII name stays raw UTF-8: mime.FormatMediaType would switch to
	// RFC 2231 filename*=, which form parsers do not all read.
	h.Set("Content-Disposition", `form-data; name="file"; filename="`+quoteEscaper.Replace(file.FileName)+`"`)
	h.Set("Content-Type", partType)
	part, err := w.CreatePart(h)
	if err != nil {
		return nil, "", err
	}
	if _, err := io.Copy(part, content); err != nil {
		return nil, "", fmt.Errorf("error reading upload content: %w", err)
	}

	if request.TargetPath != nil {
		if err := w.WriteField("target_path", *request.TargetPath); err != nil {
			return nil, "", err
		}
	}
	if request.Visibility != nil {
		if err := w.WriteField("visibility", string(*request.Visibility)); err != nil {
			return nil, "", err
		}
	}
	if err := w.Close(); err != nil {
		return nil, "", err
	}
	return buf.Bytes(), w.FormDataContentType(), nil
}

// List lists images (GET /api/v1/images). limit is 1-100 (API default 50),
// offset defaults to 0, and path limits the listing to one folder: the
// response holds the images directly in that folder plus its subfolders in
// Folders. Every argument may be nil.
//
// The response's Next fetches the following page and returns nil after the
// last one.
func (s *Images) List(ctx context.Context, limit *int64, offset *int64, path *string, opts ...operations.Option) (*operations.ListImagesResponse, error) {
	query := url.Values{}
	if limit != nil {
		query.Set("limit", strconv.FormatInt(*limit, 10))
	}
	if offset != nil {
		query.Set("offset", strconv.FormatInt(*offset, 10))
	}
	if path != nil {
		query.Set("path", *path)
	}

	out, meta, err := send[components.ImageListResponse](ctx, s.sdk, apiRequest{
		method: http.MethodGet,
		path:   "/api/v1/images",
		query:  query,
	}, opts)
	if err != nil {
		return nil, err
	}

	res := &operations.ListImagesResponse{HTTPMeta: meta, ImageListResponse: out}
	res.Next = func() (*operations.ListImagesResponse, error) {
		if !out.HasMore || len(out.Images) == 0 {
			return nil, nil
		}
		next := out.Offset + int64(len(out.Images))
		return s.List(ctx, limit, &next, path, opts...)
	}
	return res, nil
}

// Search searches images by file name (GET /api/v1/images/search). q is 1-100
// characters; limit is 1-100 (API default 20) and may be nil.
func (s *Images) Search(ctx context.Context, q string, limit *int64, opts ...operations.Option) (*operations.SearchImagesResponse, error) {
	query := url.Values{"q": {q}}
	if limit != nil {
		query.Set("limit", strconv.FormatInt(*limit, 10))
	}

	out, meta, err := send[components.SearchResponse](ctx, s.sdk, apiRequest{
		method: http.MethodGet,
		path:   "/api/v1/images/search",
		query:  query,
	}, opts)
	if err != nil {
		return nil, err
	}
	return &operations.SearchImagesResponse{HTTPMeta: meta, SearchResponse: out}, nil
}

// GetMetadata returns an image's metadata and CDN URLs (GET /api/v1/images/{id}).
func (s *Images) GetMetadata(ctx context.Context, id string, opts ...operations.Option) (*operations.GetImageResponse, error) {
	out, meta, err := send[components.MetadataResponse](ctx, s.sdk, apiRequest{
		method: http.MethodGet,
		path:   "/api/v1/images/" + url.PathEscape(id),
	}, opts)
	if err != nil {
		return nil, err
	}
	return &operations.GetImageResponse{HTTPMeta: meta, MetadataResponse: out}, nil
}

// Delete deletes an image and all its paths (DELETE /api/v1/images/{id}).
func (s *Images) Delete(ctx context.Context, id string, opts ...operations.Option) (*operations.DeleteImageResponse, error) {
	out, meta, err := send[components.DeleteResponse](ctx, s.sdk, apiRequest{
		method: http.MethodDelete,
		path:   "/api/v1/images/" + url.PathEscape(id),
	}, opts)
	if err != nil {
		return nil, err
	}
	return &operations.DeleteImageResponse{HTTPMeta: meta, DeleteResponse: out}, nil
}

// CreateSignedURL creates a time-limited URL for a private image (POST
// /api/v1/images/{id}/signed-url). Pro plan only. body may be nil for the
// default lifetime of one hour.
func (s *Images) CreateSignedURL(ctx context.Context, id string, body *components.CreateSignedURLRequest, opts ...operations.Option) (*operations.CreateSignedURLResponse, error) {
	out, meta, err := send[components.SignedURLResponse](ctx, s.sdk, apiRequest{
		method:   http.MethodPost,
		path:     "/api/v1/images/" + url.PathEscape(id) + "/signed-url",
		jsonBody: body,
	}, opts)
	if err != nil {
		return nil, err
	}
	return &operations.CreateSignedURLResponse{HTTPMeta: meta, SignedURLResponse: out}, nil
}

// UpdateVisibility makes an image public or private (PATCH
// /api/v1/images/{id}/visibility). Making an image private requires the Pro
// plan.
func (s *Images) UpdateVisibility(ctx context.Context, id string, body components.UpdateVisibilityRequest, opts ...operations.Option) (*operations.UpdateVisibilityResponse, error) {
	out, meta, err := send[components.UpdateVisibilityResponse](ctx, s.sdk, apiRequest{
		method:   http.MethodPatch,
		path:     "/api/v1/images/" + url.PathEscape(id) + "/visibility",
		jsonBody: body,
	}, opts)
	if err != nil {
		return nil, err
	}
	return &operations.UpdateVisibilityResponse{HTTPMeta: meta, UpdateVisibilityResponse: out}, nil
}

// DeletePath removes one path from an image (DELETE
// /api/v1/images/path/{username}/{filepath}). filepath may contain slashes
// ("blog/2024/photo.webp") and may omit the extension, but must not start
// with "/". When the last path is removed, the image itself is deleted.
// username must be the caller's own.
func (s *Images) DeletePath(ctx context.Context, username string, filepath string, opts ...operations.Option) (*operations.DeleteImagePathResponse, error) {
	out, meta, err := send[components.PathDeleteResponse](ctx, s.sdk, apiRequest{
		method: http.MethodDelete,
		path:   "/api/v1/images/path/" + url.PathEscape(username) + "/" + escapePath(filepath),
	}, opts)
	if err != nil {
		return nil, err
	}
	return &operations.DeleteImagePathResponse{HTTPMeta: meta, PathDeleteResponse: out}, nil
}
