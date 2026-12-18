package sdkgo_test

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"mime"
	"mime/multipart"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/iotest"
	"time"

	sdkgo "github.com/img-src-io/sdk-go"
	"github.com/img-src-io/sdk-go/models/apierrors"
	"github.com/img-src-io/sdk-go/models/components"
	"github.com/img-src-io/sdk-go/models/operations"
	"github.com/img-src-io/sdk-go/optionalnullable"
	"github.com/img-src-io/sdk-go/retry"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// recorded is one request as the fake server saw it.
type recorded struct {
	Method      string
	RawPath     string // escaped path
	Query       map[string][]string
	Header      http.Header
	Body        []byte
	ContentType string
}

type reply struct {
	status  int
	body    string
	headers map[string]string
}

// fakeAPI answers each request with the next reply (the last one repeats)
// and records what the SDK sent.
type fakeAPI struct {
	t       *testing.T
	url     string
	mu      sync.Mutex
	replies []reply
	calls   []recorded
}

func newFakeAPI(t *testing.T, replies ...reply) (*fakeAPI, *sdkgo.Imgsrc) {
	t.Helper()
	f := &fakeAPI{t: t, replies: replies}
	srv := httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(srv.Close)
	f.url = srv.URL
	s := sdkgo.New(
		sdkgo.WithSecurity("imgsrc_test_key"),
		sdkgo.WithServerURL(srv.URL),
		sdkgo.WithRetryConfig(fastRetries),
	)
	return f, s
}

var fastRetries = retry.Config{
	Strategy: "backoff",
	Backoff: &retry.BackoffStrategy{
		InitialInterval: 1,
		MaxInterval:     5,
		Exponent:        1,
		MaxElapsedTime:  2000,
	},
	RetryConnectionErrors: true,
}

func (f *fakeAPI) serve(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(r.Body)
	// assert, not require: serve runs on the server's goroutine, where
	// FailNow must not be called.
	assert.NoError(f.t, err)

	f.mu.Lock()
	f.calls = append(f.calls, recorded{
		Method:      r.Method,
		RawPath:     r.URL.EscapedPath(),
		Query:       r.URL.Query(),
		Header:      r.Header.Clone(),
		Body:        body,
		ContentType: r.Header.Get("Content-Type"),
	})
	rep := f.replies[min(len(f.calls), len(f.replies))-1]
	f.mu.Unlock()

	for k, v := range rep.headers {
		w.Header().Set(k, v)
	}
	if w.Header().Get("Content-Type") == "" {
		w.Header().Set("Content-Type", "application/json")
	}
	w.WriteHeader(rep.status)
	_, _ = io.WriteString(w, rep.body)
}

func (f *fakeAPI) only() recorded {
	f.t.Helper()
	require.Len(f.t, f.calls, 1)
	return f.calls[0]
}

func jsonOf(t *testing.T, b []byte) map[string]any {
	t.Helper()
	var m map[string]any
	require.NoError(t, json.Unmarshal(b, &m), string(b))
	return m
}

const uploadResponseJSON = `{
  "id": "abcdef1234567890",
  "hash": "abcdef1234567890abcdef1234567890abcdef1234567890abcdef1234567890",
  "url": "/john/blog/2024/photo.jpg",
  "paths": ["blog/2024/photo.jpg"],
  "is_new": true,
  "size": 1024000,
  "format": "jpeg",
  "available_formats": {
    "webp": "https://img-src.io/i/john/blog/2024/photo.webp",
    "avif": "https://img-src.io/i/john/blog/2024/photo.avif",
    "jpeg": "https://img-src.io/i/john/blog/2024/photo.jpeg",
    "png": "https://img-src.io/i/john/blog/2024/photo.png",
    "jxl": "https://img-src.io/i/john/blog/2024/photo.jxl"
  },
  "uploaded_at": "2025-01-21T12:00:00Z",
  "visibility": "private",
  "_links": {"self": "/api/v1/images/abcdef1234567890", "delete": "/api/v1/images/abcdef1234567890"}
}`

// multipartFields parses an upload body into its form fields and file part.
func multipartFields(t *testing.T, call recorded) (map[string]string, *multipart.Part, []byte) {
	t.Helper()
	mediaType, params, err := mime.ParseMediaType(call.ContentType)
	require.NoError(t, err)
	require.Equal(t, "multipart/form-data", mediaType)

	fields := map[string]string{}
	var filePart *multipart.Part
	var fileData []byte
	mr := multipart.NewReader(strings.NewReader(string(call.Body)), params["boundary"])
	for {
		p, err := mr.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		require.NoError(t, err)
		data, err := io.ReadAll(p)
		require.NoError(t, err)
		if p.FormName() == "file" {
			filePart, fileData = p, data
			continue
		}
		fields[p.FormName()] = string(data)
	}
	return fields, filePart, fileData
}

func TestUploadSendsMultipartFieldsTheAPIReads(t *testing.T) {
	api, s := newFakeAPI(t, reply{status: 201, body: uploadResponseJSON})

	res, err := s.Images.Upload(context.Background(), &operations.UploadImageRequestBody{
		File:       &operations.File{FileName: "photo.jpg", Content: []byte("jpeg-bytes")},
		TargetPath: sdkgo.String("blog/2024"),
		Visibility: components.VisibilityPrivate.ToPointer(),
	})
	require.NoError(t, err)

	call := api.only()
	assert.Equal(t, http.MethodPost, call.Method)
	assert.Equal(t, "/api/v1/images", call.RawPath)
	assert.Equal(t, "Bearer imgsrc_test_key", call.Header.Get("Authorization"))

	fields, file, data := multipartFields(t, call)
	// target_path is the folder; the API appends the file part's name.
	assert.Equal(t, map[string]string{"target_path": "blog/2024", "visibility": "private"}, fields)
	require.NotNil(t, file)
	assert.Equal(t, "photo.jpg", file.FileName())
	assert.Equal(t, "image/jpeg", file.Header.Get("Content-Type"))
	assert.Equal(t, "jpeg-bytes", string(data))

	up := res.UploadResponse
	require.NotNil(t, up)
	assert.Equal(t, "abcdef1234567890", up.ID)
	assert.Equal(t, []string{"blog/2024/photo.jpg"}, up.Paths)
	assert.Equal(t, components.VisibilityPrivate, up.Visibility)
	assert.Equal(t, "https://img-src.io/i/john/blog/2024/photo.webp", up.AvailableFormats.Webp)
	assert.Equal(t, "/api/v1/images/abcdef1234567890", up.Links.Self)
	assert.Equal(t, time.Date(2025, 1, 21, 12, 0, 0, 0, time.UTC), up.UploadedAt.UTC())
}

func TestUploadOmitsUnsetFields(t *testing.T) {
	api, s := newFakeAPI(t, reply{status: 201, body: uploadResponseJSON})

	_, err := s.Images.Upload(context.Background(), &operations.UploadImageRequestBody{
		File: &operations.File{FileName: "a.png", Content: strings.NewReader("png-bytes")},
	})
	require.NoError(t, err)

	fields, file, data := multipartFields(t, api.only())
	assert.Empty(t, fields)
	assert.Equal(t, "a.png", file.FileName())
	assert.Equal(t, "png-bytes", string(data))
}

func TestUploadRejectsMissingFileWithoutCallingTheAPI(t *testing.T) {
	api, s := newFakeAPI(t, reply{status: 201, body: uploadResponseJSON})

	for name, req := range map[string]*operations.UploadImageRequestBody{
		"nil request":  nil,
		"nil file":     {},
		"no file name": {File: &operations.File{Content: []byte("x")}},
		"bad content":  {File: &operations.File{FileName: "a.png", Content: "x"}},
		"nil content":  {File: &operations.File{FileName: "a.png"}},
	} {
		_, err := s.Images.Upload(context.Background(), req)
		assert.Error(t, err, name)
	}
	assert.Empty(t, api.calls)
}

