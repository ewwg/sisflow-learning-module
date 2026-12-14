package ai

import (
	"net/http"
	"os"
	"strings"
)

const maxAIHTTPDiagnosticBodyBytes = 8 * 1024

// aiHTTPDiagnosticsEnabled enables bounded provider error-body logging.
// Prompt and request payload contents are never logged by this switch.
func aiHTTPDiagnosticsEnabled() bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv("SISFLOW_AI_HTTP_DIAGNOSTICS"))) {
	case "1", "true", "yes", "on":
		return true
	default:
		return false
	}
}

func aiHTTPResponseRequestID(headers http.Header) string {
	for _, name := range []string{
		"X-Request-Id", "Request-Id", "X-OpenRouter-Id",
		"X-Goog-Request-Id", "X-Google-Request-Id", "CF-Ray",
	} {
		if value := strings.TrimSpace(headers.Get(name)); value != "" {
			return value
		}
	}
	return ""
}

func aiHTTPResponseExcerpt(body []byte) string {
	value := strings.TrimSpace(string(body))
	if len(value) <= maxAIHTTPDiagnosticBodyBytes {
		return value
	}
	return value[:maxAIHTTPDiagnosticBodyBytes] + "...[truncated]"
}

func aiToolNames(tools []ToolDefinition) []string {
	names := make([]string, 0, len(tools))
	for _, tool := range tools {
		if name := strings.TrimSpace(tool.Function.Name); name != "" {
			names = append(names, name)
		}
	}
	return names
}
