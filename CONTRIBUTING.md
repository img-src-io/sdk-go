# Contributing to img-src Go SDK

Thank you for your interest in contributing!

## How to Contribute

### Bug Reports

Open an issue with:

- A clear and descriptive title
- Steps to reproduce the issue
- Expected and actual behavior
- SDK version, Go version, and OS
- Relevant code snippets or error messages

### Feature Requests

Open an issue describing:

- The use case and problem you're trying to solve
- Your proposed solution (if any)

### Documentation

PRs for README and documentation improvements are welcome.

### API Changes

If the SDK is missing an endpoint or parameter, or does not match the API's behavior, open an issue in this repository: <https://github.com/img-src-io/sdk-go/issues>.

## Development

The SDK is written and maintained by hand; no code generator is involved. Edit the Go files directly.

```bash
go build ./... && go vet ./... && go test ./...
golangci-lint run
gofmt -l .
```

Tests fake the API with `net/http/httptest` and check the request the SDK sends. When you change an operation, add or extend a test in `client_test.go`.

## Code of Conduct

Please read our [Code of Conduct](CODE_OF_CONDUCT.md) before contributing.

## Questions?

Feel free to open an issue or reach out at <support@img-src.io>.
