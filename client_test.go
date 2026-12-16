package sdkgo_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"mime/multipart"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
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
	mu      sync.Mutex
	replies []reply
	calls   []recorded
}

func newFakeAPI(t *testing.T, replies ...reply) (*fakeAPI, *sdkgo.Imgsrc) {
	t.Helper()
	f := &fakeAPI{t: t, replies: replies}
	srv := httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(srv.Close)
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
	require.NoError(f.t, err)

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
		reply{status: 500, body: `{"error":{"code":"INTERNAL_SERVER_ERROR","message":"Failed to upload image","status":500}}`},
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

	res, err := s.Images.DeletePath(context.Background(), "john", "/blog/2024/my photo%1.webp")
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
	api, s := newFakeAPI(t, reply{status: 429,
		body: `{"error":{"code":"LIMIT_EXCEEDED","message":"Monthly upload limit reached","status":429}}`})

	_, err := s.Images.Upload(context.Background(), &operations.UploadImageRequestBody{
		File: &operations.File{FileName: "a.png", Content: []byte("x")},
	})

	var e *apierrors.ErrorResponse
	require.ErrorAs(t, err, &e)
	assert.Equal(t, "LIMIT_EXCEEDED", e.Error_.Code)
	assert.Len(t, api.calls, 1)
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
	srv := httptest.NewServer(http.HandlerFunc(api.serve))
	t.Cleanup(srv.Close)

	s := sdkgo.New(sdkgo.WithServerURL("http://127.0.0.1:1"), sdkgo.WithSecurity("Bearer imgsrc_already_prefixed"))
	_, err := s.Settings.Get(context.Background(),
		operations.WithServerURL(srv.URL+"/"),
		operations.WithSetHeaders(map[string]string{"X-E2E-Run": "1"}))
	require.NoError(t, err)

	call := api.only()
	assert.Equal(t, "/api/v1/settings", call.RawPath)
	assert.Equal(t, "Bearer imgsrc_already_prefixed", call.Header.Get("Authorization"))
	assert.Equal(t, "1", call.Header.Get("X-E2E-Run"))
	assert.Contains(t, call.Header.Get("User-Agent"), "sdk/go 0.4.0")
	assert.Equal(t, "0.4.0", s.SDKVersion)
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
type flakyClient struct {
	err   error
	calls int
}

func (c *flakyClient) Do(req *http.Request) (*http.Response, error) {
	c.calls++
	if c.calls == 1 {
		return nil, &url.Error{Op: req.Method, URL: req.URL.String(), Err: c.err}
	}
	return http.DefaultClient.Do(req)
}

func TestConnectionErrorRetries(t *testing.T) {
	cases := []struct {
		name      string
		err       error
		wantCalls int
	}{
		{"refused dial is retried even for POST", &net.OpError{Op: "dial", Net: "tcp", Err: errors.New("connection refused")}, 2},
		{"temporary DNS failure is retried", &net.OpError{Op: "dial", Err: &net.DNSError{Err: "server misbehaving", IsTemporary: true}}, 2},
		{"unknown host is not retried", &net.OpError{Op: "dial", Err: &net.DNSError{Err: "no such host", IsNotFound: true}}, 1},
		{"reset after sending a POST is not retried", &net.OpError{Op: "read", Err: errors.New("connection reset by peer")}, 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			api, _ := newFakeAPI(t, reply{status: 201, body: presetJSON})
			srv := httptest.NewServer(http.HandlerFunc(api.serve))
			t.Cleanup(srv.Close)
			client := &flakyClient{err: tc.err}
			s := sdkgo.New(sdkgo.WithServerURL(srv.URL), sdkgo.WithClient(client), sdkgo.WithRetryConfig(fastRetries))

			_, err := s.Presets.CreatePreset(context.Background(), &components.CreatePresetRequest{Name: "a", Params: map[string]any{}})

			assert.Equal(t, tc.wantCalls, client.calls)
			if tc.wantCalls == 2 {
				require.NoError(t, err)
				assert.Len(t, api.calls, 1)
			} else {
				require.Error(t, err)
				assert.Empty(t, api.calls)
			}
		})
	}
}
