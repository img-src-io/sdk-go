package operations

import (
	"testing"

	"github.com/img-src-io/sdk-go/models/components"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestUpdateVisibilityResponse_Getters(t *testing.T) {
	t.Parallel()

	t.Run("with response body", func(t *testing.T) {
		t.Parallel()
		r := UpdateVisibilityResponse{
			UpdateVisibilityResponse: &components.UpdateVisibilityResponse{
				ID:         "img_resp",
				Visibility: components.VisibilityPrivate,
				Message:    "Updated",
			},
		}
		resp := r.GetUpdateVisibilityResponse()
		require.NotNil(t, resp)
		assert.Equal(t, "img_resp", resp.ID)
		assert.Equal(t, components.VisibilityPrivate, resp.Visibility)
		assert.Equal(t, "Updated", resp.Message)
	})

	t.Run("nil response body", func(t *testing.T) {
		t.Parallel()
		r := UpdateVisibilityResponse{}
		assert.Nil(t, r.GetUpdateVisibilityResponse())
	})

	t.Run("nil receiver", func(t *testing.T) {
		t.Parallel()
		var r *UpdateVisibilityResponse
		assert.Equal(t, components.HTTPMetadata{}, r.GetHTTPMeta())
		assert.Nil(t, r.GetUpdateVisibilityResponse())
	})
}

func TestUpdateVisibilityResponse_MarshalJSON(t *testing.T) {
	t.Parallel()
	r := UpdateVisibilityResponse{
		UpdateVisibilityResponse: &components.UpdateVisibilityResponse{
			ID:         "img_m",
			Visibility: components.VisibilityPublic,
			Message:    "done",
		},
	}
	data, err := r.MarshalJSON()
	require.NoError(t, err)
	assert.NotEmpty(t, data)
}
