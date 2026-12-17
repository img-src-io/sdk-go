# img-src Go SDK

Go client for the [img-src](https://img-src.io) image API: upload images, list and search them, manage transformation presets, and read settings and usage.

[![Go Reference](https://pkg.go.dev/badge/github.com/img-src-io/sdk-go.svg)](https://pkg.go.dev/github.com/img-src-io/sdk-go)
[![CI](https://github.com/img-src-io/sdk-go/actions/workflows/ci.yml/badge.svg)](https://github.com/img-src-io/sdk-go/actions/workflows/ci.yml)
[![Go Report Card](https://goreportcard.com/badge/github.com/img-src-io/sdk-go)](https://goreportcard.com/report/github.com/img-src-io/sdk-go)
[![Go Version](https://img.shields.io/github/go-mod/go-version/img-src-io/sdk-go)](https://github.com/img-src-io/sdk-go)
[![License: MIT](https://img.shields.io/badge/License-MIT-blue.svg)](https://opensource.org/licenses/MIT)

## Installation

```bash
go get github.com/img-src-io/sdk-go
```

The module needs Go 1.22 or later.

## Quick start

Create an API key (it starts with `imgsrc_`) at https://img-src.io/settings.

```go
package main

import (
	"context"
	"fmt"
	"log"
	"os"

	sdkgo "github.com/img-src-io/sdk-go"
	"github.com/img-src-io/sdk-go/models/operations"
)

func main() {
	ctx := context.Background()
	s := sdkgo.New(sdkgo.WithSecurity(os.Getenv("IMGSRC_API_KEY")))

	data, err := os.ReadFile("photo.jpg")
	if err != nil {
		log.Fatal(err)
	}

	res, err := s.Images.Upload(ctx, &operations.UploadImageRequestBody{
		File:       &operations.File{FileName: "photo.jpg", Content: data},
		TargetPath: sdkgo.String("blog/2024"), // a folder: stored as blog/2024/photo.jpg
	})
	if err != nil {
		log.Fatal(err)
	}

	fmt.Println(res.UploadResponse.Paths[0])              // blog/2024/photo.jpg
	fmt.Println(res.UploadResponse.AvailableFormats.Webp) // https://img-src.io/i/<user>/blog/2024/photo.webp
}
```

## Operations

All methods take a `context.Context` first and optional `operations.Option` values last.

| Method | API call | Notes |
|--------|----------|-------|
| `Images.Upload(ctx, *operations.UploadImageRequestBody)` | `POST /api/v1/images` | `TargetPath` is a folder |
| `Images.List(ctx, limit, offset *int64, path *string)` | `GET /api/v1/images` | `path` filters by folder; paginated with `Next()` |
| `Images.Search(ctx, q string, limit *int64)` | `GET /api/v1/images/search` | matches file names |
| `Images.GetMetadata(ctx, id)` | `GET /api/v1/images/{id}` | |
| `Images.Delete(ctx, id)` | `DELETE /api/v1/images/{id}` | deletes every path |
| `Images.CreateSignedURL(ctx, id, *components.CreateSignedURLRequest)` | `POST /api/v1/images/{id}/signed-url` | Pro; body may be nil (1 hour) |
| `Images.UpdateVisibility(ctx, id, components.UpdateVisibilityRequest)` | `PATCH /api/v1/images/{id}/visibility` | private needs Pro |
| `Images.DeletePath(ctx, username, filepath)` | `DELETE /api/v1/images/path/{username}/{filepath}` | deletes the image with its last path; `filepath` must not start with `/` |
| `Presets.ListPresets(ctx)` | `GET /api/v1/settings/presets` | Pro |
| `Presets.CreatePreset(ctx, *components.CreatePresetRequest)` | `POST /api/v1/settings/presets` | Pro |
| `Presets.GetPreset(ctx, id)` | `GET /api/v1/settings/presets/{id}` | Pro |
| `Presets.UpdatePreset(ctx, id, *components.UpdatePresetRequest)` | `PUT /api/v1/settings/presets/{id}` | Pro |
| `Presets.DeletePreset(ctx, name)` | `DELETE /api/v1/settings/presets/{name}` | Pro; takes the name, not the ID |
| `Settings.Get(ctx)` | `GET /api/v1/settings` | |
| `Settings.Update(ctx, *components.UpdateSettingsRequest)` | `PUT /api/v1/settings` | only set fields change |
| `Usage.Get(ctx)` | `GET /api/v1/usage` | plan, limits and current period |

Each method returns an `operations.*Response` holding the decoded body (for example `res.UploadResponse`) and `HTTPMeta` with the raw `*http.Request` and `*http.Response`. Request and response types live in `models/components` and are documented on [pkg.go.dev](https://pkg.go.dev/github.com/img-src-io/sdk-go).

An API key can call all of these. Account management (API keys, passkeys, account deletion, subscriptions) needs a signed-in session and is not part of the SDK.

### Uploads

`TargetPath` names a folder. The API appends the sanitized `File.FileName`, so `TargetPath: "blog/2024"` with `FileName: "photo.jpg"` stores `blog/2024/photo.jpg`. Leave `TargetPath` nil to store the image at the root. `File.Content` takes a `[]byte` or any `io.Reader`, such as an `*os.File`.

Uploading content you already uploaded, or a name that already exists in the folder (the extension is ignored), fails with a 409 `*apierrors.ErrorResponse`. Its `Error_.Code` is `DUPLICATE_IMAGE` or `PATH_CONFLICT`, and `ExistingImage` describes the image already stored.

### Optional and nullable fields

Use `sdkgo.String`, `sdkgo.Int64` or `sdkgo.Pointer` for optional arguments. A few update fields can also be cleared with `null`; they use `optionalnullable.OptionalNullable[T]`:

```go
_, err := s.Presets.UpdatePreset(ctx, presetID, &components.UpdatePresetRequest{
	Description: optionalnullable.From[string](nil), // send "description": null to clear it
})
```

Leave the field unset (its zero value) to keep the current value, and use `optionalnullable.From(&v)` to set it.

## Pagination

`Images.List` returns a response whose `Next` fetches the following page. `Next` returns nil after the last page.

```go
res, err := s.Images.List(ctx, sdkgo.Int64(50), nil, sdkgo.String("blog"))
for err == nil && res != nil {
	for _, img := range res.ImageListResponse.Images {
		fmt.Println(img.ID, img.Paths)
	}
	res, err = res.Next()
}
if err != nil {
	log.Fatal(err)
}
```

## Error handling

An operation returns a response or an error, never both. API errors come in two types:

- `*apierrors.ErrorResponse` when the API sent its JSON error body. `Error_` holds `Code`, `Message` and `Status`; validation errors (`VALIDATION_ERROR`) list the failing fields in `Error_.Details`, and rate-limit errors carry the reset time in `Error_.RetryAfter`. `HTTPMeta.Response` gives access to the headers.
- `*apierrors.APIError` for any other error response, with `StatusCode`, `Body` and `RawResponse`.

```go
_, err := s.Images.GetMetadata(ctx, "abcdef1234567890")

var errResp *apierrors.ErrorResponse
var apiErr *apierrors.APIError
switch {
case errors.As(err, &errResp):
	log.Printf("%s: %s", errResp.Error_.Code, errResp.Error_.Message) // NOT_FOUND: Image not found
case errors.As(err, &apiErr):
	log.Printf("HTTP %d: %s", apiErr.StatusCode, apiErr.Body)
case err != nil:
	log.Print(err) // network error, timeout, invalid input
}
```

## Rate limits and retries

The API allows 100 requests per minute on the Free plan and 500 on Pro. Every response carries `X-RateLimit-Limit`, `X-RateLimit-Remaining` and `X-RateLimit-Reset`:

```go
res, err := s.Usage.Get(ctx)
if err == nil {
	fmt.Println(res.HTTPMeta.Response.Header.Get("X-RateLimit-Remaining"))
}
```

By default the SDK retries with exponential backoff for up to five minutes (`MaxElapsedTime`) when a request fails to connect, when the API answers 5xx, and when it answers 429 with a `Retry-After` header (the per-minute rate limit), waiting as long as that header says. Some failures are not retried:

- A 429 without `Retry-After`, such as the monthly upload limit (`LIMIT_EXCEEDED`), is returned at once because retrying cannot help.
- A 429 whose `Retry-After` is longer than the time left before `MaxElapsedTime` is returned at once instead of waited out. No wait between attempts runs past `MaxElapsedTime`.
- POST requests change state on the server: `Images.Upload` stores an image, `Presets.CreatePreset` a preset, and `Images.CreateSignedURL` mints a URL and revokes the image's previous one. They are retried only when the connection failed before the request was sent (connection refused, DNS failure, dial or TLS handshake timeout) and on a 429 with `Retry-After`, which the API sends before it handles the request. A timeout waiting for the response, a reset or EOF after sending, and any 5xx are returned to you: the API may already have stored the image or preset, and a retry of an upload or preset would fail with 409. GET, PUT, PATCH and DELETE requests keep the rules above.

Override the strategy for one call with `operations.WithRetries`, or for every call with `sdkgo.WithRetryConfig`:

```go
noRetries := retry.Config{Strategy: "none"}
res, err := s.Settings.Get(ctx, operations.WithRetries(noRetries))

s = sdkgo.New(
	sdkgo.WithSecurity(apiKey),
	sdkgo.WithRetryConfig(retry.Config{
		Strategy: "backoff",
		Backoff: &retry.BackoffStrategy{
			InitialInterval: 500,   // ms
			MaxInterval:     5000,  // ms
			Exponent:        1.5,
			MaxElapsedTime:  30000, // ms
		},
		RetryConnectionErrors: true,
	}),
)
```

## Timeouts and other options

| Option | Scope | Effect |
|--------|-------|--------|
| `sdkgo.WithTimeout(d)` | client | deadline for each call, retries included |
| `operations.WithOperationTimeout(d)` | one call | same, for one call |
| `sdkgo.WithServerURL(url)` | client | use another API host |
| `operations.WithServerURL(url)` | one call | same, for one call |
| `operations.WithSetHeaders(map)` | one call | add or replace request headers |
| `sdkgo.WithClient(c)` | client | use your own `HTTPClient` (default: `http.Client` with a 60 s timeout) |
| `sdkgo.WithSecuritySource(fn)` | client | look up the API key on every call |

`WithClient` accepts anything with `Do(*http.Request) (*http.Response, error)`, so you can add proxies, tracing or custom transports:

```go
s := sdkgo.New(
	sdkgo.WithSecurity(apiKey),
	sdkgo.WithClient(&http.Client{Timeout: 30 * time.Second}),
)
```

## Development

```bash
go build ./... && go vet ./... && go test ./...
golangci-lint run
```

The tests run against a local `httptest` server. `e2e_test.go` calls the live API and runs only when `IMGSRC_API_KEY` and `IMGSRC_SERVER_URL` are set.

The SDK is pre-1.0, so a minor version may contain breaking changes; pin the version you use. Bug reports and pull requests are welcome; see [CONTRIBUTING.md](CONTRIBUTING.md).
