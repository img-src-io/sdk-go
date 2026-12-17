package sdkgo_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math/rand"
	"os"
	"testing"
	"time"

	sdkgo "github.com/img-src-io/sdk-go"
	"github.com/img-src-io/sdk-go/models/apierrors"
	"github.com/img-src-io/sdk-go/models/components"
	"github.com/img-src-io/sdk-go/models/operations"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestE2EIntegration(t *testing.T) {
	apiKey := os.Getenv("IMGSRC_API_KEY")
	serverURL := os.Getenv("IMGSRC_SERVER_URL")
	if apiKey == "" || serverURL == "" {
		t.Skip("IMGSRC_API_KEY or IMGSRC_SERVER_URL not set, skipping E2E test")
	}

	ctx := context.Background()

	s := sdkgo.New(
		sdkgo.WithSecurity(apiKey),
		sdkgo.WithServerURL(serverURL),
	)

	// Track uploaded image ID for cleanup
	var uploadedImageID string
	defer func() {
		if uploadedImageID != "" {
			t.Logf("Cleanup: deleting image %s", uploadedImageID)
			_, err := s.Images.Delete(ctx, uploadedImageID)
			if err != nil {
				t.Logf("Cleanup warning: failed to delete image: %v", err)
			}
		}
	}()

	// Generate unique 8x8 PNG
	img := image.NewRGBA(image.Rect(0, 0, 8, 8))
	rng := rand.New(rand.NewSource(time.Now().UnixNano()))
	for y := 0; y < 8; y++ {
		for x := 0; x < 8; x++ {
			img.Set(x, y, color.RGBA{
				R: uint8(rng.Intn(256)),
				G: uint8(rng.Intn(256)),
				B: uint8(rng.Intn(256)),
				A: 255,
			})
		}
	}
	var pngBuf bytes.Buffer
	require.NoError(t, png.Encode(&pngBuf, img))
	pngData := pngBuf.Bytes()

	// A unique name keeps a leftover from an earlier run from causing a 409
	// PATH_CONFLICT, and makes the search below match only this upload.
	fileStem := fmt.Sprintf("go-e2e-%d", time.Now().UnixNano())
	fileName := fileStem + ".png"

	// ---- 1. GetSettings ----
	t.Run("GetSettings", func(t *testing.T) {
		res, err := s.Settings.Get(ctx)
		require.NoError(t, err)
		require.NotNil(t, res.SettingsResponse)

		settings := res.SettingsResponse.Settings
		t.Logf("Username: %s, Plan: %s", settings.Username, settings.Plan)
		assert.NotEmpty(t, settings.Username)
		assert.NotEmpty(t, settings.Plan)
	})

	// ---- 2. GetUsage ----
	t.Run("GetUsage", func(t *testing.T) {
		res, err := s.Usage.Get(ctx)
		require.NoError(t, err)
		require.NotNil(t, res.UsageResponse)

		usage := res.UsageResponse
		t.Logf("Plan: %s, TotalImages: %d", usage.Plan, usage.TotalImages)
		assert.NotEmpty(t, usage.Plan)
		assert.GreaterOrEqual(t, usage.TotalImages, int64(0))
	})

	// ---- 3. UploadImage ----
	t.Run("UploadImage", func(t *testing.T) {
		// TargetPath is a folder; the image is stored as __sdk_e2e_test/go/<fileName>.
		targetPath := sdkgo.String("__sdk_e2e_test/go")
		visibility := components.VisibilityPublic

		res, err := s.Images.Upload(ctx, &operations.UploadImageRequestBody{
			File: &operations.File{
				FileName: fileName,
				Content:  pngData,
			},
			TargetPath: targetPath,
			Visibility: &visibility,
		})
		require.NoError(t, err)
		require.NotNil(t, res.UploadResponse)

		uploadedImageID = res.UploadResponse.ID
		t.Logf("Uploaded image ID: %s, URL: %s", res.UploadResponse.ID, res.UploadResponse.URL)
		assert.NotEmpty(t, res.UploadResponse.ID)
		assert.NotEmpty(t, res.UploadResponse.URL)
		assert.Greater(t, res.UploadResponse.Size, int64(0))
		assert.Equal(t, components.VisibilityPublic, res.UploadResponse.Visibility)
		assert.Equal(t, []string{"__sdk_e2e_test/go/" + fileName}, res.UploadResponse.Paths)
	})

	require.NotEmpty(t, uploadedImageID, "Upload must succeed before continuing")

	// ---- 4. ListImages (polled) ----
	t.Run("ListImages", func(t *testing.T) {
		// An unfiltered list holds only root-level images, so only the
		// folder listing can show the upload.
		found := eventually(t, func() (bool, error) {
			res, err := s.Images.List(ctx, sdkgo.Int64(50), nil, sdkgo.String("__sdk_e2e_test/go"))
			if err != nil {
				return false, err
			}
			for _, img := range res.ImageListResponse.Images {
				if img.ID == uploadedImageID {
					return true, nil
				}
			}
			return false, nil
		})
		assert.True(t, found, "Uploaded image should appear in list")
	})

	// ---- 5. SearchImages (polled) ----
	t.Run("SearchImages", func(t *testing.T) {
		found := eventually(t, func() (bool, error) {
			res, err := s.Images.Search(ctx, fileStem, sdkgo.Int64(10))
			if err != nil {
				return false, err
			}
			for _, result := range res.SearchResponse.Results {
				if result.ID == uploadedImageID {
					return true, nil
				}
			}
			return false, nil
		})
		assert.True(t, found, "Uploaded image should appear in search results")
	})

	// ---- 6. GetImage (metadata) ----
	t.Run("GetImage", func(t *testing.T) {
		res, err := s.Images.GetMetadata(ctx, uploadedImageID)
		require.NoError(t, err)
		require.NotNil(t, res.MetadataResponse)

		meta := res.MetadataResponse
		t.Logf("Image metadata: ID=%s, Visibility=%s", meta.ID, meta.Visibility)
		assert.Equal(t, uploadedImageID, meta.ID)
		assert.Equal(t, components.VisibilityPublic, meta.Visibility)
	})

	// ---- 7. UpdateVisibility ----
	t.Run("UpdateVisibility", func(t *testing.T) {
		// Set to private
		res, err := s.Images.UpdateVisibility(ctx, uploadedImageID, components.UpdateVisibilityRequest{
			Visibility: components.VisibilityPrivate,
		})
		if err != nil {
			if isHTTPStatus(err, 403) {
				t.Skip("Private visibility requires Pro plan, skipping")
			}
			require.NoError(t, err)
		}
		require.NotNil(t, res.UpdateVisibilityResponse)
		assert.Equal(t, components.VisibilityPrivate, res.UpdateVisibilityResponse.Visibility)
		t.Logf("Visibility changed to private")

		// Set back to public
		res, err = s.Images.UpdateVisibility(ctx, uploadedImageID, components.UpdateVisibilityRequest{
			Visibility: components.VisibilityPublic,
		})
		require.NoError(t, err)
		require.NotNil(t, res.UpdateVisibilityResponse)
		assert.Equal(t, components.VisibilityPublic, res.UpdateVisibilityResponse.Visibility)
		t.Logf("Visibility changed back to public")
	})

	// ---- 8. CreateSignedURL (Pro only) ----
	t.Run("CreateSignedURL", func(t *testing.T) {
		res, err := s.Images.CreateSignedURL(ctx, uploadedImageID, &components.CreateSignedURLRequest{
			ExpiresInSeconds: sdkgo.Int64(3600),
		})
		if err != nil {
			if isHTTPStatus(err, 403) {
				t.Skip("CreateSignedURL requires Pro plan, skipping")
			}
			require.NoError(t, err)
		}
		require.NotNil(t, res.SignedURLResponse)
		t.Logf("Signed URL created: %s", res.SignedURLResponse.SignedURL)
		assert.NotEmpty(t, res.SignedURLResponse.SignedURL)
	})

	// ---- 9. Presets CRUD (Pro only) ----
	t.Run("Presets", func(t *testing.T) {
		// List presets
		listRes, err := s.Presets.ListPresets(ctx)
		if err != nil {
			if isHTTPStatus(err, 403) {
				t.Skip("Presets require Pro plan, skipping")
			}
			require.NoError(t, err)
		}
		require.NotNil(t, listRes.ListPresetsResponse)
		initialCount := listRes.ListPresetsResponse.Total
		t.Logf("Initial preset count: %d", initialCount)

		// Create preset
		presetName := fmt.Sprintf("e2e-test-%d", time.Now().UnixMilli())
		createRes, err := s.Presets.CreatePreset(ctx, &components.CreatePresetRequest{
			Name:        presetName,
			Description: sdkgo.String("E2E test preset"),
			Params: map[string]any{
				"w":   800,
				"h":   600,
				"fit": "cover",
			},
		})
		require.NoError(t, err)
		require.NotNil(t, createRes.Preset)
		presetID := createRes.Preset.ID
		t.Logf("Created preset: ID=%s, Name=%s", presetID, createRes.Preset.Name)
		assert.Equal(t, presetName, createRes.Preset.Name)

		currentPresetName := presetName
		defer func() {
			if currentPresetName == "" {
				return
			}
			_, delErr := s.Presets.DeletePreset(ctx, currentPresetName)
			if delErr != nil {
				t.Logf("Cleanup warning: failed to delete preset: %v", delErr)
			}
		}()

		// Get preset
		getRes, err := s.Presets.GetPreset(ctx, presetID)
		require.NoError(t, err)
		require.NotNil(t, getRes.Preset)
		assert.Equal(t, presetName, getRes.Preset.Name)
		t.Logf("Got preset: %s", getRes.Preset.Name)

		// Update preset
		updatedName := presetName + "-updated"
		updateRes, err := s.Presets.UpdatePreset(ctx, presetID, &components.UpdatePresetRequest{
			Name: sdkgo.String(updatedName),
			Params: map[string]any{
				"w":   1024,
				"h":   768,
				"fit": "contain",
			},
		})
		require.NoError(t, err)
		require.NotNil(t, updateRes.Preset)
		assert.Equal(t, updatedName, updateRes.Preset.Name)
		currentPresetName = updatedName
		t.Logf("Updated preset name to: %s", updateRes.Preset.Name)

		// Delete preset (API uses name, not UUID)
		delRes, err := s.Presets.DeletePreset(ctx, updatedName)
		require.NoError(t, err)
		require.NotNil(t, delRes.DeletePresetResponse)
		currentPresetName = "" // prevent defer cleanup
		t.Logf("Deleted preset: %s", updatedName)
	})

	// ---- 10. DeleteImage ----
	t.Run("DeleteImage", func(t *testing.T) {
		res, err := s.Images.Delete(ctx, uploadedImageID)
		require.NoError(t, err)
		require.NotNil(t, res.DeleteResponse)
		t.Logf("Deleted image: %s", uploadedImageID)

		// Clear so defer cleanup doesn't try again
		uploadedImageID = ""
	})

	// ---- 11. UpdateSettings ----
	t.Run("UpdateSettings", func(t *testing.T) {
		// Get current settings
		getRes, err := s.Settings.Get(ctx)
		require.NoError(t, err)
		originalQuality := getRes.SettingsResponse.Settings.DefaultQuality
		t.Logf("Original quality: %d", originalQuality)

		// Change quality
		newQuality := int64(75)
		if originalQuality == 75 {
			newQuality = 85
		}
		updateRes, err := s.Settings.Update(ctx, &components.UpdateSettingsRequest{
			DefaultQuality: &newQuality,
		})
		require.NoError(t, err)
		require.NotNil(t, updateRes.SettingsUpdateResponse)
		assert.Equal(t, newQuality, updateRes.SettingsUpdateResponse.Settings.DefaultQuality)
		t.Logf("Updated quality to: %d", newQuality)

		// Revert
		revertRes, err := s.Settings.Update(ctx, &components.UpdateSettingsRequest{
			DefaultQuality: &originalQuality,
		})
		require.NoError(t, err)
		require.NotNil(t, revertRes.SettingsUpdateResponse)
		assert.Equal(t, originalQuality, revertRes.SettingsUpdateResponse.Settings.DefaultQuality)
		t.Logf("Reverted quality to: %d", originalQuality)
	})
}

func isHTTPStatus(err error, statusCode int) bool {
	var apiErr *apierrors.APIError
	if errors.As(err, &apiErr) {
		return apiErr.StatusCode == statusCode
	}
	var errResp *apierrors.ErrorResponse
	if errors.As(err, &errResp) {
		return errResp.Error_.Status == int64(statusCode)
	}
	return false
}

// eventually calls check until it reports true, and gives up after 10
// seconds. The API is eventually consistent, so a new upload may take a moment
// to show up; the wait starts short and doubles up to one second.
func eventually(t *testing.T, check func() (bool, error)) bool {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	wait := 100 * time.Millisecond
	for attempt := 1; ; attempt++ {
		ok, err := check()
		require.NoError(t, err)
		if ok {
			return true
		}
		if time.Now().Add(wait).After(deadline) {
			return false
		}
		t.Logf("Attempt %d: not there yet, retrying in %s", attempt, wait)
		time.Sleep(wait)
		wait = min(2*wait, time.Second)
	}
}