func TestUploadRetryResendsTheWholeBody(t *testing.T) {
	api, s := newFakeAPI(t,
		reply{status: 429, headers: map[string]string{"Retry-After": "0"},
			body: `{"error":{"code":"RATE_LIMIT_EXCEEDED","message":"Too many requests","status":429,"retry_after":1704067260}}`},
		reply{status: 201, body: uploadResponseJSON},
	)

	_, err := s.Images.Upload(context.Background(), &operations.UploadImageRequestBody{
		File: &operations.File{FileName: "a.png", Content: strings.NewReader("png-bytes")},
	})
	require.NoError(t, err)

	require.Len(t, api.calls, 2)
	_, _, data := multipartFields(t, api.calls[1])
	assert.Equal(t, "png-bytes", string(data))
}

func TestUploadDuplicateReturnsTheExistingImage(t *testing.T) {
	existing := strings.Replace(uploadResponseJSON, `"is_new": true`, `"is_new": false`, 1)
	api, s := newFakeAPI(t, reply{status: 409, body: `{
		"error": {"code": "DUPLICATE_IMAGE", "message": "Image with same content already exists", "status": 409},
		"existing_image": ` + existing + `}`})

	res, err := s.Images.Upload(context.Background(), &operations.UploadImageRequestBody{
		File: &operations.File{FileName: "photo.jpg", Content: []byte("jpeg-bytes")},
	})
	assert.Nil(t, res)
	assert.Len(t, api.calls, 1, "a 409 must not be retried")

	var e *apierrors.ErrorResponse
	require.ErrorAs(t, err, &e)
	assert.Equal(t, "DUPLICATE_IMAGE", e.Error_.Code)
	assert.Equal(t, int64(409), e.Error_.Status)
	require.NotNil(t, e.ExistingImage)
	assert.Equal(t, "abcdef1234567890", e.ExistingImage.ID)
	assert.Equal(t, false, *e.ExistingImage.IsNew)
	assert.Equal(t, 409, e.HTTPMeta.Response.StatusCode)
	assert.Equal(t, "DUPLICATE_IMAGE: Image with same content already exists (status 409)", e.Error())
}

func listPage(offset, count, total int, hasMore bool) string {
	images := make([]string, count)
	for i := range images {
		images[i] = `{"id":"img` + string(rune('a'+offset+i)) + `","original_filename":"a.png","size":10,` +
			`"uploaded_at":"2025-01-21T12:00:00Z","url":"/john/blog/a","paths":["blog/a"],"visibility":"public"}`
	}
	b, _ := json.Marshal(map[string]any{
		"images":      json.RawMessage("[" + strings.Join(images, ",") + "]"),
		"folders":     []map[string]any{{"name": "2024", "image_count": 3}},
		"total":       total,
		"limit":       count,
		"offset":      offset,
		"has_more":    hasMore,
		"path_filter": "blog",
	})
	return string(b)
}

func TestListSendsPathQueryAndPagesWithHasMore(t *testing.T) {
	api, s := newFakeAPI(t,
		reply{status: 200, body: listPage(0, 2, 3, true)},
		reply{status: 200, body: listPage(2, 1, 3, false)},
	)

	// A timeout must not cancel the context that Next reuses.
	res, err := s.Images.List(context.Background(), sdkgo.Int64(2), nil, sdkgo.String("blog"),
		operations.WithOperationTimeout(5*time.Second))
	require.NoError(t, err)

	first := api.only()
	assert.Equal(t, http.MethodGet, first.Method)
	assert.Equal(t, "/api/v1/images", first.RawPath)
	assert.Equal(t, map[string][]string{"limit": {"2"}, "path": {"blog"}}, first.Query)

	page := res.ImageListResponse
	require.NotNil(t, page)
	assert.Len(t, page.Images, 2)
	assert.Equal(t, []components.FolderItem{{Name: "2024", ImageCount: 3}}, page.Folders)
	assert.Equal(t, "blog", *page.PathFilter)
	assert.Equal(t, components.VisibilityPublic, page.Images[0].Visibility)

	res, err = res.Next()
	require.NoError(t, err)
	require.Len(t, api.calls, 2)
	assert.Equal(t, map[string][]string{"limit": {"2"}, "offset": {"2"}, "path": {"blog"}}, api.calls[1].Query)
	assert.Len(t, res.ImageListResponse.Images, 1)

	res, err = res.Next()
	require.NoError(t, err)
	assert.Nil(t, res, "has_more=false ends the pages")
	assert.Len(t, api.calls, 2)
}

func TestListWithoutArgumentsSendsNoQuery(t *testing.T) {
	api, s := newFakeAPI(t, reply{status: 200, body: listPage(0, 0, 0, false)})

	res, err := s.Images.List(context.Background(), nil, nil, nil)
	require.NoError(t, err)
	assert.Empty(t, api.only().Query)

	next, err := res.Next()
	require.NoError(t, err)
	assert.Nil(t, next)
}

func TestSearchSendsQAndLimit(t *testing.T) {
	api, s := newFakeAPI(t, reply{status: 200, body: `{"results":[{"id":"abcdef1234567890","original_filename":"sunset beach.jpg",
		"sanitized_filename":"sunset-beach.jpg","paths":["sunset-beach"],"size":10,"uploaded_at":"2025-01-21T12:00:00Z",
		"url":"/john/sunset-beach","cdn_url":"https://img-src.io/i/john/sunset-beach.webp","visibility":"public"}],"total":1,"query":"sunset beach"}`})

	res, err := s.Images.Search(context.Background(), "sunset beach", sdkgo.Int64(10))
	require.NoError(t, err)

	call := api.only()
	assert.Equal(t, "/api/v1/images/search", call.RawPath)
	assert.Equal(t, map[string][]string{"q": {"sunset beach"}, "limit": {"10"}}, call.Query)
	require.Len(t, res.SearchResponse.Results, 1)
	assert.Equal(t, "sunset-beach.jpg", *res.SearchResponse.Results[0].SanitizedFilename)
	assert.Equal(t, "https://img-src.io/i/john/sunset-beach.webp", *res.SearchResponse.Results[0].CdnURL)
}

func TestGetMetadataAndDeleteUseTheImageID(t *testing.T) {
	api, s := newFakeAPI(t,
		reply{status: 200, body: `{"id":"abcdef1234567890","metadata":{"hash":"h","original_filename":"a.png","size":10,
			"uploaded_at":"2025-01-21T12:00:00Z","mime_type":"image/png","width":8,"height":8},
			"urls":{"original":"o","webp":"w","avif":"a","jpeg":"j","png":"p","jxl":"x"},"visibility":"private",
			"_links":{"self":"/api/v1/images/abcdef1234567890","delete":"/api/v1/images/abcdef1234567890"}}`},
		reply{status: 200, body: `{"success":true,"message":"Image deleted","deleted_paths":["blog/a"],"deleted_at":"2025-01-21T12:00:00Z"}`},
	)

	meta, err := s.Images.GetMetadata(context.Background(), "abcdef1234567890")
	require.NoError(t, err)
	assert.Equal(t, int64(8), *meta.MetadataResponse.Metadata.Width)
	assert.Equal(t, "x", meta.MetadataResponse.Urls.Jxl)
	assert.Equal(t, components.VisibilityPrivate, meta.MetadataResponse.Visibility)

	del, err := s.Images.Delete(context.Background(), "abcdef1234567890")
	require.NoError(t, err)
	assert.Equal(t, []string{"blog/a"}, del.DeleteResponse.DeletedPaths)

	require.Len(t, api.calls, 2)
	assert.Equal(t, "GET /api/v1/images/abcdef1234567890", api.calls[0].Method+" "+api.calls[0].RawPath)
	assert.Equal(t, "DELETE /api/v1/images/abcdef1234567890", api.calls[1].Method+" "+api.calls[1].RawPath)
}

