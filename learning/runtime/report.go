package runtime

import (
	"time"
)

// LearningReport is a complete, replayable account of one learner's course run.
// It deliberately separates recorded facts (timeline) from derived judgments
// (assessment, progress and development).
type LearningReport struct {
	SchemaVersion               string                `json:"schemaVersion"`
	GeneratedAt                 time.Time             `json:"generatedAt"`
	Course                      LearningReportCourse  `json:"course"`
	Session                     LearningReportSession `json:"session"`
	Passed                      bool                  `json:"passed"`
	PassReason                  string                `json:"passReason,omitempty"`
	Summary                     LearningReportSummary `json:"summary"`
	Timeline                    []LearningReportEvent `json:"timeline"`
	Assessment                  AssessmentSnapshot    `json:"assessment"`
	Progress                    ProgressSnapshot      `json:"progress"`
	Development                 DevelopmentSnapshot   `json:"development"`
	Mentoring                   []LearningReportEvent `json:"mentoring"`
	ComponentTelemetry          []LearningReportEvent `json:"componentTelemetry"`
	ExerciseAttemptCorrelations []map[string]any      `json:"exerciseAttemptCorrelations"`
	TaskLifecycle               []map[string]any      `json:"taskLifecycle"`
	TelemetryIntegrity          map[string]any        `json:"telemetryIntegrity,omitempty"`
	PhotoChoiceAttempts         []map[string]any      `json:"photoChoiceAttempts"`
	ExerciseMetrics             map[string]any        `json:"exerciseMetrics"`
	BehaviorAdaptations         []map[string]any      `json:"behaviorAdaptations"`
	Diagnostics                 []ReportDiagnostic    `json:"diagnostics"`
}

type LearningReportCourse struct {
	ID      string `json:"id"`
	Version string `json:"version"`
	Title   string `json:"title"`
	Entry   string `json:"entry"`
	Units   int    `json:"units"`
}

type LearningReportSession struct {
	Status      string     `json:"status"`
	StartedAt   *time.Time `json:"startedAt,omitempty"`
	LastEventAt *time.Time `json:"lastEventAt,omitempty"`
	DurationSec float64    `json:"durationSec"`
}

type LearningReportSummary struct {
	Events                        int `json:"events"`
	UnitsVisited                  int `json:"unitsVisited"`
	UnitsCompleted                int `json:"unitsCompleted"`
	UnitsSkipped                  int `json:"unitsSkipped"`
	ExercisesCompleted            int `json:"exercisesCompleted"`
	ExercisesIncomplete           int `json:"exercisesIncomplete"`
	ExercisesIncorrect            int `json:"exercisesIncorrect"`
	ExercisesSkipped              int `json:"exercisesSkipped"`
	Answers                       int `json:"answers"`
	CorrectAnswers                int `json:"correctAnswers"`
	IncorrectAnswers              int `json:"incorrectAnswers"`
	Hints                         int `json:"hints"`
	Skips                         int `json:"skips"`
	Retries                       int `json:"retries"`
	RouteDecisions                int `json:"routeDecisions"`
	ComponentEvents               int `json:"componentEvents"`
	ExerciseAttemptCorrelations   int `json:"exerciseAttemptCorrelations"`
	TaskLifecycle                 int `json:"taskLifecycle"`
	PhotoChoiceAttempts           int `json:"photoChoiceAttempts"`
	BehaviorUpdates               int `json:"behaviorUpdates"`
	BehaviorApplicationsConfirmed int `json:"behaviorApplicationsConfirmed"`
	BehaviorUpdateRejected        int `json:"behaviorUpdateRejected"`
	RejectedAttempts              int `json:"rejectedAttempts"`
}

type LearningReportEvent struct {
	Index     int            `json:"index"`
	At        time.Time      `json:"at"`
	Type      string         `json:"type"`
	UnitID    string         `json:"unitId,omitempty"`
	UnitTitle string         `json:"unitTitle,omitempty"`
	Payload   map[string]any `json:"payload,omitempty"`
}

type ReportDiagnostic struct {
	Code     string `json:"code"`
	Severity string `json:"severity"`
	Message  string `json:"message"`
}

