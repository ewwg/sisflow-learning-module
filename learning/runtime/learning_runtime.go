package runtime

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"time"
)

type LearningRuntimeState string

const (
	LearningStateActive   LearningRuntimeState = "active"
	LearningStateFinished LearningRuntimeState = "finished"
)

type LearningRuntime struct {
	Resources       ResourceStore
	Registry        Registry
	Materials       MaterialRepository
	PhotoSlots      map[string]PhotoQuery
	Photos          *PhotoState
	Course          CourseRuntime
	Screen          *ScreenRuntime
	State           LearningRuntimeState
	CurrentScreen   ResolvedScreen
	LastActionInput ActionInput
	LastEvaluation  *Evaluation
	AttemptHistory  []AttemptRecord
	Metrics         *Metrics
	Progress        *ProgressEngine
	BehaviorPolicy  BehaviorPolicy
	behaviorOverlay map[string]any
}

func NewLearningRuntime(
	resources ResourceStore,
	registry Registry,
	materials MaterialRepository,
	photos *PhotoState,
	courseID string,
) (*LearningRuntime, error) {
	if resources == nil {
		return nil, fmt.Errorf("resource store is nil")
	}
	if materials == nil {
		return nil, fmt.Errorf("material repository is nil")
	}

	course, err := resources.LoadCourse(courseID)
	if err != nil {
		return nil, fmt.Errorf(
			"load course %q: %w",
			courseID,
			err,
		)
	}

	photoSlots, err := resources.LoadPhotoSlots(courseID)
	if err != nil {
		return nil, fmt.Errorf(
			"load photo slots: %w",
			err,
		)
	}

	courseRuntime, err := NewCourseRuntime(course)
	if err != nil {
		return nil, fmt.Errorf(
			"create course runtime: %w",
			err,
		)
	}

	runtime := &LearningRuntime{
		Resources:  resources,
		Registry:   registry,
		Materials:  materials,
		PhotoSlots: photoSlots,
		Photos:     photos,
		Course:     *courseRuntime,
		State:      LearningStateActive,
		Metrics:    NewMetrics(),
		Progress:   NewProgressEngine(),
	}

	if err := runtime.loadCurrentUnit(); err != nil {
		return nil, err
	}
	if course.BehaviorAdaptation.Enabled {
		runtime.BehaviorPolicy = NewConfiguredBehaviorPolicy(course.BehaviorAdaptation)
	}

	return runtime, nil
}

func (r *LearningRuntime) CurrentUnit() (CourseUnit, error) {
	if r == nil {
		return CourseUnit{}, fmt.Errorf(
			"learning runtime is nil",
		)
	}
	return r.Course.CurrentUnit()
}

func (r *LearningRuntime) Current() (ResolvedScreen, error) {
	if r == nil {
		return ResolvedScreen{}, fmt.Errorf(
			"learning runtime is nil",
		)
	}
	return r.CurrentScreen, nil
}

func (r *LearningRuntime) CurrentUnitInfo() (CourseUnit, error) {
	if r == nil {
		return CourseUnit{}, fmt.Errorf(
			"learning runtime is nil",
		)
	}
	return r.Course.CurrentUnit()
}