func TestCreateSignedURLAlwaysSendsAJSONBody(t *testing.T) {
	const signed = `{"signed_url":"https://img-src.io/i/john/a.webp?sig=abc","expires_at":1704153600,"expires_in_seconds":3600}`
	api, s := newFakeAPI(t, reply{status: 200, body: signed})

	// The API reads expires_in_seconds from the JSON body, so a nil body
	// must still send "{}" for its default to apply.
	res, err := s.Images.CreateSignedURL(context.Background(), "abcdef1234567890", nil)
	require.NoError(t, err)
	_, err = s.Images.CreateSignedURL(context.Background(), "abcdef1234567890",
		&components.CreateSignedURLRequest{ExpiresInSeconds: sdkgo.Int64(600)})
	require.NoError(t, err)

	require.Len(t, api.calls, 2)
	for _, c := range api.calls {
		assert.Equal(t, http.MethodPost, c.Method)
		assert.Equal(t, "/api/v1/images/abcdef1234567890/signed-url", c.RawPath)
		assert.Equal(t, "application/json", c.ContentType)
	}
	assert.Equal(t, map[string]any{}, jsonOf(t, api.calls[0].Body))
	assert.Equal(t, map[string]any{"expires_in_seconds": float64(600)}, jsonOf(t, api.calls[1].Body))
	assert.Equal(t, int64(1704153600), res.SignedURLResponse.ExpiresAt)
}

func TestUpdateVisibilitySendsPatch(t *testing.T) {
	api, s := newFakeAPI(t, reply{status: 200, body: `{"id":"abcdef1234567890","visibility":"private","message":"Visibility updated to private"}`})

	res, err := s.Images.UpdateVisibility(context.Background(), "abcdef1234567890",
		components.UpdateVisibilityRequest{Visibility: components.VisibilityPrivate})
	require.NoError(t, err)

	call := api.only()
	assert.Equal(t, http.MethodPatch, call.Method)
	assert.Equal(t, "/api/v1/images/abcdef1234567890/visibility", call.RawPath)
	assert.Equal(t, map[string]any{"visibility": "private"}, jsonOf(t, call.Body))
	assert.Equal(t, components.VisibilityPrivate, res.UpdateVisibilityResponse.Visibility)
}

func TestDeletePathKeepsSlashesAndEscapesSegments(t *testing.T) {
	const deleted = `{"success":true,"message":"Path deleted","remaining_paths":["other/a"],"image_deleted":false,"deleted_at":"2025-01-21T12:00:00Z"}`
	api, s := newFakeAPI(t, reply{status: 200, body: deleted})

	res, err := s.Images.DeletePath(context.Background(), "john", "blog/2024/my photo%1.webp")
	require.NoError(t, err)

	call := api.only()
	assert.Equal(t, http.MethodDelete, call.Method)
	assert.Equal(t, "/api/v1/images/path/john/blog/2024/my%20photo%251.webp", call.RawPath)
	assert.Equal(t, []string{"other/a"}, res.PathDeleteResponse.RemainingPaths)
	assert.False(t, res.PathDeleteResponse.ImageDeleted)
}

const presetJSON = `{"id":"preset_abc123","name":"thumbnail","description":null,"params":{"w":200,"h":200,"fit":"cover"},
	"created_at":1704067200,"updated_at":1704067200,"usage_count":0}`

func TestPresetOperations(t *testing.T) {
	api, s := newFakeAPI(t,
		reply{status: 200, body: `{"presets":[` + presetJSON + `],"total":1}`},
		reply{status: 201, body: presetJSON},
		reply{status: 200, body: presetJSON},
		reply{status: 200, body: presetJSON},
		reply{status: 200, body: `{"success":true,"message":"Preset deleted"}`},
	)
	ctx := context.Background()

	list, err := s.Presets.ListPresets(ctx)
	require.NoError(t, err)
	require.Len(t, list.ListPresetsResponse.Presets, 1)
	assert.Nil(t, list.ListPresetsResponse.Presets[0].Description)
	assert.Equal(t, float64(200), list.ListPresetsResponse.Presets[0].Params["w"])

	created, err := s.Presets.CreatePreset(ctx, &components.CreatePresetRequest{
		Name:   "thumbnail",
		Params: map[string]any{"w": 200, "h": 200, "fit": "cover"},
	})
	require.NoError(t, err)
	assert.Equal(t, "preset_abc123", created.Preset.ID)

	_, err = s.Presets.GetPreset(ctx, "preset_abc123")
	require.NoError(t, err)

	_, err = s.Presets.UpdatePreset(ctx, "preset_abc123", &components.UpdatePresetRequest{
		Description: optionalnullable.From[string](nil), // clear it
	})
	require.NoError(t, err)

	_, err = s.Presets.DeletePreset(ctx, "thumbnail")
	require.NoError(t, err)

	require.Len(t, api.calls, 5)
	got := make([]string, len(api.calls))
	for i, c := range api.calls {
		got[i] = c.Method + " " + c.RawPath
	}
	assert.Equal(t, []string{
		"GET /api/v1/settings/presets",
		"POST /api/v1/settings/presets",
		"GET /api/v1/settings/presets/preset_abc123",
		"PUT /api/v1/settings/presets/preset_abc123",
		"DELETE /api/v1/settings/presets/thumbnail", // by name, not ID
	}, got)
	assert.Equal(t, map[string]any{"name": "thumbnail", "params": map[string]any{"w": float64(200), "h": float64(200), "fit": "cover"}},
		jsonOf(t, api.calls[1].Body))
	assert.Equal(t, map[string]any{"description": nil}, jsonOf(t, api.calls[3].Body))
}

const userSettingsJSON = `{"id":"user_123","username":"john","email":"john@example.com","plan":"pro",
	"delivery_formats":["webp","avif"],"default_quality":80,"default_fit_mode":"cover","theme":"system","language":"en",
	"created_at":1704067200,"updated_at":1704067200,"total_uploads":12,"storage_used_bytes":2048}`

func TestSettingsGetAndUpdate(t *testing.T) {
	api, s := newFakeAPI(t,
		reply{status: 200, body: `{"settings":` + userSettingsJSON + `}`},
		reply{status: 200, body: `{"settings":` + userSettingsJSON + `,"message":"Settings updated successfully"}`},
	)
	ctx := context.Background()

	got, err := s.Settings.Get(ctx)
	require.NoError(t, err)
	st := got.SettingsResponse.Settings
	assert.Equal(t, "john", st.Username)
	assert.Nil(t, st.DefaultMaxWidth, "omitted when unset")
	assert.Equal(t, []string{"webp", "avif"}, st.DeliveryFormats)

	upd, err := s.Settings.Update(ctx, &components.UpdateSettingsRequest{
		DefaultQuality:  sdkgo.Int64(85),
		DefaultMaxWidth: optionalnullable.From[int64](nil),
	})
	require.NoError(t, err)
	assert.Equal(t, "Settings updated successfully", upd.SettingsUpdateResponse.Message)

	require.Len(t, api.calls, 2)
	assert.Equal(t, "GET /api/v1/settings", api.calls[0].Method+" "+api.calls[0].RawPath)
	assert.Equal(t, "PUT /api/v1/settings", api.calls[1].Method+" "+api.calls[1].RawPath)
	assert.Equal(t, map[string]any{"default_quality": float64(85), "default_max_width": nil}, jsonOf(t, api.calls[1].Body))

	// A nil request is an empty update, not "null".
	_, err = s.Settings.Update(ctx, nil)
	require.NoError(t, err)
	require.Len(t, api.calls, 3)
	assert.Equal(t, map[string]any{}, jsonOf(t, api.calls[2].Body))
}

