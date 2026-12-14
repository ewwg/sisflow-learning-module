package httpapi

import "testing"

func TestInspectTelemetryIndexes(t *testing.T) {
	tests := []struct {
		name          string
		defs          []string
		wantEventID   bool
		wantRuntimeID bool
	}{
		{name: "both unique indexes", defs: []string{
			"CREATE UNIQUE INDEX telemetry_event_id_uidx ON public.telemetry_events USING btree (session_id, ((payload ->> 'event_id'::text))) WHERE (payload ? 'event_id'::text)",
			"CREATE UNIQUE INDEX telemetry_runtime_event_id_uidx ON public.telemetry_events USING btree (session_id, ((payload ->> 'runtime_event_id'::text))) WHERE (payload ? 'runtime_event_id'::text)",
		}, wantEventID: true, wantRuntimeID: true},
		{name: "ordinary indexes are not enough", defs: []string{
			"CREATE INDEX telemetry_event_id_idx ON public.telemetry_events USING btree (session_id, ((payload ->> 'event_id'::text)))",
			"CREATE UNIQUE INDEX telemetry_runtime_event_id_uidx ON public.telemetry_events USING btree (session_id, ((payload ->> 'runtime_event_id'::text)))",
		}, wantRuntimeID: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := inspectTelemetryIndexes(tt.defs)
			if got.EventIDUnique != tt.wantEventID || got.RuntimeEventIDUnique != tt.wantRuntimeID {
				t.Fatalf("inspectTelemetryIndexes() = %+v, want event_id=%v runtime_event_id=%v", got, tt.wantEventID, tt.wantRuntimeID)
			}
		})
	}
}