func (r *LearningRuntime) HandleAction(
	action ActionToken,
	input ActionInput,
) (ScreenRuntimeResult, error) {
	if r == nil {
		return ScreenRuntimeResult{}, fmt.Errorf(
			"learning runtime is nil",
		)
	}

	if !action.IsValid() {
		return ScreenRuntimeResult{}, fmt.Errorf(
			"unknown action token %q",
			action,
		)
	}

	if r.State == LearningStateFinished {
		return ScreenRuntimeResult{
			State:  ScreenStateFinished,
			Action: action,
		}, nil
	}

	switch action {
	case ActionSubmit:
		return r.handleSubmit(input)

	case ActionSkip:
		return r.handleSkip()

	case ActionRetry:
		return r.handleRetry()

	case ActionHint:
		return r.handleHint(input)

	case ActionFinishScreen:
		return r.handleFinishScreen()
	case ActionJump:
		return r.handleJump(input)
	default:
		return r.handleCourseAction(action)
	}
}
func (r *LearningRuntime) handleJump(input ActionInput) (ScreenRuntimeResult, error) {
	unitID, _ := input.Answer.(string)
	if unitID == "" {
		return ScreenRuntimeResult{}, fmt.Errorf("jump requires answer=unitID")
	}
	fromUnitID := ""
	if current, err := r.Course.CurrentUnit(); err == nil {
		fromUnitID = current.ID
	}
	if err := r.Course.JumpTo(unitID); err != nil {
		return ScreenRuntimeResult{}, err
	}
	// Leaving an exercise through the course tree is not an explicit skip.
	// Finalize its evidence-derived status; units never opened remain not_started.
	if r.Progress != nil && fromUnitID != unitID {
		for _, unit := range r.Course.Course.Units {
			if unit.ID == fromUnitID && unit.Type == "exercise" {
				r.Progress.CompleteExercise(unit.ID, false)
				break
			}
		}
	}
	if r.Metrics != nil {
		r.Metrics.LogEvent("learner_action", fromUnitID, map[string]any{"action": string(ActionJump), "fromUnitId": fromUnitID, "targetUnitId": unitID})
	}
	r.State = LearningStateActive
	r.LastActionInput = ActionInput{}
	r.LastEvaluation = nil
	if err := r.loadCurrentUnit(); err != nil {
		return ScreenRuntimeResult{}, err
	}
	return ScreenRuntimeResult{
		State:  r.Screen.State,
		Action: ActionJump,
	}, nil
}

func (r *LearningRuntime) behaviorBool(key string, defaultValue bool) bool {
	value, ok := r.Behavior()[key]
	if !ok {
		return defaultValue
	}
	result, ok := value.(bool)
	if !ok {
		return defaultValue
	}
	return result
}

func (r *LearningRuntime) behaviorInt(key string, defaultValue int) int {
	value, ok := r.Behavior()[key]
	if !ok {
		return defaultValue
	}
	switch n := value.(type) {
	case int:
		return n
	case int64:
		return int(n)
	case float64:
		return int(n)
	default:
		return defaultValue
	}
}

