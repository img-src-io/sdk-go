package components

type ErrorDetail struct {
	// Error code (e.g., NOT_FOUND, UNAUTHORIZED, VALIDATION_ERROR)
	Code string `json:"code"`
	// Human-readable error message
	Message string `json:"message"`
	// HTTP status code
	Status int64 `json:"status"`
	// Request path (optional)
	Path *string `json:"path,omitzero"`
	// RetryAfter is the Unix time (seconds) when the rate limit resets. Set
	// on 429 RATE_LIMIT_EXCEEDED responses.
	RetryAfter *int64 `json:"retry_after,omitzero"`
	// Details lists the failed fields of a 400 VALIDATION_ERROR response.
	Details []ValidationIssue `json:"details,omitzero"`
}

// ValidationIssue describes one request field that failed validation.
type ValidationIssue struct {
	// Path is the dotted path of the field, such as "expires_in_seconds".
	Path    string `json:"path"`
	Message string `json:"message"`
	Code    string `json:"code"`
}

func (e *ErrorDetail) GetCode() string {
	if e == nil {
		return ""
	}
	return e.Code
}

func (e *ErrorDetail) GetMessage() string {
	if e == nil {
		return ""
	}
	return e.Message
}

func (e *ErrorDetail) GetStatus() int64 {
	if e == nil {
		return 0
	}
	return e.Status
}

func (e *ErrorDetail) GetPath() *string {
	if e == nil {
		return nil
	}
	return e.Path
}

func (e *ErrorDetail) GetRetryAfter() *int64 {
	if e == nil {
		return nil
	}
	return e.RetryAfter
}

func (e *ErrorDetail) GetDetails() []ValidationIssue {
	if e == nil {
		return nil
	}
	return e.Details
}