func TestUsageParsesPlanStatusAndUnlimitedLimits(t *testing.T) {
	api, s := newFakeAPI(t, reply{status: 200, body: `{"plan":"pro","plan_name":"Pro","plan_status":"cancelled",
		"subscription_ends_at":1706745600,
		"plan_limits":{"max_uploads_per_month":null,"max_storage_bytes":10737418240,"max_bandwidth_per_month":null,
			"max_api_requests_per_month":null,"max_transformations_per_month":50000},
		"total_images":12,"storage_used_bytes":1048576,"storage_used_mb":1,"storage_used_gb":0.0009765625,
		"current_period":{"period":"2025-01","period_start":1704067200,"period_end":1706745600,"uploads":3,
			"bandwidth_bytes":0,"api_requests":40,"transformations":7},
		"credits":{"storage_bytes":0,"api_requests":0,"transformations":0}}`},
		reply{status: 200, body: `{"plan":"free","plan_name":"Free Plan","plan_status":"none","subscription_ends_at":null,
		"plan_limits":{"max_uploads_per_month":100,"max_storage_bytes":1,"max_bandwidth_per_month":1,
			"max_api_requests_per_month":1,"max_transformations_per_month":1},
		"total_images":0,"storage_used_bytes":0,"storage_used_mb":0,"storage_used_gb":0,
		"current_period":{"period":"2025-01","period_start":1,"period_end":2,"uploads":0,"bandwidth_bytes":0,"api_requests":0,"transformations":0},
		"credits":{"storage_bytes":0,"api_requests":0,"transformations":0}}`},
	)

	res, err := s.Usage.Get(context.Background())
	require.NoError(t, err)
	assert.Equal(t, "GET /api/v1/usage", api.calls[0].Method+" "+api.calls[0].RawPath)

	u := res.UsageResponse
	assert.Equal(t, components.PlanStatusCancelled, u.PlanStatus)
	assert.True(t, u.PlanStatus.ToPointer().IsExact())
	assert.Equal(t, int64(1706745600), *u.SubscriptionEndsAt)
	assert.Nil(t, u.PlanLimits.MaxUploadsPerMonth, "null means unlimited")
	assert.Equal(t, int64(50000), *u.PlanLimits.MaxTransformationsPerMonth)
	assert.Equal(t, int64(7), u.CurrentPeriod.Transformations)

	res, err = s.Usage.Get(context.Background())
	require.NoError(t, err)
	assert.Equal(t, components.PlanStatusNone, res.UsageResponse.PlanStatus)
	assert.Nil(t, res.UsageResponse.SubscriptionEndsAt)
}

func TestRateLimitIsRetriedAfterRetryAfter(t *testing.T) {
	api, s := newFakeAPI(t,
		reply{status: 429, headers: map[string]string{"Retry-After": "0"},
			body: `{"error":{"code":"RATE_LIMIT_EXCEEDED","message":"Too many requests","status":429,"retry_after":1704067260}}`},
		reply{status: 200, headers: map[string]string{"X-RateLimit-Remaining": "99"}, body: `{"settings":` + userSettingsJSON + `}`},
	)

	res, err := s.Settings.Get(context.Background())
	require.NoError(t, err)
	assert.Len(t, api.calls, 2)
	assert.Equal(t, "99", res.HTTPMeta.Response.Header.Get("X-RateLimit-Remaining"))
}

func TestQuota429WithoutRetryAfterIsNotRetried(t *testing.T) {
	ops := map[string]func(s *sdkgo.Imgsrc) error{
		"POST upload": func(s *sdkgo.Imgsrc) error {
			_, err := s.Images.Upload(context.Background(), &operations.UploadImageRequestBody{
				File: &operations.File{FileName: "a.png", Content: []byte("x")},
			})
			return err
		},
		"GET usage": func(s *sdkgo.Imgsrc) error { _, err := s.Usage.Get(context.Background()); return err },
	}
	for name, op := range ops {
		t.Run(name, func(t *testing.T) {
			api, s := newFakeAPI(t, reply{status: 429,
				body: `{"error":{"code":"LIMIT_EXCEEDED","message":"Monthly upload limit reached","status":429}}`})

			err := op(s)

			var e *apierrors.ErrorResponse
			require.ErrorAs(t, err, &e)
			assert.Equal(t, "LIMIT_EXCEEDED", e.Error_.Code)
			assert.Len(t, api.calls, 1)
		})
	}
}

// A 5xx can follow a committed write: the upload handler answers 500 when a
// step after its D1 batch fails, and the preset handler when the KV write
// after its INSERT fails. A retried POST would then meet 409
// DUPLICATE_IMAGE or DUPLICATE_NAME instead of the original error, so POST
// is retried only on the rate limit's 429, which the API sends before any
// handler runs. Other methods still retry 5xx.
func TestServerErrorRetriesByMethod(t *testing.T) {
	const serverError = `{"error":{"code":"INTERNAL_SERVER_ERROR","message":"m","status":500}}`
	cases := []struct {
		name      string
		status    int
		ok        string
		op        func(s *sdkgo.Imgsrc) error
		wantCalls int
	}{
		{"POST upload", 500, uploadResponseJSON, func(s *sdkgo.Imgsrc) error {
			_, err := s.Images.Upload(context.Background(), &operations.UploadImageRequestBody{
				File: &operations.File{FileName: "a.png", Content: []byte("x")},
			})
			return err
		}, 1},
		{"POST create preset", 503, presetJSON, func(s *sdkgo.Imgsrc) error {
			_, err := s.Presets.CreatePreset(context.Background(), &components.CreatePresetRequest{Name: "a", Params: map[string]any{}})
			return err
		}, 1},
		{"POST signed URL", 502, `{"signed_url":"u","expires_at":1}`, func(s *sdkgo.Imgsrc) error {
			_, err := s.Images.CreateSignedURL(context.Background(), "abcdef1234567890", nil)
			return err
		}, 1},
		{"GET preset", 500, presetJSON, func(s *sdkgo.Imgsrc) error {
			_, err := s.Presets.GetPreset(context.Background(), "preset_abc123")
			return err
		}, 2},
		{"PUT preset", 503, presetJSON, func(s *sdkgo.Imgsrc) error {
			_, err := s.Presets.UpdatePreset(context.Background(), "preset_abc123", nil)
			return err
		}, 2},
		{"DELETE image", 502, `{"success":true,"message":"Image deleted","deleted_paths":[],"deleted_at":"2025-01-21T12:00:00Z"}`,
			func(s *sdkgo.Imgsrc) error {
				_, err := s.Images.Delete(context.Background(), "abcdef1234567890")
				return err
			}, 2},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			api, s := newFakeAPI(t, reply{status: tc.status, body: serverError}, reply{status: 200, body: tc.ok})

			err := tc.op(s)

			assert.Len(t, api.calls, tc.wantCalls)
			if tc.wantCalls == 1 {
				var e *apierrors.ErrorResponse
				require.ErrorAs(t, err, &e)
				assert.Equal(t, tc.status, e.HTTPMeta.Response.StatusCode)
			} else {
				require.NoError(t, err)
			}
		})
	}
}

func TestRetryAfterIsWaitedWhenItFitsTheRetryBudget(t *testing.T) {
	api, s := newFakeAPI(t,
		reply{status: 429, headers: map[string]string{"Retry-After": "1"},
			body: `{"error":{"code":"RATE_LIMIT_EXCEEDED","message":"Too many requests","status":429,"retry_after":1704067260}}`},
		reply{status: 200, body: `{"settings":` + userSettingsJSON + `}`},
	)

	start := time.Now()
	_, err := s.Settings.Get(context.Background(), operations.WithRetries(retry.Config{
		Strategy: "backoff",
		Backoff:  &retry.BackoffStrategy{InitialInterval: 1, MaxInterval: 5, Exponent: 1, MaxElapsedTime: 5000},
	}))

	require.NoError(t, err)
	assert.Len(t, api.calls, 2)
	assert.GreaterOrEqual(t, time.Since(start), 900*time.Millisecond)
}