func (r *LearningRuntime) handleSubmit(
	input ActionInput,
) (ScreenRuntimeResult, error) {
	if input.ElementID == "" {
		return ScreenRuntimeResult{}, fmt.Errorf(
			"submit requires element id",
		)
	}

	answer := input.Answer
	if answer == nil && input.OptionID != "" {
		answer = input.OptionID
	}
	if answer == nil {
		return ScreenRuntimeResult{}, fmt.Errorf(
			"submit requires answer",
		)
	}

	unit, err := r.Course.CurrentUnit()
	if err != nil {
		return ScreenRuntimeResult{}, err
	}

	if unit.Exercise == nil || *unit.Exercise == "" {
		return ScreenRuntimeResult{}, fmt.Errorf(
			"unit %q has no exercise",
			unit.ID,
		)
	}

	exercise, err := r.Resources.LoadExercise(r.Course.Course.ID, *unit.Exercise)
	if err != nil {
		return ScreenRuntimeResult{}, fmt.Errorf(
			"load exercise %q: %w",
			*unit.Exercise,
			err,
		)
	}

	maxAttempts := r.behaviorInt("maxAttempts", 0)
	if maxAttempts > 0 && r.Attempts() >= maxAttempts {
		// Rejected submissions are evidence of enforcement, not learner attempts.
		// Keep them out of AttemptHistory and answer/progress metrics.
		if r.Metrics != nil {
			r.Metrics.LogEvent("attempt_rejected", unit.ID, map[string]any{
				"reason":           "max_attempts_reached",
				"maxAttempts":      maxAttempts,
				"acceptedAttempts": r.Attempts(),
				"attemptId":        input.AttemptID,
				"clientAttemptId":  input.ClientAttemptID,
			})
		}
		return ScreenRuntimeResult{}, fmt.Errorf("maximum attempts reached (%d)", maxAttempts)
	}

	evaluation, err := Evaluate(
		exercise,
		input.ElementID,
		answer,
	)
	if err != nil {
		return ScreenRuntimeResult{}, fmt.Errorf(
			"evaluate exercise %q: %w",
			exercise.ID,
			err,
		)
	}
	if input.AttemptID == "" {
		input.AttemptID = fmt.Sprintf("runtime-attempt-%d", time.Now().UnixNano())
	}
	submittedAt := input.SubmittedAt
	if submittedAt.IsZero() {
		submittedAt = time.Now().UTC()
	}
	evaluation.AttemptID = input.AttemptID
	evaluation.SubmittedAt = submittedAt
	r.AttemptHistory = append(r.AttemptHistory, AttemptRecord{
		ID: input.AttemptID, ClientAttemptID: input.ClientAttemptID, UnitID: unit.ID, ExerciseID: exercise.ID,
		ElementID: input.ElementID, Answer: answer, Correct: evaluation.Correct,
		Result: string(evaluation.Result), SubmittedAt: submittedAt,
	})

	r.LastActionInput = input
	r.LastEvaluation = &evaluation

	if r.Metrics != nil {
		r.Metrics.LogEvent("attempt_started", unit.ID, map[string]any{
			"attemptId":       input.AttemptID,
			"clientAttemptId": input.ClientAttemptID,
			"exerciseId":      exercise.ID,
			"elementId":       input.ElementID,
			"optionId":        input.OptionID,
			"answer":          answer,
		})
		r.Metrics.LogEvent("answer_received", unit.ID, map[string]any{
			"attemptId":       input.AttemptID,
			"clientAttemptId": input.ClientAttemptID,
			"exerciseId":      exercise.ID,
			"elementId":       input.ElementID,
			"optionId":        input.OptionID,
			"answer":          answer,
		})
	}

	if r.Progress != nil {
		r.Progress.OnAnswer(unit.ID, evaluation.Correct)
	}

	if r.Metrics != nil {
		r.Metrics.OnAttempt()
		r.Metrics.OnAnswer(evaluation.Correct)
		r.Metrics.LogEvent("answer_submitted", unit.ID, map[string]any{
			"correct":           evaluation.Correct,
			"attemptId":         evaluation.AttemptID,
			"clientAttemptId":   input.ClientAttemptID,
			"exerciseId":        evaluation.ExerciseID,
			"skill":             evaluation.Skill,
			"skill_code":        evaluation.SkillCode,
			"module_code":       evaluation.ModuleCode,
			"topic_code":        evaluation.TopicCode,
			"context_id":        evaluation.ContextID,
			"required_evidence": evaluation.RequiredEvidence,
			"topic_id":          evaluation.TopicID,
			"operation":         evaluation.Operation,
			"elementId":         input.ElementID,
			"answer":            input.Answer,
			"optionId":          input.OptionID,
			"result":            evaluation.Result,
			"partialCredit":     evaluation.PartialCredit,
			"whyWrong":          evaluation.WhyWrong,
			"basis":             evaluation.Basis,
			"successMessage":    evaluation.SuccessMessage,
		})
		// Evaluate returning nil error means the submission is valid. A wrong
		// answer is still a valid failed observation with observed_level = 0.
		if candidate := buildEvidenceObservationCandidate(evaluation, r.Metrics.Snapshot()); candidate != nil {
			r.Metrics.LogEvent("evidence_observation_candidate", unit.ID, candidate)
		}
		r.Metrics.LogEvent("attempt_completed", unit.ID, map[string]any{
			"attemptId":       evaluation.AttemptID,
			"clientAttemptId": input.ClientAttemptID,
			"exerciseId":      evaluation.ExerciseID,
			"correct":         evaluation.Correct,
			"result":          evaluation.Result,
			"partialCredit":   evaluation.PartialCredit,
		})
		assessment := BuildAssessment(r.Metrics.Events())
		if mentoring := BuildMentoring(&evaluation, r.Metrics, assessment); mentoring != nil {
			r.Metrics.LogEvent("mentoring_generated", unit.ID, map[string]any{
				"kind": mentoring.Kind, "focus": mentoring.Focus, "message": mentoring.Message,
				"masteryLevel": string(mentoring.MasteryLevel), "recommendation": mentoring.Recommendation,
			})
		}
	}

	// A backend policy may adapt the still-mounted exercise after evaluating
	// this answer. Its failures are diagnostic and must never invalidate an
	// already accepted learner response.
	if err := r.evaluateBehaviorPolicy(); err != nil && r.Metrics != nil {
		r.Metrics.LogEvent("behavior_update_rejected", unit.ID, map[string]any{
			"source": "backend_policy", "error": err.Error(),
		})
	}

	if r.Screen == nil {
		return ScreenRuntimeResult{}, fmt.Errorf(
			"current screen runtime is nil",
		)
	}

	return ScreenRuntimeResult{
		State:  r.Screen.State,
		Action: ActionSubmit,
		Submit: true,
	}, nil
}

