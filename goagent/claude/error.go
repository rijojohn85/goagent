package claude

import (
	"encoding/json"
	"fmt"
	"net/http"
	"time"
)

type APIError struct {
	StatusCode  int
	Type        string
	Message     string
	RequestID   string
	RetryAfter  time.Duration
	shouldRetry string
}

func (e APIError) Error() string {
	return fmt.Sprintf("API error %d %s:%s RequestID: %s", e.StatusCode, e.Type, e.Message, e.RequestID)
}

func (e *APIError) Retryable() bool {
	switch {
	case e.shouldRetry == "true":
		return true
	case e.shouldRetry == "false": // the API's own answer wins over the status
		return false
	case e.StatusCode >= 500, e.StatusCode == 429, e.StatusCode == 408, e.StatusCode == 409:
		return true
	default:
		return false
	}
}

func retryAfterFromHeader(header http.Header) time.Duration {
	retryAfter := header.Get("Retry-After")
	if retryAfter == "" {
		return 0
	}
	d, err := time.ParseDuration(retryAfter + "s")
	if err != nil {
		return 0
	}
	return d
}

func newAPIError(status int, header http.Header, body []byte) *APIError {
	var wire struct {
		Error struct {
			Type    string `json:"type"`
			Message string `json:"message"`
		} `json:"error"`
		RequestID string `json:"request_id"`
	}

	// The headers count even when the body isn't JSON (a proxy's HTML page).
	apiErr := &APIError{
		StatusCode:  status,
		RetryAfter:  retryAfterFromHeader(header),
		shouldRetry: header.Get("x-should-retry"),
	}
	if err := json.Unmarshal(body, &wire); err != nil || wire.Error.Type == "" {
		apiErr.Message = string(body)
		return apiErr
	}
	apiErr.Type = wire.Error.Type
	apiErr.Message = wire.Error.Message
	apiErr.RequestID = wire.RequestID
	return apiErr
}
