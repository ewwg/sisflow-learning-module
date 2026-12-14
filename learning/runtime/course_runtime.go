package runtime

import (
	"fmt"

	"github.com/sisflow/learning-module/learning/coursegraph"
)

type CourseActionContext struct {
	LastEvaluationCorrect *bool
	ExerciseIncomplete    bool
	ForceNext             bool
	NextTarget            string
	UseNextTarget         bool
	FinishCourse          bool
	Skipped               bool
}

type CourseRuntimeState string

const (
	CourseStateActive   CourseRuntimeState = "active"
	CourseStateFinished CourseRuntimeState = "finished"
)

type BehaviorAdaptationConfig struct {
	Enabled              bool           `json:"enabled,omitempty"`
	OnConsecutiveWrong   int            `json:"onConsecutiveWrong,omitempty"`
	OnWrongPatch         map[string]any `json:"onWrongPatch,omitempty"`
	OnConsecutiveCorrect int            `json:"onConsecutiveCorrect,omitempty"`
	OnCorrectPatch       map[string]any `json:"onCorrectPatch,omitempty"`
}

type CourseDefinition struct {
	ID                 string                   `json:"id"`
	Version            string                   `json:"version"`
	Title              string                   `json:"title"`
	Description        string                   `json:"description"`
	Entry              string                   `json:"entry"`
	TransitionGraph    *coursegraph.Graph       `json:"transition_graph,omitempty"`
	Behavior           map[string]any           `json:"behavior,omitempty"`
	BehaviorAdaptation BehaviorAdaptationConfig `json:"behaviorAdaptation,omitempty"`
	Units              []CourseUnit             `json:"units"`
}
type CourseRuntime struct {
	Course CourseDefinition

	CurrentUnitIndex int
	State            CourseRuntimeState

	history []int
}

type CourseUnit struct {
	ID       string
	Type     string
	Title    string
	Screen   string
	Content  string
	Exercise *string
	Next     *string

	OnCorrect    *string
	OnWrong      *string
	OnIncomplete *string

	Behavior map[string]any `json:"behavior,omitempty"`
}

type CourseRuntimeResult struct {
	State CourseRuntimeState

	UnitID      string
	UnitType    string
	ScreenID    string
	ContentID   string
	UnitChanged bool

	CurrentIndex int
	TotalUnits   int
}

func NewCourseRuntime(course CourseDefinition) (*CourseRuntime, error) {
	if len(course.Units) == 0 {
		return nil, fmt.Errorf("course %q contains no units", course.ID)
	}

	entryIndex := findUnitIndex(course.Units, course.Entry)
	if entryIndex < 0 {
		return nil, fmt.Errorf(
			"course %q entry unit %q not found",
			course.ID,
			course.Entry,
		)
	}

	return &CourseRuntime{
		Course:           course,
		CurrentUnitIndex: entryIndex,
		State:            CourseStateActive,
		history:          make([]int, 0, len(course.Units)),
	}, nil
}

func (r *CourseRuntime) CurrentUnit() (CourseUnit, error) {
	if r == nil {
		return CourseUnit{}, fmt.Errorf("course runtime is nil")
	}

	if len(r.Course.Units) == 0 {
		return CourseUnit{}, fmt.Errorf("course contains no units")
	}

	if r.CurrentUnitIndex < 0 ||
		r.CurrentUnitIndex >= len(r.Course.Units) {
		return CourseUnit{}, fmt.Errorf(
			"current unit index %d is out of range",
			r.CurrentUnitIndex,
		)
	}

	return r.Course.Units[r.CurrentUnitIndex], nil
}

func (r *CourseRuntime) CurrentResult() (CourseRuntimeResult, error) {
	if r == nil {
		return CourseRuntimeResult{}, fmt.Errorf("course runtime is nil")
	}

	unit, err := r.CurrentUnit()
	if err != nil {
		return CourseRuntimeResult{}, err
	}

	return r.resultForUnit(unit, false), nil
}

func (r *CourseRuntime) HandleAction(
	action ActionToken,
	ctx CourseActionContext,
) (CourseRuntimeResult, error) {
	if r == nil {
		return CourseRuntimeResult{}, fmt.Errorf("course runtime is nil")
	}

	if !action.IsValid() {
		return CourseRuntimeResult{}, fmt.Errorf(
			"unknown action token %q",
			action,
		)
	}

	if r.State == CourseStateFinished {
		return CourseRuntimeResult{}, fmt.Errorf(
			"course %q is already finished",
			r.Course.ID,
		)
	}

	switch action {
	case ActionNext:
		return r.moveNext(ctx)

	case ActionPrevious:
		return r.movePrevious()

	case ActionSubmit:
		return r.delegateCurrent(action)

	case ActionRepeat:
		return r.delegateCurrent(action)

	case ActionFinishScreen:
		return r.delegateCurrent(action)

	default:
		return CourseRuntimeResult{}, fmt.Errorf(
			"unsupported action %q",
			action,
		)
	}
}

