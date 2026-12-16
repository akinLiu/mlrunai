// Package apperr defines the application error type shared by the service and
// HTTP layers. Every error returned to clients is serialized as
// {"error":{"code":"...","message":"..."}}.
package apperr

import (
	"errors"
	"net/http"
)

// Error is an application-level error with a stable code and HTTP status.
type Error struct {
	Code    string
	Message string
	Status  int
}

func (e *Error) Error() string { return e.Code + ": " + e.Message }

// New builds an application error.
func New(status int, code, message string) *Error {
	return &Error{Code: code, Message: message, Status: status}
}

// Common error code constructors. Codes and statuses follow the API contract.

func Validation(message string) *Error {
	return New(http.StatusBadRequest, "VALIDATION_ERROR", message)
}

func Unauthorized(message string) *Error {
	return New(http.StatusUnauthorized, "UNAUTHORIZED", message)
}

func Forbidden(code, message string) *Error {
	return New(http.StatusForbidden, code, message)
}

func NotFound(message string) *Error {
	return New(http.StatusNotFound, "NOT_FOUND", message)
}

func Conflict(code, message string) *Error {
	return New(http.StatusConflict, code, message)
}

func Internal(message string) *Error {
	return New(http.StatusInternalServerError, "INTERNAL_ERROR", message)
}

// As extracts an *Error from err, if present.
func As(err error) (*Error, bool) {
	var ae *Error
	if errors.As(err, &ae) {
		return ae, true
	}
	return nil, false
}

// Typed constructors for specific contract error codes.

func RegistrationDisabled() *Error {
	return New(http.StatusForbidden, "REGISTRATION_DISABLED", "Registration is currently disabled")
}

func EmailTaken() *Error {
	return New(http.StatusConflict, "EMAIL_TAKEN", "An account with this email already exists")
}

func InvalidCredentials() *Error {
	return New(http.StatusUnauthorized, "INVALID_CREDENTIALS", "Invalid email or password")
}

func EmailNotVerified() *Error {
	return New(http.StatusForbidden, "EMAIL_NOT_VERIFIED", "Please verify your email address before signing in")
}

func AccountDisabled() *Error {
	return New(http.StatusForbidden, "ACCOUNT_DISABLED", "This account has been disabled")
}

func InvalidCode() *Error {
	return New(http.StatusBadRequest, "INVALID_CODE", "The verification code is invalid")
}

func CodeExpired() *Error {
	return New(http.StatusBadRequest, "CODE_EXPIRED", "The verification code has expired")
}

func TooManyRequests(message string) *Error {
	if message == "" {
		message = "Too many requests, please try again later"
	}
	return New(http.StatusTooManyRequests, "TOO_MANY_REQUESTS", message)
}

func DefaultProject() *Error {
	return New(http.StatusBadRequest, "DEFAULT_PROJECT", "The default project cannot be deleted")
}

func FileTooLarge() *Error {
	return New(http.StatusRequestEntityTooLarge, "FILE_TOO_LARGE", "The uploaded file exceeds the maximum allowed size")
}

func UnsupportedFileType() *Error {
	return New(http.StatusUnsupportedMediaType, "UNSUPPORTED_FILE_TYPE", "This file type is not supported")
}

func StorageQuotaExceeded() *Error {
	return New(http.StatusForbidden, "STORAGE_QUOTA_EXCEEDED", "Storage quota exceeded")
}

func ModelUnavailable(message string) *Error {
	if message == "" {
		message = "This model is currently unavailable"
	}
	return New(http.StatusUnprocessableEntity, "MODEL_UNAVAILABLE", message)
}

func InsufficientBalance() *Error {
	return New(http.StatusPaymentRequired, "INSUFFICIENT_BALANCE", "Insufficient available balance")
}

func IdempotencyConflict() *Error {
	return New(http.StatusConflict, "IDEMPOTENCY_CONFLICT", "The idempotency key was already used with a different request")
}

func ConcurrencyLimit() *Error {
	return New(http.StatusTooManyRequests, "CONCURRENCY_LIMIT", "Too many tasks in progress, please wait for a task to finish")
}

func TaskNotCancelable() *Error {
	return New(http.StatusConflict, "TASK_NOT_CANCELABLE", "This task can no longer be canceled")
}

func InvalidAPIKey() *Error {
	return New(http.StatusUnauthorized, "INVALID_API_KEY", "Invalid or revoked API key")
}

func ModelNotAllowed() *Error {
	return New(http.StatusForbidden, "MODEL_NOT_ALLOWED", "This API key is not allowed to use the requested model")
}

func SpendLimitExceeded() *Error {
	return New(http.StatusPaymentRequired, "SPEND_LIMIT_EXCEEDED", "The spend limit for this API key would be exceeded")
}

func RateLimited() *Error {
	return New(http.StatusTooManyRequests, "RATE_LIMITED", "Rate limit exceeded, please slow down")
}

func ForbiddenTarget(message string) *Error {
	if message == "" {
		message = "This operation is not allowed on the target account"
	}
	return New(http.StatusForbidden, "FORBIDDEN_TARGET", message)
}

func LastSuperAdmin() *Error {
	return New(http.StatusConflict, "LAST_SUPER_ADMIN", "Cannot demote the last super admin")
}

func InsufficientFundsForAdjust() *Error {
	return New(http.StatusUnprocessableEntity, "INSUFFICIENT_FUNDS_FOR_ADJUST", "The adjustment would make the available balance negative")
}

func InvalidTaskState(message string) *Error {
	if message == "" {
		message = "The task is not in a valid state for this operation"
	}
	return New(http.StatusConflict, "INVALID_TASK_STATE", message)
}
