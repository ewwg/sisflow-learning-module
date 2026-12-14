package ai

import (
	"net/http"
	"strings"
	"testing"
)

func TestAIHTTPDiagnosticsEnabled(t *testing.T) {
	for _, tc := range []struct {
		value string
		want  bool
	}{
		{"1", true}, {"true", true}, {"YES", true}, {"on", true},
		{"0", false}, {"false", false}, {"", false},
	} {
		t.Run(tc.value, func(t *testing.T) {
			t.Setenv("SISFLOW_AI_HTTP_DIAGNOSTICS", tc.value)
			if got := aiHTTPDiagnosticsEnabled(); got != tc.want {
				t.Fatalf("enabled=%t, want %t", got, tc.want)
			}
		})
	}
}

func TestAIHTTPResponseRequestID(t *testing.T) {
	headers := make(http.Header)
	headers.Set("X-Request-Id", "request-123")
	if got := aiHTTPResponseRequestID(headers); got != "request-123" {
		t.Fatalf("request id=%q", got)
	}
}

func TestAIHTTPResponseExcerptIsBounded(t *testing.T) {
	body := strings.Repeat("x", maxAIHTTPDiagnosticBodyBytes+100)
	got := aiHTTPResponseExcerpt([]byte(body))
	if len(got) > maxAIHTTPDiagnosticBodyBytes+len("...[truncated]") {
		t.Fatalf("excerpt is too long: %d bytes", len(got))
	}
	if !strings.HasSuffix(got, "...[truncated]") {
		t.Fatal("excerpt must report truncation")
	}
}
