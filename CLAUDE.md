# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

## Overview

This is the **img-src Go SDK** (`github.com/img-src-io/sdk-go`, package name `sdkgo`). It was bootstrapped from the img-src OpenAPI spec with Speakeasy and is now maintained by hand: edit the files directly. The API's behavior is the source of truth; the public spec has drifted from it before (for example the upload 409 body), so check a contract against the API's actual responses when they disagree.

Scope: the operations an `imgsrc_` API key can call (images, presets, settings, usage). Session-only endpoints (API keys, passkeys, account deletion, subscriptions) are deliberately left out.

## Commands

```bash
go build ./... && go vet ./... && go test ./...
golangci-lint run       # v2; non-blocking in CI
gofmt -l .
```

CI tests Go 1.22 (the `go` directive in go.mod), `oldstable` and `stable`. Keep the code buildable with Go 1.22.

## Architecture

```
imgsrc.go        → New(), SDKOption functions, pointer helpers, version
client.go        → shared transport send[T]: URL, auth, headers, retries, response and error decoding
images.go        → Images: Upload, List, Search, GetMetadata, Delete, CreateSignedURL, UpdateVisibility, DeletePath
presets.go       → Presets: ListPresets, CreatePreset, GetPreset, UpdatePreset, DeletePreset (by name)
settings.go      → Settings: Get, Update
usage.go         → Usage: Get

models/components/  → request and response bodies
models/operations/  → per-call Option functions, upload request type, response wrappers (decoded body + HTTPMeta)
models/apierrors/   → ErrorResponse (API JSON error body) and APIError (anything else)
internal/utils/     → JSON (un)marshalling for the models (json.go), retries
optionalnullable/   → three-state field: unset / null / value
retry/              → retry.Config and backoff strategy
types/              → Date, DateTime, BigInt helpers used by the JSON code
```

Every operation is a few lines: build an `apiRequest` (method, escaped path, query, JSON body or pre-encoded multipart body) and call `send[T]`, which returns the decoded body and `HTTPMeta`. Do not reintroduce per-operation copies of the transport.

### Contract points that are easy to get wrong

- Upload is multipart with the fields `file`, `target_path` and `visibility`. `target_path` is a folder; the API appends the file part's name.
- `Images.List` filters by folder with the query parameter `path`, and `Next()` pages with `has_more` and `offset + len(images)`.
- `DeletePreset` takes the preset name; `GetPreset` and `UpdatePreset` take the ID.
- A nil JSON request body is sent as `{}`, never `null`. `CreateSignedURL` depends on this: the API reads `expires_in_seconds` (default 3600) from the body.
- Errors: a 4xx/5xx JSON body `{"error": {...}}` becomes `*apierrors.ErrorResponse` (409 upload conflicts add `existing_image`); everything else becomes `*apierrors.APIError`.
- Retries cover connection errors, 5xx, and 429 only when it carries `Retry-After`. A 429 without it (monthly quota) must not be retried. A `Retry-After` longer than the time left in `MaxElapsedTime` returns the 429 at once, and no backoff wait runs past `MaxElapsedTime`.
- POST (`Upload`, `CreatePreset`, `CreateSignedURL`) is retried only on a 429 with `Retry-After`, which the rate limiter sends before any handler runs, and on failures before the request was sent: dial or DNS errors, and transient errors (timeout, EOF, reset) before net/http had a connection, which `utils.Do` detects with `httptrace`. Never on a 5xx or after sending: those handlers can answer 500 after they stored the result, and a retry then gets 409. Certificate and proxy-auth errors are never retried. The method decides this in `retryableResponse(method, res)` (`client.go`).
- `DeletePath` rejects a `filepath` that starts with `/` before sending (an empty segment); it used to trim the slash and delete the trimmed path.

### Key patterns

- **Options**: `SDKOption` functions on `New()`; per-call `operations.Option` (`WithRetries`, `WithOperationTimeout`, `WithServerURL`, `WithSetHeaders`).
- **Pagination**: `ListImagesResponse.Next()`; loop until it returns nil.
- **Pointer helpers**: `sdkgo.String()`, `sdkgo.Int64()`, `sdkgo.Pointer[T]()` for optional arguments.
- **OptionalNullable**: `optionalnullable.From(&v)` sets a value, `optionalnullable.From[T](nil)` sends `null`, the zero value leaves the field out.
- **Custom JSON**: models implement `MarshalJSON`/`UnmarshalJSON` through `internal/utils/json.go`, which understands `omitzero`, `const` and `default` tags and `OptionalNullable`.

### Tests

- `client_test.go` runs every operation against an `httptest` server and asserts the request the SDK sends (method, escaped path, query, JSON or multipart body) and how it parses API-shaped responses. Extend it when you change an operation.
- `models/...` and `optionalnullable/` test model getters and JSON.
- `e2e_test.go` calls the live API and skips unless `IMGSRC_API_KEY` and `IMGSRC_SERVER_URL` are set.

Tests use `github.com/stretchr/testify`. Run one with `go test . -run TestUploadSendsMultipartFieldsTheAPIReads`.

## Releasing

Bump `sdkVersion` in `imgsrc.go` (it also sets the User-Agent). A Go module is released by pushing a `v*` tag; there is no publish workflow.

## Pull Requests

Write PR titles and bodies in English. The body follows `.github/PULL_REQUEST_TEMPLATE.md`: Summary, Problem, Changes, Testing, Compatibility, Not covered, Follow-ups, Checklist. Drop sections that do not apply.
