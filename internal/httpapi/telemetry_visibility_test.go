package httpapi

import (
	"testing"
	"time"
)

func TestTelemetryVisibilityState(t *testing.T) {
	tests := []struct {
		name    string
		payload map[string]any
		want    string
		ok      bool
	}{
		{name: "visible", payload: map[string]any{"tab_visible": true, "document_visibility": "visible"}, want: "visible", ok: true},
		{name: "hidden", payload: map[string]any{"tab_visible": false, "document_visibility": "hidden"}, want: "hidden", ok: true},
		{name: "mismatch", payload: map[string]any{"tab_visible": true, "document_visibility": "hidden"}},
		{name: "missing", payload: map[string]any{"tab_visible": true}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := telemetryVisibilityState(tt.payload)
			if got != tt.want || ok != tt.ok {
				t.Fatalf("got (%q, %v), want (%q, %v)", got, ok, tt.want, tt.ok)
			}
		})
	}
}

func TestSummarizeTelemetryVisibilityActiveTime(t *testing.T) {
	base := time.Date(2026, 11, 29, 10, 0, 0, 0, time.UTC)
	got := summarizeTelemetryVisibility([]telemetryVisibilityEvent{
		{TaskInstanceID: "task-1", State: "hidden", At: base.Add(30 * time.Second)},
		{TaskInstanceID: "task-1", State: "visible", At: base},
		{TaskInstanceID: "task-1", State: "visible", At: base.Add(5 * time.Second)},
		{TaskInstanceID: "task-1", State: "hidden", At: base.Add(45 * time.Second)},
		{TaskInstanceID: "task-2", State: "visible", At: base},
	})
	if got["completed_active_time_ms"] != int64(30000) {
		t.Fatalf("active time = %v, want 30000", got["completed_active_time_ms"])
	}
	if got["completed_visible_intervals"] != 1 {
		t.Fatalf("completed intervals = %v, want 1", got["completed_visible_intervals"])
	}
	if got["transitions"] != 1 {
		t.Fatalf("transitions = %v, want 1", got["transitions"])
	}
}
