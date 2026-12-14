package ai

import (
	"encoding/json"
	"testing"
)

func TestToolCallPreservesGeminiThoughtSignature(t *testing.T) {
	const signature = "gemini-thought-signature-test-value"
	input := []byte(`{"id":"call-1","type":"function","function":{"name":"search_user_context","arguments":"{}"},"extra_content":{"google":{"thought_signature":"` + signature + `"}}}`)

	var got ToolCall
	if err := json.Unmarshal(input, &got); err != nil {
		t.Fatalf("unmarshal provider tool call: %v", err)
	}
	if len(got.ExtraContent) == 0 {
		t.Fatal("provider-specific extra_content was discarded")
	}

	var metadata struct {
		Google struct {
			ThoughtSignature string `json:"thought_signature"`
		} `json:"google"`
	}
	if err := json.Unmarshal(got.ExtraContent, &metadata); err != nil {
		t.Fatalf("decode provider extra_content: %v", err)
	}
	if metadata.Google.ThoughtSignature != signature {
		t.Fatalf("thought_signature mismatch: got %q", metadata.Google.ThoughtSignature)
	}

	encoded, err := json.Marshal(got)
	if err != nil {
		t.Fatalf("marshal tool call for next request: %v", err)
	}
	var replayed ToolCall
	if err := json.Unmarshal(encoded, &replayed); err != nil {
		t.Fatalf("unmarshal replayed tool call: %v", err)
	}
	if string(replayed.ExtraContent) != string(got.ExtraContent) {
		t.Fatalf("extra_content changed during round trip: got %s, want %s", replayed.ExtraContent, got.ExtraContent)
	}
}