func TestRetryAfterBeyondTheRetryBudgetReturnsThe429AtOnce(t *testing.T) {
	api, s := newFakeAPI(t, reply{status: 429, headers: map[string]string{"Retry-After": "60"},
		body: `{"error":{"code":"RATE_LIMIT_EXCEEDED","message":"Too many requests","status":429,"retry_after":1704067260}}`})

	start := time.Now()
	_, err := s.Usage.Get(context.Background()) // fastRetries: MaxElapsedTime 2 s

	var e *apierrors.ErrorResponse
	require.ErrorAs(t, err, &e)
	assert.Equal(t, "RATE_LIMIT_EXCEEDED", e.Error_.Code)
	assert.Equal(t, "60", e.HTTPMeta.Response.Header.Get("Retry-After"))
	assert.Len(t, api.calls, 1)
	assert.Less(t, time.Since(start), time.Second)
}

func TestBackoffNeverWaitsPastMaxElapsedTime(t *testing.T) {
	api, s := newFakeAPI(t, reply{status: 503, body: `{"error":{"code":"SERVICE_UNAVAILABLE","message":"m","status":503}}`})

	start := time.Now()
	_, err := s.Usage.Get(context.Background(), operations.WithRetries(retry.Config{
		Strategy: "backoff",
		// The first backoff wait is 750-1250 ms, far past the 200 ms budget.
		Backoff: &retry.BackoffStrategy{InitialInterval: 1000, MaxInterval: 1000, Exponent: 1, MaxElapsedTime: 200},
	}))

	var e *apierrors.ErrorResponse
	require.ErrorAs(t, err, &e)
	assert.Equal(t, 503, e.HTTPMeta.Response.StatusCode)
	assert.Len(t, api.calls, 2, "one retry, after the wait was cut to the time left")
	assert.Less(t, time.Since(start), 600*time.Millisecond)
}

func TestRetriesGiveUpWithTheLastError(t *testing.T) {
	api, s := newFakeAPI(t, reply{status: 429, headers: map[string]string{"Retry-After": "0"},
		body: `{"error":{"code":"RATE_LIMIT_EXCEEDED","message":"Too many requests","status":429,"retry_after":1704067260}}`})

	_, err := s.Usage.Get(context.Background(), operations.WithRetries(retry.Config{
		Strategy: "backoff",
		Backoff:  &retry.BackoffStrategy{InitialInterval: 1, MaxInterval: 1, Exponent: 1, MaxElapsedTime: 20},
	}))

	var e *apierrors.ErrorResponse
	require.ErrorAs(t, err, &e)
	assert.Equal(t, int64(1704067260), *e.Error_.RetryAfter)
	assert.Greater(t, len(api.calls), 1)
}

func TestValidationErrorDetails(t *testing.T) {
	_, s := newFakeAPI(t, reply{status: 400, body: `{"error":{"code":"VALIDATION_ERROR","message":"Request validation failed",
		"status":400,"details":[{"path":"expires_in_seconds","message":"Too small: expected number to be >=60","code":"too_small"}]}}`})

	_, err := s.Images.CreateSignedURL(context.Background(), "abcdef1234567890",
		&components.CreateSignedURLRequest{ExpiresInSeconds: sdkgo.Int64(1)})

	var e *apierrors.ErrorResponse
	require.ErrorAs(t, err, &e)
	assert.Equal(t, []components.ValidationIssue{{
		Path: "expires_in_seconds", Message: "Too small: expected number to be >=60", Code: "too_small",
	}}, e.Error_.Details)
}

func TestNonJSONErrorIsAPIError(t *testing.T) {
	_, s := newFakeAPI(t, reply{status: 502, headers: map[string]string{"Content-Type": "text/html"}, body: "<html>bad gateway</html>"})

	_, err := s.Usage.Get(context.Background(), operations.WithRetries(retry.Config{Strategy: "none"}))

	var e *apierrors.APIError
	require.ErrorAs(t, err, &e)
	assert.Equal(t, 502, e.StatusCode)
	assert.Equal(t, "<html>bad gateway</html>", e.Body)
}

func TestOptionsOverrideServerAndHeaders(t *testing.T) {
	api, _ := newFakeAPI(t, reply{status: 200, body: `{"settings":` + userSettingsJSON + `}`})

	s := sdkgo.New(sdkgo.WithServerURL("http://127.0.0.1:1"), sdkgo.WithSecurity("Bearer imgsrc_already_prefixed"))
	_, err := s.Settings.Get(context.Background(),
		operations.WithServerURL(api.url+"/"),
		operations.WithSetHeaders(map[string]string{"X-E2E-Run": "1"}))
	require.NoError(t, err)

	call := api.only()
	assert.Equal(t, "/api/v1/settings", call.RawPath)
	assert.Equal(t, "Bearer imgsrc_already_prefixed", call.Header.Get("Authorization"))
	assert.Equal(t, "1", call.Header.Get("X-E2E-Run"))
	assert.Contains(t, call.Header.Get("User-Agent"), "sdk/go 0.4.1")
	assert.Equal(t, "0.4.1", s.SDKVersion)
}

func TestUploadSendsNonASCIIFileNamesRaw(t *testing.T) {
	api, s := newFakeAPI(t, reply{status: 201, body: uploadResponseJSON})

	_, err := s.Images.Upload(context.Background(), &operations.UploadImageRequestBody{
		File: &operations.File{FileName: `사진 "1".jpg`, Content: []byte("jpeg-bytes")},
	})
	require.NoError(t, err)

	_, file, _ := multipartFields(t, api.only())
	// Browsers send raw UTF-8 in filename=, not RFC 2231 filename*=.
	assert.Equal(t, `form-data; name="file"; filename="사진 \"1\".jpg"`, file.Header.Get("Content-Disposition"))
	assert.Equal(t, `사진 "1".jpg`, file.FileName())
}

func TestPathParametersRejectEmptyAndDotSegments(t *testing.T) {
	api, s := newFakeAPI(t, reply{status: 200, body: `{}`})
	ctx := context.Background()

	for _, p := range []string{"", ".", ".."} {
		calls := map[string]func() error{
			"GetMetadata":     func() error { _, err := s.Images.GetMetadata(ctx, p); return err },
			"Delete":          func() error { _, err := s.Images.Delete(ctx, p); return err },
			"CreateSignedURL": func() error { _, err := s.Images.CreateSignedURL(ctx, p, nil); return err },
			"UpdateVisibility": func() error {
				_, err := s.Images.UpdateVisibility(ctx, p, components.UpdateVisibilityRequest{})
				return err
			},
			"DeletePath user": func() error { _, err := s.Images.DeletePath(ctx, p, "abcdef1234567890"); return err },
			"DeletePath file": func() error { _, err := s.Images.DeletePath(ctx, "john", "blog/"+p+"/a.png"); return err },
			"GetPreset":       func() error { _, err := s.Presets.GetPreset(ctx, p); return err },
			"UpdatePreset":    func() error { _, err := s.Presets.UpdatePreset(ctx, p, nil); return err },
			"DeletePreset":    func() error { _, err := s.Presets.DeletePreset(ctx, p); return err },
		}
		for name, call := range calls {
			assert.Error(t, call(), "%s(%q)", name, p)
		}
	}
	_, err := s.Images.DeletePath(ctx, "john", "../../abcdef1234567890")
	assert.Error(t, err)
	assert.Empty(t, api.calls)
}

