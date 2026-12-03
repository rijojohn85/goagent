package claude

import (
	"net/http"
	"testing"
	"time"
)

func createAPIError(shouldRetry string, status int) APIError {
	return APIError{shouldRetry: shouldRetry, StatusCode: status}
}

func TestAPIError_Retryable(t *testing.T) {
	tests := []struct {
		name string // description of this test case
		e    APIError
		want bool
	}{
		// TODO: Add test cases.
		{
			name: "should retry when x-should-retry is true",
			e:    createAPIError("true", 500),
			want: true,
		},
		{
			name: "should retry when status code is 500",
			e:    createAPIError("", 500),
			want: true,
		},
		{
			name: "should not retry when status code is 400",
			e:    createAPIError("", 400),
			want: false,
		},
		{
			name: "should not retry when x-should-retry is false",
			e:    createAPIError("false", 500), // 500 alone would be retried: the hint must win
			want: false,
		},
		{
			name: "should retry when status code is 503",
			e:    createAPIError("", 503),
			want: true,
		},
		{
			name: "should not retry when status code is 404",
			e:    createAPIError("", 404),
			want: false,
		},
		{
			name: "should retry when status code is 429",
			e:    createAPIError("", 429),
			want: true,
		},
		{
			name: "should retry when status code is 408",
			e:    createAPIError("", 408),
			want: true,
		},
		{
			name: "should retry when status code is 409",
			e:    createAPIError("", 409),
			want: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// TODO: construct the receiver type.
			got := tt.e.Retryable()
			// TODO: update the condition below to compare got with tt.want.
			if got != tt.want {
				t.Errorf("Test: %s: Retryable() = %v, want %v", tt.name, got, tt.want)
			}
		})
	}
}

func TestNewAPIErrorKeepsHeadersWhenBodyIsNotJSON(t *testing.T) {
	header := http.Header{}
	header.Set("retry-after", "7")
	header.Set("x-should-retry", "false")

	got := newAPIError(503, header, []byte("<html>busy</html>"))

	if got.Message != "<html>busy</html>" {
		t.Errorf("Message = %q, want the raw body", got.Message)
	}
	if got.RetryAfter != 7*time.Second {
		t.Errorf("RetryAfter = %v, want 7s", got.RetryAfter)
	}
	if got.Retryable() {
		t.Errorf("Retryable() = true, want false: x-should-retry said false")
	}
}
