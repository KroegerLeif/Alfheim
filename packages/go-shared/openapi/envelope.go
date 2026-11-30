package openapi

// ErrorEnvelope documents the error body of ADR 0011:
// {"detail": {"code", "message", "errors"?}}.
type ErrorEnvelope struct {
	Detail ErrorDetail `json:"detail"`
}

// ErrorDetail carries the stable code clients branch on and a human message.
type ErrorDetail struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	// Errors lists the rejected fields of a 422 validation error.
	Errors []FieldError `json:"errors,omitempty"`
}

// FieldError is one rejected request field.
type FieldError struct {
	Field   string `json:"field"`
	Message string `json:"message"`
}

// LegacyError documents the {"error", "message"} body older Go handlers still
// answer until they move to ErrorEnvelope (#893).
type LegacyError struct {
	Error   string `json:"error"`
	Message string `json:"message"`
}