// buildEvidenceObservationCandidate translates one evaluated attempt into the
// canonical binary EvidenceObservation plus its independent FSRS review grade.
// Partial credit remains a failed Evidence observation (level 0), while its
// review grade is Hard; it must not be silently promoted to mastery.
func buildEvidenceObservationCandidate(evaluation Evaluation, metrics MetricsSnapshot) map[string]any {
	binding := evaluation.Learning
	if binding == nil {
		return nil
	}
	observedLevel := 0
	if evaluation.Correct {
		observedLevel = binding.TargetLevel
	}
	return map[string]any{
		"valid":           true,
		"evaluation_mode": binding.EvaluationMode,
		"review_grade":    reviewGradeForEvaluation(evaluation),
		"performance":     metrics,
		"mechanic_id":     binding.MechanicID,
		"observation": map[string]any{
			"id":             "observation:" + evaluation.AttemptID,
			"concept_id":     binding.ConceptID,
			"evidence_id":    binding.EvidenceID,
			"variant_id":     binding.VariantID,
			"attempt_id":     evaluation.AttemptID,
			"target_level":   binding.TargetLevel,
			"observed_level": observedLevel,
			"success":        evaluation.Correct,
			"created_at":     evaluation.SubmittedAt.UTC().Format(time.RFC3339Nano),
		},
	}
}

// reviewGradeForEvaluation maps objective backend outcomes to the FSRS grade
// contract. Correct is Good, partial credit is Hard, and no credit is Again;
// Easy is deliberately reserved for an explicit learner confidence signal.
func reviewGradeForEvaluation(evaluation Evaluation) int {
	if evaluation.Correct {
		return 3
	}
	if evaluation.PartialCredit > 0 {
		return 2
	}
	return 1
}

func (r *LearningRuntime) handleSkip() (
	ScreenRuntimeResult,
	error,
) {
	if !r.behaviorBool("allowSkip", true) {
		return ScreenRuntimeResult{}, fmt.Errorf("skip is disabled for this unit")
	}
	if r.State == LearningStateFinished {
		return ScreenRuntimeResult{}, fmt.Errorf(
			"learning runtime is already finished",
		)
	}

	if r.Metrics != nil {
		r.Metrics.OnSkip()
		r.Metrics.LogEvent("learner_action", "", map[string]any{"action": string(ActionSkip)})
	}

	if _, err := r.Course.CurrentUnit(); err != nil {
		return ScreenRuntimeResult{}, err
	}
	ctx := CourseActionContext{Skipped: true}
	if r.Course.Course.TransitionGraph == nil {
		// Preserve legacy navigation for courses that have not migrated to CTG.
		ctx.ForceNext = true
	}
	if err := r.moveNextWithContext(ctx); err != nil {
		return ScreenRuntimeResult{}, err
	}

	r.LastActionInput = ActionInput{}
	r.LastEvaluation = nil

	state := ScreenStateActive
	if r.State == LearningStateFinished {
		state = ScreenStateFinished
	} else if r.Screen != nil {
		state = r.Screen.State
	}
	return ScreenRuntimeResult{
		State:  state,
		Action: ActionSkip,
	}, nil
}

func (r *LearningRuntime) handleHint(input ActionInput) (ScreenRuntimeResult, error) {
	if !r.behaviorBool("allowHint", true) {
		return ScreenRuntimeResult{}, fmt.Errorf("hints are disabled for this unit")
	}
	if r.Screen == nil {
		return ScreenRuntimeResult{}, fmt.Errorf("current screen runtime is nil")
	}
	unit, err := r.Course.CurrentUnit()
	if err != nil {
		return ScreenRuntimeResult{}, fmt.Errorf("resolve current unit for hint: %w", err)
	}
	maxHints := r.behaviorInt("maxHints", 0)
	if maxHints > 0 && r.Metrics != nil {
		used := 0
		for _, event := range r.Metrics.Events() {
			if event.Type == "hint_used" && event.UnitID == unit.ID {
				used++
			}
		}
		if used >= maxHints {
			return ScreenRuntimeResult{}, fmt.Errorf("maximum hints reached (%d)", maxHints)
		}
	}
	if r.Metrics != nil {
		payload := map[string]any{}
		if input.ElementID != "" {
			payload["elementId"] = input.ElementID
		}
		if input.ClientAttemptID != "" {
			payload["clientAttemptId"] = input.ClientAttemptID
		}
		if level, ok := input.Answer.(float64); ok {
			payload["hintLevel"] = level
		} else if input.Answer != nil {
			payload["hintLevel"] = input.Answer
		}
		r.Metrics.OnHint(unit.ID, payload)
	}
	return ScreenRuntimeResult{State: r.Screen.State, Action: ActionHint}, nil
}