// flakyClient fails the first call with err, then sends requests for real.
// http.Client wraps transport errors in *url.Error; raw skips that, as a
// custom HTTPClient might.
type flakyClient struct {
	err   error
	raw   bool
	calls int
}

func (c *flakyClient) Do(req *http.Request) (*http.Response, error) {
	c.calls++
	if c.calls == 1 {
		if c.raw {
			return nil, c.err
		}
		return nil, &url.Error{Op: req.Method, URL: req.URL.String(), Err: c.err}
	}
	return http.DefaultClient.Do(req)
}

func TestConnectionErrorRetries(t *testing.T) {
	refused := &net.OpError{Op: "dial", Net: "tcp", Err: errors.New("connection refused")}
	reset := &net.OpError{Op: "read", Err: errors.New("connection reset by peer")}
	noConnectionRetries := fastRetries
	noConnectionRetries.RetryConnectionErrors = false

	// Each method calls a preset operation, which all decode presetJSON.
	ops := map[string]func(s *sdkgo.Imgsrc) error{
		http.MethodPost: func(s *sdkgo.Imgsrc) error {
			_, err := s.Presets.CreatePreset(context.Background(), &components.CreatePresetRequest{Name: "a", Params: map[string]any{}})
			return err
		},
		http.MethodGet: func(s *sdkgo.Imgsrc) error {
			_, err := s.Presets.GetPreset(context.Background(), "preset_abc123")
			return err
		},
		http.MethodPut: func(s *sdkgo.Imgsrc) error {
			_, err := s.Presets.UpdatePreset(context.Background(), "preset_abc123", nil)
			return err
		},
	}

	cases := []struct {
		name      string
		method    string
		err       error
		raw       bool
		config    retry.Config
		wantCalls int
	}{
		{"refused dial is retried even for POST", http.MethodPost, refused, false, fastRetries, 2},
		{"dial timeout is retried even for POST", http.MethodPost, &net.OpError{Op: "dial", Net: "tcp", Err: os.ErrDeadlineExceeded}, false, fastRetries, 2},
		{"read timeout after sending a POST is not retried", http.MethodPost, &net.OpError{Op: "read", Net: "tcp", Err: os.ErrDeadlineExceeded}, false, fastRetries, 1},
		{"EOF after sending a POST is not retried", http.MethodPost, io.EOF, false, fastRetries, 1},
		{"temporary DNS failure is retried", http.MethodPost, &net.OpError{Op: "dial", Err: &net.DNSError{Err: "server misbehaving", IsTemporary: true}}, false, fastRetries, 2},
		{"unknown host is not retried", http.MethodPost, &net.OpError{Op: "dial", Err: &net.DNSError{Err: "no such host", IsNotFound: true}}, false, fastRetries, 1},
		{"reset after sending a POST is not retried", http.MethodPost, reset, false, fastRetries, 1},
		{"reset after sending a GET is retried", http.MethodGet, reset, false, fastRetries, 2},
		{"EOF after sending a PUT is retried", http.MethodPut, io.EOF, false, fastRetries, 2},
		{"read timeout on a GET is retried", http.MethodGet, &net.OpError{Op: "read", Net: "tcp", Err: os.ErrDeadlineExceeded}, false, fastRetries, 2},
		{"RetryConnectionErrors false turns connection retries off", http.MethodGet, refused, false, noConnectionRetries, 1},
		{"an error that is not a *url.Error is not retried", http.MethodGet, errors.New("custom client failed"), true, fastRetries, 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			api, _ := newFakeAPI(t, reply{status: 200, body: presetJSON})
			client := &flakyClient{err: tc.err, raw: tc.raw}
			s := sdkgo.New(sdkgo.WithServerURL(api.url), sdkgo.WithClient(client), sdkgo.WithRetryConfig(tc.config))

			err := ops[tc.method](s)

			assert.Equal(t, tc.wantCalls, client.calls)
			if tc.wantCalls == 2 {
				require.NoError(t, err)
				require.Len(t, api.calls, 1)
				assert.Equal(t, tc.method, api.calls[0].Method)
			} else {
				require.Error(t, err)
				assert.ErrorIs(t, err, tc.err)
				assert.Empty(t, api.calls)
			}
		})
	}
}

var noRetries = operations.WithRetries(retry.Config{Strategy: "none"})

// captureClient answers every request with one canned JSON body and keeps the
// requests, so a test can see where the SDK sends them without a server.
type captureClient struct {
	body string
	reqs []*http.Request
}

func (c *captureClient) Do(req *http.Request) (*http.Response, error) {
	c.reqs = append(c.reqs, req)
	return &http.Response{
		StatusCode: http.StatusOK,
		Header:     http.Header{"Content-Type": {"application/json"}},
		Body:       io.NopCloser(strings.NewReader(c.body)),
		Request:    req,
	}, nil
}

func TestServerSelection(t *testing.T) {
	settings := `{"settings":` + userSettingsJSON + `}`

	t.Run("production by default", func(t *testing.T) {
		c := &captureClient{body: settings}
		_, err := sdkgo.New(sdkgo.WithClient(c)).Settings.Get(context.Background())
		require.NoError(t, err)
		require.Len(t, c.reqs, 1)
		assert.Equal(t, "https://api.img-src.io/api/v1/settings", c.reqs[0].URL.String())
		assert.Empty(t, c.reqs[0].Header.Get("Authorization"), "no key configured, no header")
	})

	t.Run("templated server URL", func(t *testing.T) {
		c := &captureClient{body: settings}
		s := sdkgo.New(sdkgo.WithClient(c),
			sdkgo.WithTemplatedServerURL("https://{host}/", map[string]string{"host": "api.example.test"}))
		_, err := s.Settings.Get(context.Background())
		require.NoError(t, err)
		assert.Equal(t, "https://api.example.test/api/v1/settings", c.reqs[0].URL.String())
	})

	t.Run("server index out of range panics", func(t *testing.T) {
		assert.Panics(t, func() { sdkgo.New(sdkgo.WithServerIndex(len(sdkgo.ServerList))) })
		assert.Panics(t, func() { sdkgo.New(sdkgo.WithServerIndex(-1)) })
	})
}

func TestSecuritySourceRunsForEachRequest(t *testing.T) {
	api, _ := newFakeAPI(t, reply{status: 200, body: `{"settings":` + userSettingsJSON + `}`})
	ctx := context.Background()

	n := 0
	s := sdkgo.New(sdkgo.WithServerURL(api.url), sdkgo.WithSecuritySource(func(context.Context) (components.Security, error) {
		n++
		return components.Security{BearerAuth: fmt.Sprintf("imgsrc_key_%d", n)}, nil
	}))
	_, err := s.Settings.Get(ctx)
	require.NoError(t, err)
	_, err = s.Settings.Get(ctx)
	require.NoError(t, err)
	require.Len(t, api.calls, 2)
	assert.Equal(t, "Bearer imgsrc_key_1", api.calls[0].Header.Get("Authorization"))
	assert.Equal(t, "Bearer imgsrc_key_2", api.calls[1].Header.Get("Authorization"))

	// A failing source stops the call before anything is sent.
	errVault := errors.New("vault unavailable")
	s = sdkgo.New(sdkgo.WithServerURL(api.url), sdkgo.WithSecuritySource(func(context.Context) (components.Security, error) {
		return components.Security{}, errVault
	}))
	_, err = s.Settings.Get(ctx)
	assert.ErrorIs(t, err, errVault)
	assert.Len(t, api.calls, 2)
}

// hangingServer answers nothing until the client gives up.
func hangingServer(t *testing.T) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		<-r.Context().Done()
	}))
	t.Cleanup(srv.Close)
	return srv.URL
}