// LearningReport builds the report from the runtime's event history and the
// current derived state. It does not fabricate an initial diagnostic: if the
// course has no such event, the report explicitly says so.
func (r *LearningRuntime) LearningReport() LearningReport {
	report := LearningReport{
		SchemaVersion:               "1.0",
		GeneratedAt:                 time.Now().UTC(),
		Timeline:                    []LearningReportEvent{},
		Mentoring:                   []LearningReportEvent{},
		ComponentTelemetry:          []LearningReportEvent{},
		ExerciseAttemptCorrelations: []map[string]any{},
		TaskLifecycle:               []map[string]any{},
		PhotoChoiceAttempts:         []map[string]any{},
		ExerciseMetrics:             map[string]any{},
		BehaviorAdaptations:         []map[string]any{},
		Diagnostics:                 []ReportDiagnostic{},
	}
	if r == nil {
		return report
	}
	course := r.Course.Course
	report.Course = LearningReportCourse{ID: course.ID, Version: course.Version, Title: course.Title, Entry: course.Entry, Units: len(course.Units)}
	status := string(r.State)
	report.Session.Status = status
	unitTitles := make(map[string]string, len(course.Units))
	for _, unit := range course.Units {
		unitTitles[unit.ID] = unit.Title
	}

	var events []Event
	if r.Metrics != nil {
		events = r.Metrics.Events()
	}
	report.Summary.Events = len(events)
	visited := map[string]bool{}
	for i, event := range events {
		item := LearningReportEvent{Index: i + 1, At: event.TS, Type: event.Type, UnitID: event.UnitID, UnitTitle: unitTitles[event.UnitID], Payload: event.Payload}
		report.Timeline = append(report.Timeline, item)
		if event.Type == "behavior_updated" {
			report.Summary.BehaviorUpdates++
		}
		if event.Type == "behavior_update_rejected" {
			report.Summary.BehaviorUpdateRejected++
		}
		if event.Type == "attempt_rejected" {
			report.Summary.RejectedAttempts++
		}
		if event.Type == "mentoring_generated" {
			report.Mentoring = append(report.Mentoring, item)
		}
		if event.UnitID != "" && (event.Type == "screen_opened" || event.Type == "answer_submitted") {
			visited[event.UnitID] = true
		}
		if event.Type == "answer_submitted" {
			report.Summary.Answers++
			if correct, ok := event.Payload["correct"].(bool); ok {
				if correct {
					report.Summary.CorrectAnswers++
				} else {
					report.Summary.IncorrectAnswers++
				}
			}
		}
		if event.Type == "hint_used" {
			report.Summary.Hints++
		}
		if event.Type == "skip_used" {
			report.Summary.Skips++
		}
		if event.Type == "retry_used" {
			report.Summary.Retries++
		}
		if event.Type == "route_decided" {
			report.Summary.RouteDecisions++
		}
		if report.Session.StartedAt == nil {
			ts := event.TS
			report.Session.StartedAt = &ts
		}
		last := event.TS
		report.Session.LastEventAt = &last
	}
	report.Summary.UnitsVisited = len(visited)
	report.Assessment = r.Assessment()
	report.Progress = r.ProgressSnapshot()
	report.Summary.UnitsCompleted = report.Progress.Completed
	report.Summary.UnitsSkipped = report.Progress.Skipped
	for _, unit := range course.Units {
		if unit.Type != "exercise" {
			continue
		}
		for _, state := range report.Progress.Units {
			if state.UnitID != unit.ID {
				continue
			}
			switch state.Status {
			case UnitCompleted:
				report.Summary.ExercisesCompleted++
			case UnitIncomplete:
				report.Summary.ExercisesIncomplete++
			case UnitIncorrect:
				report.Summary.ExercisesIncorrect++
			case UnitSkipped:
				report.Summary.ExercisesSkipped++
			}
			break
		}
	}
	report.Development = r.Development()
	// Finished means the learner reached the end of the route; passed is a
	// separate outcome and requires no incorrect, incomplete or skipped work.
	if status == string(LearningStateFinished) {
		if report.Progress.Incorrect == 0 && report.Progress.Incomplete == 0 && report.Progress.Skipped == 0 {
			report.Passed = true
			report.PassReason = "all_visited_units_completed_without_errors"
		} else {
			report.Passed = false
			report.PassReason = "course_finished_but_success_criteria_not_met"
		}
	} else {
		report.Passed = false
		report.PassReason = "course_not_finished"
	}
	if report.Session.StartedAt != nil && report.Session.LastEventAt != nil {
		report.Session.DurationSec = report.Session.LastEventAt.Sub(*report.Session.StartedAt).Seconds()
	}

	if len(events) == 0 {
		report.Diagnostics = append(report.Diagnostics, ReportDiagnostic{Code: "empty_timeline", Severity: "warning", Message: "В журнале нет событий учебного прохождения."})
	}
	if report.Summary.Answers == 0 {
		report.Diagnostics = append(report.Diagnostics, ReportDiagnostic{Code: "no_answer_evidence", Severity: "info", Message: "Ответы ещё не зафиксированы; оценить освоение операций пока нельзя."})
	}
	if report.Progress.CurrentUnitID == "" && status != string(LearningStateFinished) {
		report.Diagnostics = append(report.Diagnostics, ReportDiagnostic{Code: "missing_current_unit", Severity: "error", Message: "У активной сессии не определён текущий Unit."})
	}
	hasInitialDiagnostic := false
	diagnosticUnits := map[string]bool{}
	completedDiagnosticUnits := map[string]bool{}
	for _, event := range events {
		if event.Type == "initial_diagnostic_completed" || event.Type == "diagnostic_completed" {
			hasInitialDiagnostic = true
		}
		if event.Type == "unit_context" && event.Payload["unitType"] == "diagnostic" {
			diagnosticUnits[event.UnitID] = true
		}
		if event.Type == "screen_completed" && diagnosticUnits[event.UnitID] {
			completedDiagnosticUnits[event.UnitID] = true
		}
		if event.Type == "route_decided" {
			if target, _ := event.Payload["toUnitId"].(string); target == "" && status != string(LearningStateFinished) {
				report.Diagnostics = append(report.Diagnostics, ReportDiagnostic{Code: "route_without_target", Severity: "warning", Message: "Зафиксировано решение маршрута без целевого Unit."})
				break
			}
		}
	}
	if len(completedDiagnosticUnits) > 0 {
		hasInitialDiagnostic = true
	}
	if !hasInitialDiagnostic {
		report.Diagnostics = append(report.Diagnostics, ReportDiagnostic{Code: "initial_diagnostic_not_recorded", Severity: "info", Message: "В этой версии прохождения отдельное событие начальной диагностики не записано; оценка навыков строится по фактическим ответам."})
	}
	return report
}
