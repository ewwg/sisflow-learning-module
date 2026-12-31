package metrics

import (
	"time"

	"github.com/sisflow/learning-module/internal/domain"
	"github.com/sisflow/learning-module/internal/store"
	//"github.com/sisflow/learning-module/internal/store"
)

type Engine struct{ repo store.Repository }

func New(repo store.Repository) *Engine { return &Engine{repo: repo} }

func (e *Engine) RecordResponse(sessionID string, stage domain.Stage, task domain.Task, r domain.Response, ev domain.Evaluation) {
	now := time.Now().UTC()
	// Raw, portable metrics. They describe observed learning behavior; they do not
	// claim to measure a person's identity or personality.
	e.add(sessionID, "task_correctness", boolFloat(ev.Correct), "ratio", stage.ID, task.ID, now)
	if r.HintsUsed > 0 {
		e.add(sessionID, "hints_used", float64(r.HintsUsed), "count", stage.ID, task.ID, now)
	}
	if r.LatencyMS > 0 {
		e.add(sessionID, "response_latency_ms", float64(r.LatencyMS), "ms", stage.ID, task.ID, now)
	}
	if ev.NextAction == "remediate" {
		e.add(sessionID, "remediation_triggered", 1, "count", stage.ID, task.ID, now)
	}
	if ev.Correct && r.HintsUsed == 0 {
		e.add(sessionID, "independent_success", 1, "count", stage.ID, task.ID, now)
	}
	if ev.Correct && r.HintsUsed > 0 {
		e.add(sessionID, "hinted_success", 1, "count", stage.ID, task.ID, now)
	}
}
func (e *Engine) add(s, k string, v float64, u, st, ta string, t time.Time) {
	_ = e.repo.AddMetric(domain.Metric{SessionID: s, Key: k, Value: v, Unit: u, Scope: "task", StageID: st, TaskID: ta, ComputedAt: t})
}
func boolFloat(v bool) float64 {
	if v {
		return 1
	}
	return 0
}