func (r *LearningRuntime) handleRetry() (
	ScreenRuntimeResult,
	error,
) {
	if r.Screen == nil {
		return ScreenRuntimeResult{}, fmt.Errorf(
			"current screen runtime is nil",
		)
	}
	if !r.behaviorBool("allowRetry", true) {
		return ScreenRuntimeResult{}, fmt.Errorf("retry is disabled for this unit")
	}
	if r.LastEvaluation == nil {
		return ScreenRuntimeResult{}, fmt.Errorf(
			"nothing to retry",
		)
	}
	if r.LastEvaluation.Correct {
		return ScreenRuntimeResult{}, fmt.Errorf("cannot retry a correct answer")
	}

	unitID := ""
	if unit, err := r.Course.CurrentUnit(); err == nil {
		unitID = unit.ID
	} else {
		return ScreenRuntimeResult{}, fmt.Errorf("resolve current unit for retry: %w", err)
	}
	exerciseID := r.LastEvaluation.ExerciseID

	// Retry clears the displayed evaluation, but does not create a new answer
	// attempt. The next ActionSubmit is counted as the next attempt.
	r.LastEvaluation = nil
	r.LastActionInput = ActionInput{}

	if r.Metrics != nil {
		r.Metrics.LogEvent("retry_used", unitID, map[string]any{
			"exerciseId": exerciseID,
		})
		r.Metrics.LogEvent("learner_action", unitID, map[string]any{"action": string(ActionRetry)})
	}

	return ScreenRuntimeResult{
		State:  r.Screen.State,
		Action: ActionRetry,
	}, nil
}

func (r *LearningRuntime) handleFinishScreen() (
	ScreenRuntimeResult,
	error,
) {
	if r.Screen == nil {
		return ScreenRuntimeResult{}, fmt.Errorf(
			"current screen runtime is nil",
		)
	}

	result, err := r.Screen.HandleAction(
		ActionFinishScreen,
	)
	if err != nil {
		return ScreenRuntimeResult{}, err
	}
	if r.Metrics != nil {
		unitID := ""
		if unit, err := r.Course.CurrentUnit(); err == nil {
			unitID = unit.ID
		}
		r.Metrics.LogEvent("learner_action", unitID, map[string]any{"action": string(ActionFinishScreen)})
	}

	if !result.FinishScreen {
		return result, nil
	}

	if err := r.moveNext(); err != nil {
		return ScreenRuntimeResult{}, err
	}

	r.LastActionInput = ActionInput{}
	r.LastEvaluation = nil

	return result, nil
}

func (r *LearningRuntime) handleCourseAction(
	action ActionToken,
) (ScreenRuntimeResult, error) {
	if action == ActionNext {
		unit, err := r.Course.CurrentUnit()
		if err != nil {
			return ScreenRuntimeResult{}, err
		}
		if unit.Type == "exercise" && r.LastEvaluation == nil {
			return ScreenRuntimeResult{}, fmt.Errorf("cannot continue from exercise %q before submitting an answer; use skip to skip it", unit.ID)
		}
	}

	if r.Screen == nil {
		return ScreenRuntimeResult{}, fmt.Errorf(
			"current screen runtime is nil",
		)
	}

	result, err := r.Screen.HandleAction(action)
	if err != nil {
		return ScreenRuntimeResult{}, err
	}
	if r.Metrics != nil {
		unitID := ""
		if unit, err := r.Course.CurrentUnit(); err == nil {
			unitID = unit.ID
		}
		r.Metrics.LogEvent("learner_action", unitID, map[string]any{"action": string(action)})
	}

	ctx := CourseActionContext{}

	if r.LastEvaluation != nil {
		correct := r.LastEvaluation.Correct
		ctx.LastEvaluationCorrect = &correct
	}

	switch action {
	case ActionNext:
		if result.NextUnit {
			if err := r.moveNextWithContext(ctx); err != nil {
				return ScreenRuntimeResult{}, err
			}
		}

	case ActionPrevious:
		if result.PreviousUnit {
			if err := r.movePrevious(); err != nil {
				return ScreenRuntimeResult{}, err
			}
		}

	case ActionRepeat:
		if result.Repeat {
			if err := r.reloadCurrentUnit(); err != nil {
				return ScreenRuntimeResult{}, err
			}
		}
	}

	return result, nil
}

