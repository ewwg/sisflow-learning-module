package httpapi

import "testing"

func TestSummarizeTelemetryLatency(t *testing.T) {
	got := summarizeTelemetryLatency([]float64{40, 10, 30, 20, 50})
	if got["sample_count"] != 5 {
		t.Fatalf("sample_count = %v", got["sample_count"])
	}
	if got["p50"] != float64(30) {
		t.Fatalf("p50 = %v", got["p50"])
	}
	if got["p95"] != float64(50) {
		t.Fatalf("p95 = %v", got["p95"])
	}
	if got["max"] != float64(50) {
		t.Fatalf("max = %v", got["max"])
	}
}

func TestSummarizeTelemetryLatencyEmpty(t *testing.T) {
	got := summarizeTelemetryLatency(nil)
	if got["sample_count"] != 0 || got["p50"] != nil || got["p95"] != nil {
		t.Fatalf("unexpected empty summary: %#v", got)
	}
}