func TestTimeouts(t *testing.T) {
	serverURL := hangingServer(t)
	ctx := context.Background()
	none := sdkgo.WithRetryConfig(retry.Config{Strategy: "none"})

	cases := []struct {
		name string
		sdk  []sdkgo.SDKOption
		op   []operations.Option
	}{
		{"client timeout", []sdkgo.SDKOption{sdkgo.WithTimeout(20 * time.Millisecond), none}, nil},
		{"operation timeout overrides the client's", []sdkgo.SDKOption{sdkgo.WithTimeout(time.Hour), none},
			[]operations.Option{operations.WithOperationTimeout(20 * time.Millisecond)}},
		// A timed-out attempt is retryable, so only the timeout ends the
		// default five-minute retry loop.
		{"timeout bounds the default retries", []sdkgo.SDKOption{sdkgo.WithTimeout(50 * time.Millisecond)}, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := sdkgo.New(append([]sdkgo.SDKOption{sdkgo.WithServerURL(serverURL)}, tc.sdk...)...)
			start := time.Now()
			_, err := s.Usage.Get(ctx, tc.op...)
			assert.ErrorIs(t, err, context.DeadlineExceeded)
			assert.Less(t, time.Since(start), 5*time.Second)
		})
	}
}

func TestCancelEndsARetryAfterWait(t *testing.T) {
	api, s := newFakeAPI(t, reply{status: 429, headers: map[string]string{"Retry-After": "60"},
		body: `{"error":{"code":"RATE_LIMIT_EXCEEDED","message":"Too many requests","status":429,"retry_after":1704067260}}`})

	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(20*time.Millisecond, cancel)
	start := time.Now()
	_, err := s.Usage.Get(ctx, operations.WithRetries(retry.Config{
		Strategy: "backoff",
		Backoff:  &retry.BackoffStrategy{InitialInterval: 1, MaxInterval: 5, Exponent: 1, MaxElapsedTime: 120000},
	}))

	assert.ErrorIs(t, err, context.Canceled)
	assert.Less(t, time.Since(start), 5*time.Second, "the 60 s Retry-After wait must end with the context")
	assert.Len(t, api.calls, 1)
}

func TestErrorStatusesBecomeErrorResponse(t *testing.T) {
	cases := []struct {
		status int
		code   string
	}{
		{401, "UNAUTHORIZED"},
		{403, "FORBIDDEN"}, // presets and private images on the Free plan
		{404, "NOT_FOUND"},
		{500, "INTERNAL_SERVER_ERROR"},
	}
	for _, tc := range cases {
		t.Run(tc.code, func(t *testing.T) {
			api, s := newFakeAPI(t, reply{status: tc.status,
				body: fmt.Sprintf(`{"error":{"code":%q,"message":"m","status":%d}}`, tc.code, tc.status)})

			res, err := s.Presets.ListPresets(context.Background(), noRetries)

			assert.Nil(t, res)
			var e *apierrors.ErrorResponse
			require.ErrorAs(t, err, &e)
			assert.Equal(t, tc.code, e.Error_.Code)
			assert.Equal(t, int64(tc.status), e.Error_.Status)
			assert.Equal(t, tc.status, e.HTTPMeta.Response.StatusCode)
			assert.Nil(t, e.ExistingImage)
			assert.Len(t, api.calls, 1)
		})
	}
}

func TestResponsesTheSDKCannotDecode(t *testing.T) {
	cases := []struct {
		name    string
		reply   reply
		status  int    // 0: not an *apierrors.APIError
		message string // APIError.Message, or a substring of the error
	}{
		{"2xx that is not JSON", reply{status: 200, body: "<html>ok</html>", headers: map[string]string{"Content-Type": "text/html"}},
			200, "unknown content-type received: text/html"},
		{"2xx with malformed JSON", reply{status: 200, body: `{"plan":`}, 0, "error unmarshaling json response body"},
		{"status outside 2xx-5xx", reply{status: 304}, 304, "unknown status code returned"},
		{"JSON error body without a code", reply{status: 404, body: `{"message":"Not Found"}`}, 404, "API error occurred"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, s := newFakeAPI(t, tc.reply)

			res, err := s.Usage.Get(context.Background(), noRetries)

			assert.Nil(t, res)
			require.Error(t, err)
			var e *apierrors.APIError
			if tc.status == 0 {
				assert.False(t, errors.As(err, &e))
				assert.Contains(t, err.Error(), tc.message)
				return
			}
			require.ErrorAs(t, err, &e)
			assert.Equal(t, tc.status, e.StatusCode)
			assert.Equal(t, tc.message, e.Message)
			assert.Equal(t, tc.reply.body, e.Body)
			assert.Equal(t, tc.status, e.RawResponse.StatusCode)
			assert.Contains(t, e.Error(), fmt.Sprintf("Status %d", tc.status))
		})
	}
}

func TestJSONContentTypeWithCharsetDecodes(t *testing.T) {
	_, s := newFakeAPI(t, reply{status: 200, headers: map[string]string{"Content-Type": "application/json; charset=UTF-8"},
		body: `{"settings":` + userSettingsJSON + `}`})

	res, err := s.Settings.Get(context.Background())
	require.NoError(t, err)
	assert.Equal(t, "john", res.SettingsResponse.Settings.Username)
}

func TestHTTPMetaKeepsTheResponseBodyAndDropsTheRequestBody(t *testing.T) {
	_, s := newFakeAPI(t, reply{status: 201, body: uploadResponseJSON})

	res, err := s.Images.Upload(context.Background(), &operations.UploadImageRequestBody{
		File: &operations.File{FileName: "a.png", Content: []byte("png-bytes")},
	})
	require.NoError(t, err)

	raw, err := io.ReadAll(res.HTTPMeta.Response.Body)
	require.NoError(t, err)
	assert.Equal(t, uploadResponseJSON, string(raw))
	assert.Equal(t, http.NoBody, res.HTTPMeta.Request.Body)
	assert.Nil(t, res.HTTPMeta.Request.GetBody)
}

func TestUploadFromAFile(t *testing.T) {
	api, s := newFakeAPI(t, reply{status: 201, body: uploadResponseJSON})
	path := filepath.Join(t.TempDir(), "scan")
	require.NoError(t, os.WriteFile(path, []byte("file-bytes"), 0o600))
	f, err := os.Open(path)
	require.NoError(t, err)
	t.Cleanup(func() { _ = f.Close() })

	_, err = s.Images.Upload(context.Background(), &operations.UploadImageRequestBody{
		File: &operations.File{FileName: "scan", Content: f},
	})
	require.NoError(t, err)

	_, file, data := multipartFields(t, api.only())
	assert.Equal(t, "scan", file.FileName())
	assert.Equal(t, "application/octet-stream", file.Header.Get("Content-Type"), "no extension, no known type")
	assert.Equal(t, "file-bytes", string(data))
}

func TestUploadReadErrorIsReturnedWithoutCallingTheAPI(t *testing.T) {
	api, s := newFakeAPI(t, reply{status: 201, body: uploadResponseJSON})
	errDisk := errors.New("disk gone")

	_, err := s.Images.Upload(context.Background(), &operations.UploadImageRequestBody{
		File: &operations.File{FileName: "a.png", Content: iotest.ErrReader(errDisk)},
	})
	assert.ErrorIs(t, err, errDisk)
	assert.Empty(t, api.calls)
}