func (r *LearningRuntime) moveNext() error {
	return r.moveNextWithContext(CourseActionContext{})
}

func (r *LearningRuntime) moveNextWithContext(
	ctx CourseActionContext,
) error {
	oldUnit, _ := r.Course.CurrentUnit()
	if r.Progress != nil {
		if oldUnit.Type == "exercise" && ctx.LastEvaluationCorrect == nil && !ctx.ExerciseIncomplete && !ctx.Skipped {
			if correct, hasAnswer := r.Progress.LastAnswerCorrect(oldUnit.ID); hasAnswer {
				ctx.LastEvaluationCorrect = &correct
			} else {
				ctx.ExerciseIncomplete = true
			}
		}
		var target, reason string
		if graph := r.Course.Course.TransitionGraph; graph != nil {
			route := r.Progress.ResolveNextWithGraph(oldUnit, ctx, graph)
			target, reason = route.TargetUnitID, route.Reason
			if !route.Found {
				return fmt.Errorf("course transition graph: %s", route.Reason)
			}
			ctx.FinishCourse = route.Terminal
		} else {
			target, reason = r.Progress.DecideNext(oldUnit, r.Course.Course.Units, r.Course.CurrentUnitIndex, ctx)
			ctx.FinishCourse = target == ""
		}
		ctx.NextTarget = target
		ctx.UseNextTarget = true
		if r.Metrics != nil {
			r.Metrics.LogEvent("route_decided", oldUnit.ID, map[string]any{
				"fromUnitId": oldUnit.ID, "toUnitId": target, "reason": reason,
				"terminal": ctx.FinishCourse, "lastAnswerCorrect": ctx.LastEvaluationCorrect,
				"forced": ctx.ForceNext, "skipped": ctx.Skipped,
			})
		}
	}

	if _, err := r.Course.HandleAction(
		ActionNext,
		ctx,
	); err != nil {
		return err
	}
	if r.Progress != nil {
		if oldUnit.Type == "exercise" {
			r.Progress.CompleteExercise(oldUnit.ID, ctx.Skipped)
		} else {
			r.Progress.CompleteUnit(oldUnit.ID, ctx.Skipped)
		}
	}

	if r.Metrics != nil {
		completion := map[string]any{
			"unitType": oldUnit.Type,
			"skipped":  ctx.Skipped,
		}
		if oldUnit.Exercise != nil {
			completion["exerciseId"] = *oldUnit.Exercise
			if ctx.LastEvaluationCorrect != nil {
				completion["lastAnswerCorrect"] = *ctx.LastEvaluationCorrect
			} else if correct, hasAnswer := r.Progress.LastAnswerCorrect(oldUnit.ID); hasAnswer {
				completion["lastAnswerCorrect"] = correct
			}
		}
		r.Metrics.LogEvent("screen_completed", oldUnit.ID, completion)
	}

	if r.Course.IsFinished() {
		r.State = LearningStateFinished
		if r.Metrics != nil {
			r.Metrics.LogEvent("course_completed", oldUnit.ID, map[string]any{
				"courseId": r.Course.Course.ID,
			})
		}
		r.LastActionInput = ActionInput{}
		r.LastEvaluation = nil
		return nil
	}

	return r.loadCurrentUnit()
}

func (r *LearningRuntime) movePrevious() error {
	if _, err := r.Course.HandleAction(
		ActionPrevious,
		CourseActionContext{},
	); err != nil {
		return err
	}

	r.State = LearningStateActive

	r.LastActionInput = ActionInput{}
	r.LastEvaluation = nil

	return r.loadCurrentUnit()
}

