package runtime

import (
	"fmt"
	"strings"
)

// ConfiguredBehaviorPolicy is a deterministic, course-authored backend policy.
// It is intentionally narrow: it changes presentation only, never scoring,
// answer keys, routing, or authored hard limits. A Decision Engine can replace
// this policy through the same BehaviorPolicy interface.
type ConfiguredBehaviorPolicy struct {
	config BehaviorAdaptationConfig
}

func NewConfiguredBehaviorPolicy(config BehaviorAdaptationConfig) BehaviorPolicy {
	return &ConfiguredBehaviorPolicy{config: config}
}

func (p *ConfiguredBehaviorPolicy) DecideBehavior(ctx BehaviorContext) (*BehaviorUpdate, error) {
	if p == nil || !p.config.Enabled {
		return nil, nil
	}
	if !ctx.Correct {
		threshold := p.config.OnConsecutiveWrong
		if threshold < 1 {
			threshold = 1
		}
		if ctx.ConsecutiveWrong >= threshold && len(p.config.OnWrongPatch) > 0 {
			return &BehaviorUpdate{Patch: cloneBehaviorMap(p.config.OnWrongPatch), Source: "course_behavior_policy", Reason: fmt.Sprintf("consecutive_wrong_%d", ctx.ConsecutiveWrong)}, nil
		}
		return nil, nil
	}
	threshold := p.config.OnConsecutiveCorrect
	if threshold > 0 && ctx.ConsecutiveCorrect >= threshold && len(p.config.OnCorrectPatch) > 0 {
		return &BehaviorUpdate{Patch: cloneBehaviorMap(p.config.OnCorrectPatch), Source: "course_behavior_policy", Reason: fmt.Sprintf("consecutive_correct_%d", ctx.ConsecutiveCorrect)}, nil
	}
	return nil, nil
}

// BehaviorUpdate is an internal backend command. It is deliberately not
// accepted as a learner action by the HTTP learning endpoint.
type BehaviorUpdate struct {
	Patch           map[string]any `json:"patch"`
	Source          string         `json:"source"`
	Reason          string         `json:"reason"`
	ExpectedVersion string         `json:"expectedVersion,omitempty"`
}

// BehaviorContext is the evidence supplied to a backend policy after an
// answer has been evaluated.
type BehaviorContext struct {
	CourseID           string
	UnitID             string
	ExerciseID         string
	AttemptNumber      int
	Correct            bool
	ConsecutiveWrong   int
	ConsecutiveCorrect int
	Effective          map[string]any
	Evidence           MetricsSnapshot
}

// BehaviorPolicy is implemented by a backend decision component. It may
// return nil when no adaptation is required.
type BehaviorPolicy interface {
	DecideBehavior(BehaviorContext) (*BehaviorUpdate, error)
}

// ApplyBehaviorUpdate applies a backend-authored patch to the current exercise
// without remounting it. Course/unit configuration remains the baseline and
// hard limits cannot be widened by a dynamic patch.
func (r *LearningRuntime) ApplyBehaviorUpdate(update BehaviorUpdate) (map[string]any, error) {
	if r == nil {
		return nil, fmt.Errorf("learning runtime is nil")
	}
	if r.State != LearningStateActive {
		return nil, fmt.Errorf("cannot update behavior when runtime is not active")
	}
	unit, err := r.Course.CurrentUnit()
	if err != nil {
		return nil, err
	}
	if unit.Type != "exercise" || unit.Exercise == nil || strings.TrimSpace(*unit.Exercise) == "" {
		return nil, fmt.Errorf("behavior updates are only allowed for an active exercise")
	}
	if len(update.Patch) == 0 {
		return nil, fmt.Errorf("behavior update patch is empty")
	}
	if strings.TrimSpace(update.Source) == "" || strings.TrimSpace(update.Reason) == "" {
		return nil, fmt.Errorf("behavior update requires source and reason")
	}
	if len(update.Source) > 128 || len(update.Reason) > 512 {
		return nil, fmt.Errorf("behavior update source or reason is too long")
	}
	current := r.Behavior()
	if update.ExpectedVersion != "" && update.ExpectedVersion != current["behaviorVersion"] {
		return nil, fmt.Errorf("behavior version conflict: expected %q, current %q", update.ExpectedVersion, current["behaviorVersion"])
	}
	base := r.baseBehavior()
	if err := validateBehaviorPatch(update.Patch, base); err != nil {
		return nil, err
	}
	if r.behaviorOverlay == nil {
		r.behaviorOverlay = make(map[string]any)
	}
	for key, value := range update.Patch {
		r.behaviorOverlay[key] = value
	}
	effective := r.Behavior()
	if effective["behaviorVersion"] == current["behaviorVersion"] {
		return effective, nil // no effective change; avoid noisy duplicate events
	}
	if r.Metrics != nil {
		r.Metrics.LogEvent("behavior_updated", unit.ID, map[string]any{
			"source":            update.Source,
			"reason":            update.Reason,
			"previousVersion":   current["behaviorVersion"],
			"behaviorVersion":   effective["behaviorVersion"],
			"patch":             cloneBehaviorMap(update.Patch),
			"effectiveBehavior": cloneBehaviorMap(effective),
		})
	}
	return effective, nil
}

