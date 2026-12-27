package apperr

import (
	"errors"
	"fmt"
	"net/http"
)

const (
	CodeResyncRequired   = "resyncRequired"
	CodeNoPathForItem    = "noPathForItem"
	CodeHasExclusiveLock = "hasExclusiveLock"
	CodeHasSyncLock      = "hasSyncLock"
	CodeIsReadOnly       = "isReadOnly"
	CodeMfaCodeRequired  = "mfaCodeRequired"
)

type APIError struct {
	HTTPCode int
	Message  string
	Code     string
}

func (e *APIError) Error() string { return e.Message }

func New(httpCode int, message string) *APIError {
	return &APIError{HTTPCode: httpCode, Message: message}
}

func NewCode(httpCode int, message, code string) *APIError {
	return &APIError{HTTPCode: httpCode, Message: message, Code: code}
}

func BadRequest(msg string) *APIError { return New(http.StatusBadRequest, msg) }
func Forbidden(msg string) *APIError  { return New(http.StatusForbidden, msg) }
func NotFound(msg string) *APIError   { return New(http.StatusNotFound, msg) }
func Conflict(msg string) *APIError   { return New(http.StatusConflict, msg) }
func ConflictCode(msg, code string) *APIError {
	return NewCode(http.StatusConflict, msg, code)
}
func Unprocessable(msg string) *APIError { return New(http.StatusUnprocessableEntity, msg) }
func PayloadTooLarge(msg string) *APIError {
	return New(http.StatusRequestEntityTooLarge, msg)
}
func PreconditionFailed(msg string) *APIError { return New(http.StatusPreconditionFailed, msg) }

func ResyncRequired() *APIError {
	return NewCode(http.StatusBadRequest, "Delta cursor is invalid and the complete data should be resynced", CodeResyncRequired)
}

func IsAPIError(err error) bool {
	var e *APIError
	return errors.As(err, &e)
}

func HTTPCode(err error) int {
	var e *APIError
	if errors.As(err, &e) {
		return e.HTTPCode
	}
	return 0
}

func Message(err error) string {
	var e *APIError
	if errors.As(err, &e) {
		return e.Message
	}
	return ""
}

func ToPlain(err error) map[string]any {
	var e *APIError
	if errors.As(err, &e) {
		out := map[string]any{"error": e.Message}
		if e.Code != "" {
			out["code"] = e.Code
		}
		return out
	}
	return map[string]any{"error": UnexpectedMessage(fmt.Sprintf("%p", err))}
}

func ToAPIOutput(err error) map[string]any {
	var e *APIError
	if errors.As(err, &e) {
		out := map[string]any{"message": e.Message, "httpCode": e.HTTPCode}
		if e.Code != "" {
			out["code"] = e.Code
		}
		return out
	}
	return map[string]any{"message": UnexpectedMessage(fmt.Sprintf("%p", err))}
}

func UnexpectedMessage(errorID string) string {
	return fmt.Sprintf("Internal server error (error ID: %s)", errorID)
}