func TestUploadPathConflictReturnsTheExistingImage(t *testing.T) {
	existing := strings.Replace(uploadResponseJSON, `"is_new": true`, `"is_new": false`, 1)
	_, s := newFakeAPI(t, reply{status: 409, body: `{
		"error": {"code": "PATH_CONFLICT", "message": "An image already exists at this path", "status": 409},
		"existing_image": ` + existing + `}`})

	_, err := s.Images.Upload(context.Background(), &operations.UploadImageRequestBody{
		File:       &operations.File{FileName: "photo.png", Content: []byte("other-bytes")},
		TargetPath: sdkgo.String("blog/2024"),
	})

	var e *apierrors.ErrorResponse
	require.ErrorAs(t, err, &e)
	assert.Equal(t, "PATH_CONFLICT", e.Error_.Code)
	require.NotNil(t, e.ExistingImage)
	assert.Equal(t, []string{"blog/2024/photo.jpg"}, e.ExistingImage.Paths)
}

func TestListNextStopsOnAnEmptyPage(t *testing.T) {
	// has_more with no images would otherwise request the same offset forever.
	api, s := newFakeAPI(t, reply{status: 200, body: listPage(0, 0, 5, true)})

	res, err := s.Images.List(context.Background(), nil, nil, nil)
	require.NoError(t, err)
	next, err := res.Next()
	require.NoError(t, err)
	assert.Nil(t, next)
	assert.Len(t, api.calls, 1)
}

func TestListNextReturnsTheNextPagesError(t *testing.T) {
	api, s := newFakeAPI(t,
		reply{status: 200, body: listPage(0, 2, 4, true)},
		reply{status: 500, body: `{"error":{"code":"INTERNAL_SERVER_ERROR","message":"m","status":500}}`},
	)

	res, err := s.Images.List(context.Background(), nil, nil, nil, noRetries)
	require.NoError(t, err)
	next, err := res.Next()

	assert.Nil(t, next)
	var e *apierrors.ErrorResponse
	require.ErrorAs(t, err, &e)
	assert.Equal(t, int64(500), e.Error_.Status)
	require.Len(t, api.calls, 2, "Next reuses the call's options, so it is not retried either")
	assert.Equal(t, map[string][]string{"offset": {"2"}}, api.calls[1].Query)
}

func TestParametersAreEscaped(t *testing.T) {
	api, s := newFakeAPI(t, reply{status: 200, body: `{}`})
	ctx := context.Background()

	_, err := s.Images.GetMetadata(ctx, "a/b?c#d e")
	require.NoError(t, err)
	_, err = s.Presets.DeletePreset(ctx, "my preset/v2")
	require.NoError(t, err)
	_, err = s.Images.DeletePath(ctx, "jo hn", "a?b/c#d.png")
	require.NoError(t, err)
	_, err = s.Images.Search(ctx, "a&b=c #1", nil)
	require.NoError(t, err)

	require.Len(t, api.calls, 4)
	assert.Equal(t, "/api/v1/images/a%2Fb%3Fc%23d%20e", api.calls[0].RawPath)
	assert.Equal(t, "/api/v1/settings/presets/my%20preset%2Fv2", api.calls[1].RawPath)
	assert.Equal(t, "/api/v1/images/path/jo%20hn/a%3Fb/c%23d.png", api.calls[2].RawPath)
	for _, c := range api.calls[:3] {
		assert.Empty(t, c.Query, "a ? in a path parameter must not start a query")
	}
	assert.Equal(t, map[string][]string{"q": {"a&b=c #1"}}, api.calls[3].Query)
}

func TestDeletePathRejectsALeadingSlash(t *testing.T) {
	// A leading "/" leaves an empty segment, like "", "." and "..": the SDKs
	// reject it before sending rather than guess which path was meant.
	api, s := newFakeAPI(t, reply{status: 200, body: `{}`})

	for _, in := range []string{"/a.png", "//blog/a.png", "/", "", "blog/", "blog//a.png"} {
		_, err := s.Images.DeletePath(context.Background(), "john", in)
		assert.Error(t, err, "%q leaves an empty segment", in)
	}
	assert.Empty(t, api.calls)
}

// A TLS handshake that times out never sent the request, so even a POST is
// retried.
func TestTLSHandshakeTimeoutIsRetriedForPOST(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_, _ = io.WriteString(w, presetJSON)
	}))
	t.Cleanup(srv.Close)
	// The first connection goes to a listener that accepts and stays silent.
	silent, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { _ = silent.Close() })
	go func() {
		for {
			conn, err := silent.Accept()
			if err != nil {
				return
			}
			t.Cleanup(func() { _ = conn.Close() })
		}
	}()

	var dials atomic.Int32
	transport := srv.Client().Transport.(*http.Transport).Clone()
	transport.TLSHandshakeTimeout = 50 * time.Millisecond
	transport.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
		if dials.Add(1) == 1 {
			addr = silent.Addr().String()
		}
		return (&net.Dialer{}).DialContext(ctx, network, addr)
	}
	s := sdkgo.New(sdkgo.WithServerURL(srv.URL), sdkgo.WithClient(&http.Client{Transport: transport}), sdkgo.WithRetryConfig(fastRetries))

	res, err := s.Presets.CreatePreset(context.Background(), &components.CreatePresetRequest{Name: "a", Params: map[string]any{}})

	require.NoError(t, err)
	assert.Equal(t, "preset_abc123", res.Preset.ID)
	assert.Equal(t, int32(2), dials.Load())
}

// A certificate the client does not trust fails the same way on every
// attempt, so it is not retried even though nothing was sent.
func TestTLSCertificateErrorIsNotRetried(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("the request must not reach the server")
	}))
	srv.Config.ErrorLog = log.New(io.Discard, "", 0) // the rejected handshake logs
	t.Cleanup(srv.Close)

	var dials atomic.Int32
	transport := &http.Transport{DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
		dials.Add(1)
		return (&net.Dialer{}).DialContext(ctx, network, addr)
	}}
	s := sdkgo.New(sdkgo.WithServerURL(srv.URL), sdkgo.WithClient(&http.Client{Transport: transport}), sdkgo.WithRetryConfig(fastRetries))

	_, err := s.Usage.Get(context.Background())

	var certErr *tls.CertificateVerificationError
	require.ErrorAs(t, err, &certErr)
	assert.Equal(t, int32(1), dials.Load())
}

// The API may already have acted on a request whose response headers never
// came, so a POST is not retried after such a timeout; a GET is.
func TestResponseHeaderTimeoutRetriesOnlyIdempotentMethods(t *testing.T) {
	var mu sync.Mutex
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		mu.Lock()
		calls++
		n := calls
		mu.Unlock()
		if n == 1 {
			<-r.Context().Done() // the client gives up waiting for headers
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, presetJSON)
	}))
	t.Cleanup(srv.Close)

	ops := map[string]struct {
		op        func(s *sdkgo.Imgsrc) error
		wantCalls int
	}{
		"POST": {func(s *sdkgo.Imgsrc) error {
			_, err := s.Presets.CreatePreset(context.Background(), &components.CreatePresetRequest{Name: "a", Params: map[string]any{}})
			return err
		}, 1},
		"GET": {func(s *sdkgo.Imgsrc) error {
			_, err := s.Presets.GetPreset(context.Background(), "preset_abc123")
			return err
		}, 2},
	}
	for name, tc := range ops {
		t.Run(name, func(t *testing.T) {
			mu.Lock()
			calls = 0
			mu.Unlock()
			client := &http.Client{Transport: &http.Transport{ResponseHeaderTimeout: 50 * time.Millisecond}}
			s := sdkgo.New(sdkgo.WithServerURL(srv.URL), sdkgo.WithClient(client), sdkgo.WithRetryConfig(fastRetries))

			err := tc.op(s)

			mu.Lock()
			defer mu.Unlock()
			assert.Equal(t, tc.wantCalls, calls)
			if tc.wantCalls == 1 {
				require.Error(t, err)
				var urlErr *url.Error
				require.ErrorAs(t, err, &urlErr)
				assert.True(t, urlErr.Timeout())
			} else {
				require.NoError(t, err)
			}
		})
	}
}