func (r *LearningRuntime) loadCurrentUnit() error {
	// Dynamic behavior updates are scoped to one mounted unit instance.
	// Re-entering/repeating a unit starts from its authored baseline.
	r.behaviorOverlay = nil
	unit, err := r.Course.CurrentUnit()
	if err != nil {
		return err
	}

	courseID := r.Course.Course.ID

	screen, err := r.Resources.LoadScreen(courseID, unit.Screen)

	if err != nil {
		return fmt.Errorf(
			"load screen %q: %w",
			unit.Screen,
			err,
		)
	}

	content, err := r.Resources.LoadContent(courseID, unit.Content)
	if err != nil {
		return fmt.Errorf(
			"load content %q: %w",
			unit.Content,
			err,
		)
	}

	resolver := NewResolver(
		r.Registry,
		r.Materials,
		r.PhotoSlots,
		r.Photos,
	)

	resolved, err := resolver.Resolve(
		screen,
		content,
		unit.ID,
	)
	if err != nil {
		return fmt.Errorf(
			"resolve screen %q: %w",
			unit.Screen,
			err,
		)
	}

	r.CurrentScreen = resolved
	r.Screen = NewScreenRuntime(resolved)

	r.LastActionInput = ActionInput{}
	r.LastEvaluation = nil

	if r.Metrics != nil {
		r.Metrics.OnScreenOpened(unit.ID)
		r.Metrics.LogEvent("unit_context", unit.ID, map[string]any{
			"unitType": unit.Type, "title": unit.Title, "screenId": unit.Screen,
			"contentId": unit.Content, "exerciseId": unit.Exercise,
		})
	}
	if r.Progress != nil {
		r.Progress.OnUnitOpened(unit.ID)
	}

	return nil
}

func (r *LearningRuntime) reloadCurrentUnit() error {
	r.State = LearningStateActive
	return r.loadCurrentUnit()
}

func (r *LearningRuntime) Reset() error {
	if r == nil {
		return fmt.Errorf("learning runtime is nil")
	}

	if err := r.Course.Reset(); err != nil {
		return err
	}

	r.State = LearningStateActive
	r.Metrics = NewMetrics()
	if r.Progress == nil {
		r.Progress = NewProgressEngine()
	} else {
		r.Progress.Reset()
	}
	r.LastActionInput = ActionInput{}
	r.LastEvaluation = nil
	r.AttemptHistory = nil

	if err := r.loadCurrentUnit(); err != nil {
		return err
	}
	if r.Metrics != nil {
		unitID := ""
		if unit, err := r.Course.CurrentUnit(); err == nil {
			unitID = unit.ID
		}
		r.Metrics.LogEvent("session_reset", unitID, nil)
	}
	return nil
}

func (r *LearningRuntime) IsActive() bool {
	return r != nil && r.State == LearningStateActive
}

func (r *LearningRuntime) IsFinished() bool {
	return r != nil && r.State == LearningStateFinished
}

func (r *LearningRuntime) Evaluation() *Evaluation {
	if r == nil || r.LastEvaluation == nil {
		return nil
	}
	evaluation := *r.LastEvaluation
	return &evaluation
}

func (r *LearningRuntime) Attempts() int {
	if r == nil || r.Metrics == nil {
		return 0
	}
	return r.Metrics.AttemptsOnScreen()
}

// Behavior возвращает настройки текущего unit'а.
func (r *LearningRuntime) Behavior() map[string]any {
	if r == nil {
		return nil
	}
	result := r.baseBehavior()
	for k, v := range r.behaviorOverlay {
		result[k] = v
	}
	delete(result, "behaviorVersion")
	if encoded, marshalErr := json.Marshal(result); marshalErr == nil {
		sum := sha256.Sum256(encoded)
		result["behaviorVersion"] = "bhv-" + hex.EncodeToString(sum[:6])
	}
	return result
}

func (r *LearningRuntime) baseBehavior() map[string]any {
	result := make(map[string]any)
	for k, v := range r.Course.Course.Behavior {
		result[k] = v
	}
	unit, err := r.Course.CurrentUnit()
	if err == nil {
		for k, v := range unit.Behavior {
			result[k] = v
		}
	}
	return result
}

func (r *LearningRuntime) ComputeFeedback() *Feedback {
	if r == nil || r.Metrics == nil {
		return nil
	}
	if r.LastEvaluation == nil {
		return nil
	}

	if r.Metrics.ConsecutiveWrong() >= 3 {
		return &Feedback{
			ID:       feedbackID("warn-wrong", r.Metrics.ConsecutiveWrong()),
			Severity: "warning",
			Text:     "Три ошибки подряд. Открой подсказку или перечитай условие.",
		}
	}

	if r.Metrics.ConsecutiveCorrect() >= 5 {
		return &Feedback{
			ID:       feedbackID("success-streak", r.Metrics.ConsecutiveCorrect()),
			Severity: "success",
			Text:     "Пять правильных подряд. Хорошо идёшь.",
		}
	}

	if !r.LastEvaluation.Correct &&
		r.Metrics.TimeOnScreen() > 60*time.Second {
		return &Feedback{
			ID: feedbackID(
				"info-long",
				int(r.Metrics.TimeOnScreen().Seconds()),
			),
			Severity: "info",
			Text:     "Долго думал над этим вопросом. В следующий раз попробуй подсказку.",
		}
	}

	return nil
}