func (r *CourseRuntime) Reset() error {
	if r == nil {
		return fmt.Errorf("course runtime is nil")
	}

	entryIndex := findUnitIndex(r.Course.Units, r.Course.Entry)
	if entryIndex < 0 {
		return fmt.Errorf(
			"course entry unit %q not found",
			r.Course.Entry,
		)
	}

	r.CurrentUnitIndex = entryIndex
	r.State = CourseStateActive
	r.history = r.history[:0]

	return nil
}

func (r *CourseRuntime) IsActive() bool {
	return r != nil && r.State == CourseStateActive
}

func (r *CourseRuntime) IsFinished() bool {
	return r != nil && r.State == CourseStateFinished
}

func (r *CourseRuntime) moveNext(
	ctx CourseActionContext,
) (CourseRuntimeResult, error) {
	unit, err := r.CurrentUnit()
	if err != nil {
		return CourseRuntimeResult{}, err
	}

	if ctx.FinishCourse {
		r.State = CourseStateFinished
		return r.resultForUnit(unit, false), nil
	}

	target := r.pickNextTarget(unit, ctx)
	if target == "" {
		if ctx.UseNextTarget {
			return CourseRuntimeResult{}, fmt.Errorf("course transition selected no unit and did not select a terminal state")
		}
		r.State = CourseStateFinished
		return r.resultForUnit(unit, false), nil
	}

	nextIndex := findUnitIndex(r.Course.Units, target)
	if nextIndex < 0 {
		return CourseRuntimeResult{}, fmt.Errorf(
			"unit %q references unknown next unit %q",
			unit.ID,
			target,
		)
	}

	r.history = append(r.history, r.CurrentUnitIndex)
	r.CurrentUnitIndex = nextIndex

	return r.resultForUnit(r.Course.Units[nextIndex], true), nil
}
func (r *CourseRuntime) pickNextTarget(
	unit CourseUnit,
	ctx CourseActionContext,
) string {
	if ctx.UseNextTarget {
		return ctx.NextTarget
	}
	// Если пользователь явно пропускает — идём на next, игнорируя onWrong.
	if ctx.ForceNext {
		if unit.Next != nil {
			return *unit.Next
		}
		nextIndex := r.CurrentUnitIndex + 1
		if nextIndex >= len(r.Course.Units) {
			return ""
		}
		return r.Course.Units[nextIndex].ID
	}

	if ctx.LastEvaluationCorrect != nil {
		if *ctx.LastEvaluationCorrect && unit.OnCorrect != nil {
			return *unit.OnCorrect
		}
		if !*ctx.LastEvaluationCorrect && unit.OnWrong != nil {
			return *unit.OnWrong
		}
	}
	if ctx.ExerciseIncomplete && unit.OnIncomplete != nil {
		return *unit.OnIncomplete
	}

	if unit.Next != nil {
		return *unit.Next
	}

	nextIndex := r.CurrentUnitIndex + 1
	if nextIndex >= len(r.Course.Units) {
		return ""
	}
	return r.Course.Units[nextIndex].ID
}

func (r *CourseRuntime) movePrevious() (CourseRuntimeResult, error) {
	if len(r.history) == 0 {
		unit, err := r.CurrentUnit()
		if err != nil {
			return CourseRuntimeResult{}, err
		}
		return r.resultForUnit(unit, false), nil
	}

	last := len(r.history) - 1
	previousIndex := r.history[last]
	r.history = r.history[:last]
	r.CurrentUnitIndex = previousIndex

	return r.resultForUnit(
		r.Course.Units[previousIndex],
		true,
	), nil
}

func (r *CourseRuntime) delegateCurrent(
	action ActionToken,
) (CourseRuntimeResult, error) {
	unit, err := r.CurrentUnit()
	if err != nil {
		return CourseRuntimeResult{}, err
	}

	return r.resultForUnit(unit, false), nil
}

func (r *CourseRuntime) resultForUnit(
	unit CourseUnit,
	unitChanged bool,
) CourseRuntimeResult {
	return CourseRuntimeResult{
		State:        r.State,
		UnitID:       unit.ID,
		UnitType:     unit.Type,
		ScreenID:     unit.Screen,
		ContentID:    unit.Content,
		UnitChanged:  unitChanged,
		CurrentIndex: r.CurrentUnitIndex,
		TotalUnits:   len(r.Course.Units),
	}
}

func findUnitIndex(units []CourseUnit, id string) int {
	for i, unit := range units {
		if unit.ID == id {
			return i
		}
	}

	return -1
}

func (r *CourseRuntime) JumpTo(unitID string) error {
	if r == nil {
		return fmt.Errorf("course runtime is nil")
	}
	idx := findUnitIndex(r.Course.Units, unitID)
	if idx < 0 {
		return fmt.Errorf("unit %q not found", unitID)
	}
	if idx == r.CurrentUnitIndex {
		return nil
	}
	r.history = append(r.history, r.CurrentUnitIndex)
	r.CurrentUnitIndex = idx
	r.State = CourseStateActive
	return nil
}
