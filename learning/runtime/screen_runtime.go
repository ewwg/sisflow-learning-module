package runtime

import "fmt"

// ScreenRuntimeState describes the current execution state of a screen.
//
// The runtime does not render UI and does not know anything about React.
// It only describes what happened and what the host should do next.
type ScreenRuntimeState string

const (
	ScreenStateActive   ScreenRuntimeState = "active"
	ScreenStateFinished ScreenRuntimeState = "finished"
)

// ScreenRuntime contains the execution state of one resolved screen.
type ScreenRuntime struct {
	Screen ResolvedScreen
	State  ScreenRuntimeState
}

// ScreenRuntimeResult is returned after processing an action.
type ScreenRuntimeResult struct {
	State  ScreenRuntimeState
	Action ActionToken

	NextUnit     bool
	PreviousUnit bool
	Submit       bool
	Repeat       bool
	FinishScreen bool
}

// NewScreenRuntime creates a runtime instance for a resolved screen.
func NewScreenRuntime(screen ResolvedScreen) *ScreenRuntime {
	return &ScreenRuntime{
		Screen: screen,
		State:  ScreenStateActive,
	}
}

// HandleAction processes one action against the current screen.
//
// Navigation itself is deliberately not performed here.
// The course runtime will decide which unit comes next or previous.
func (r *ScreenRuntime) HandleAction(action ActionToken) (ScreenRuntimeResult, error) {
	if r == nil {
		return ScreenRuntimeResult{}, fmt.Errorf("screen runtime is nil")
	}

	if !action.IsValid() {
		return ScreenRuntimeResult{}, fmt.Errorf("unknown action token %q", action)
	}

	if r.State == ScreenStateFinished {
		return ScreenRuntimeResult{}, fmt.Errorf(
			"screen %q is already finished",
			r.Screen.ScreenID,
		)
	}

	actionResult, err := ResolveAction(action)
	if err != nil {
		return ScreenRuntimeResult{}, err
	}

	result := ScreenRuntimeResult{
		State:        r.State,
		Action:       actionResult.Action,
		NextUnit:     actionResult.NextUnit,
		PreviousUnit: actionResult.PreviousUnit,
		Submit:       actionResult.Submit,
		Repeat:       actionResult.Repeat,
		FinishScreen: actionResult.FinishScreen,
	}

	if actionResult.FinishScreen {
		r.State = ScreenStateFinished
		result.State = ScreenStateFinished
	}

	return result, nil
}

// Reset returns the screen runtime to its active state.
func (r *ScreenRuntime) Reset() error {
	if r == nil {
		return fmt.Errorf("screen runtime is nil")
	}

	r.State = ScreenStateActive

	return nil
}

// IsActive reports whether the screen can process actions.
func (r *ScreenRuntime) IsActive() bool {
	return r != nil && r.State == ScreenStateActive
}

// IsFinished reports whether the screen has finished.
func (r *ScreenRuntime) IsFinished() bool {
	return r != nil && r.State == ScreenStateFinished
}