func feedbackID(prefix string, n int) string {
	return fmt.Sprintf("%s-%d", prefix, n)
}

// CourseDefinition возвращает определение текущего курса.
func (r *LearningRuntime) CourseDefinition() CourseDefinition {
	if r == nil {
		return CourseDefinition{}
	}
	return r.Course.Course
}

// CurrentUnitPosition возвращает позицию текущего unit'а:
//
//	index — 1-based, позиция в course.Units
//	total — всего unit'ов
//
// Если текущий unit не найден — index = 0.
func (r *LearningRuntime) CurrentUnitPosition() (index int, total int) {
	if r == nil {
		return 0, 0
	}

	course := r.Course.Course
	unit, err := r.Course.CurrentUnit()
	if err != nil {
		return 0, len(course.Units)
	}

	// Точно как в сайдбаре: секция "упражнения" и секция "теория".
	// Упражнения (type == "exercise") отдельно, всё остальное — отдельно.
	isExercise := unit.Type == "exercise"

	var filtered []CourseUnit
	for _, u := range course.Units {
		uIsExercise := u.Type == "exercise"
		if uIsExercise == isExercise {
			filtered = append(filtered, u)
		}
	}

	total = len(filtered)
	for i, u := range filtered {
		if u.ID == unit.ID {
			return i + 1, total
		}
	}

	return 0, total
}
func isDigit(s string) bool {
	return len(s) == 1 && s[0] >= '0' && s[0] <= '9'
}

// Mentoring returns a coaching reaction for the latest evaluated answer.
func (r *LearningRuntime) Mentoring() *MentoringResponse {
	if r == nil {
		return nil
	}
	if r.Metrics == nil {
		return nil
	}
	return BuildMentoring(r.LastEvaluation, r.Metrics, BuildAssessment(r.Metrics.Events()))
}

// Development returns observable learning indicators derived from answer events.
func (r *LearningRuntime) Development() DevelopmentSnapshot {
	if r == nil || r.Metrics == nil {
		return DevelopmentSnapshot{Operations: []DevelopmentOperation{}}
	}
	return BuildDevelopment(r.Metrics.Events())
}

// Assessment returns a conservative summary of demonstrated operations.
func (r *LearningRuntime) Assessment() AssessmentSnapshot {
	if r == nil || r.Metrics == nil {
		return AssessmentSnapshot{Operations: []OperationAssessment{}, Skills: []SkillAssessment{}}
	}

	skillIDs := make([]string, 0)
	seen := make(map[string]struct{})
	if r.Resources != nil {
		for _, unit := range r.Course.Course.Units {
			if unit.Exercise == nil || *unit.Exercise == "" {
				continue
			}
			exercise, err := r.Resources.LoadExercise(r.Course.Course.ID, *unit.Exercise)
			if err != nil || exercise.Skill == "" {
				continue
			}
			if _, exists := seen[exercise.Skill]; exists {
				continue
			}
			seen[exercise.Skill] = struct{}{}
			skillIDs = append(skillIDs, exercise.Skill)
		}
	}
	return BuildAssessmentForSkills(r.Metrics.Events(), skillIDs)
}

// ProgressSnapshot returns the current unit-level route and completion state.
func (r *LearningRuntime) ProgressSnapshot() ProgressSnapshot {
	if r == nil || r.Progress == nil {
		return ProgressSnapshot{Units: []UnitProgress{}}
	}
	currentID := ""
	if unit, err := r.Course.CurrentUnit(); err == nil {
		currentID = unit.ID
	}
	return r.Progress.SnapshotWithFinished(currentID, r.Course.Course.Units, r.State == LearningStateFinished)
}

// AttemptsHistory returns a defensive copy of server-authoritative attempt records.
func (r *LearningRuntime) AttemptsHistory() []AttemptRecord {
	if r == nil {
		return nil
	}
	out := make([]AttemptRecord, len(r.AttemptHistory))
	copy(out, r.AttemptHistory)
	return out
}