func (r *LearningRuntime) evaluateBehaviorPolicy() error {
	if r == nil || r.BehaviorPolicy == nil || r.LastEvaluation == nil {
		return nil
	}
	unit, err := r.Course.CurrentUnit()
	if err != nil {
		return err
	}
	if unit.Type != "exercise" || unit.Exercise == nil {
		return nil
	}
	attempts := r.Attempts()
	ctx := BehaviorContext{
		CourseID: r.Course.Course.ID, UnitID: unit.ID, ExerciseID: *unit.Exercise,
		AttemptNumber: attempts, Correct: r.LastEvaluation.Correct,
		Effective: cloneBehaviorMap(r.Behavior()),
	}
	if r.Metrics != nil {
		ctx.Evidence = r.Metrics.Snapshot()
	}
	if r.Metrics != nil {
		ctx.ConsecutiveWrong = r.Metrics.ConsecutiveWrong()
		ctx.ConsecutiveCorrect = r.Metrics.ConsecutiveCorrect()
	}
	update, err := r.BehaviorPolicy.DecideBehavior(ctx)
	if err != nil || update == nil {
		return err
	}
	if update.Source == "" {
		update.Source = "backend_policy"
	}
	if update.Reason == "" {
		update.Reason = "post_answer_adaptation"
	}
	if update.ExpectedVersion == "" {
		update.ExpectedVersion, _ = ctx.Effective["behaviorVersion"].(string)
	}
	_, err = r.ApplyBehaviorUpdate(*update)
	return err
}

func validateBehaviorPatch(patch, base map[string]any) error {
	boolFields := map[string]bool{
		"allowRetry": true, "allowHint": true, "allowSkip": true,
		"selectionEnabled": true, "allowAnswerChange": true,
		"showFeedback": true, "showExplanation": true, "showWrongExplanation": true, "showBasis": true, "showWhyWrong": true,
		"showPhoto": true, "showPrompt": true, "showOptionLabels": true,
		"showOptionImages": true, "showZoom": true, "autoSubmit": true,
		"confirmationRequired": true, "shuffleOptions": true,
		"trackMetrics": true, "trackFirstResponse": true, "trackAttemptTime": true,
		"trackAnswerChanges": true, "trackSelectionSequence": true, "trackFocusChanges": true,
		"showRetry": true, "showHint": true,
	}
	stringFields := map[string]bool{
		"layout": true, "prompt": true, "submitLabel": true, "confirmLabel": true,
		"retryLabel": true, "hintLabel": true, "attemptLimitLabel": true,
		"successMessage": true, "failureMessage": true,
	}
	for key, value := range patch {
		switch {
		case boolFields[key]:
			v, ok := value.(bool)
			if !ok {
				return fmt.Errorf("behavior field %q must be boolean", key)
			}
			if v == true && isBehaviorGate(key) {
				if baseValue, exists := base[key]; exists {
					if allowed, ok := baseValue.(bool); ok && !allowed {
						return fmt.Errorf("behavior update cannot enable %q forbidden by course/unit configuration", key)
					}
				}
			}
		case key == "layout":
			layout, _ := value.(string)
			if layout != "grid" && layout != "list" {
				return fmt.Errorf("behavior layout must be grid or list")
			}
		case stringFields[key]:
			if _, ok := value.(string); !ok {
				return fmt.Errorf("behavior field %q must be string", key)
			}
		case key == "columns":
			n, ok := numericInt(value)
			if !ok || n < 1 || n > 6 {
				return fmt.Errorf("behavior field columns must be an integer from 1 to 6")
			}
		case key == "maxAttempts" || key == "maxHints":
			n, ok := numericInt(value)
			if !ok || n < 0 {
				return fmt.Errorf("behavior field %q must be a non-negative integer", key)
			}
			if baseValue, exists := base[key]; exists {
				limit, ok := numericInt(baseValue)
				if ok && limit > 0 && (n == 0 || n > limit) {
					return fmt.Errorf("behavior update cannot widen %q beyond configured limit %d", key, limit)
				}
			}
		case key == "photoHeight":
			switch v := value.(type) {
			case nil, string, float64, int, int64:
				if v == nil {
					break
				}
			default:
				return fmt.Errorf("behavior field photoHeight must be a string or number")
			}
		default:
			return fmt.Errorf("behavior field %q is not dynamically mutable", key)
		}
	}
	return nil
}

func isBehaviorGate(key string) bool {
	switch key {
	case "allowRetry", "allowHint", "allowSkip", "selectionEnabled", "allowAnswerChange",
		"trackMetrics", "trackFirstResponse", "trackAttemptTime", "trackAnswerChanges", "trackSelectionSequence", "trackFocusChanges":
		return true
	default:
		return false
	}
}

func numericInt(value any) (int, bool) {
	switch n := value.(type) {
	case int:
		return n, true
	case int64:
		return int(n), true
	case float64:
		if n == float64(int(n)) {
			return int(n), true
		}
	}
	return 0, false
}

func cloneBehaviorMap(in map[string]any) map[string]any {
	out := make(map[string]any, len(in))
	for key, value := range in {
		out[key] = value
	}
	return out
}
