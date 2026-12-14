package runtime

import "fmt"

type ActionToken string

const (
	ActionNext         ActionToken = "next"
	ActionPrevious     ActionToken = "previous"
	ActionSubmit       ActionToken = "submit"
	ActionRepeat       ActionToken = "repeat"
	ActionFinishScreen ActionToken = "finish_screen"
	ActionSkip         ActionToken = "skip"
	ActionRetry        ActionToken = "retry"
	ActionHint         ActionToken = "hint"
	ActionJump         ActionToken = "jump"
)

func (a ActionToken) IsValid() bool {
	switch a {
	case ActionNext, ActionPrevious, ActionSubmit,
		ActionRepeat, ActionFinishScreen, ActionJump, ActionSkip, ActionRetry, ActionHint:
		return true
	}
	return false
}

func ParseAction(s string) (ActionToken, error) {
	switch s {
	case "next":
		return ActionNext, nil
	case "previous":
		return ActionPrevious, nil
	case "submit":
		return ActionSubmit, nil
	case "repeat":
		return ActionRepeat, nil
	case "finish_screen":
		return ActionFinishScreen, nil
	case "skip":
		return ActionSkip, nil
	case "retry":
		return ActionRetry, nil
	case "hint":
		return ActionHint, nil
	case "jump":
		return ActionJump, nil
	}
	return "", fmt.Errorf("unknown action %q", s)
}

// ActionResolution описывает, что значит действие для экрана.
// ScreenRuntime превращает ActionToken в этот результат.
type ActionResolution struct {
	Action       ActionToken
	NextUnit     bool
	PreviousUnit bool
	Submit       bool
	Repeat       bool
	FinishScreen bool
}

// ResolveAction превращает ActionToken в ActionResolution.
// Чистая функция, без состояния.
func ResolveAction(action ActionToken) (ActionResolution, error) {
	if !action.IsValid() {
		return ActionResolution{}, fmt.Errorf(
			"unknown action token %q", action,
		)
	}

	result := ActionResolution{Action: action}

	switch action {
	case ActionNext:
		result.NextUnit = true
	case ActionPrevious:
		result.PreviousUnit = true
	case ActionSubmit:
		result.Submit = true
	case ActionRepeat:
		result.Repeat = true
	case ActionFinishScreen:
		result.FinishScreen = true
	case ActionSkip:
		// Skip обрабатывается уровнем LearningRuntime,
		// не ScreenRuntime. Здесь только метка.
	case ActionRetry:
		// Retry тоже обрабатывается LearningRuntime.
	case ActionHint:
		// Hint регистрируется LearningRuntime и не меняет экран.
	case ActionJump:
		return ActionResolution{Action: action}, nil
	}

	return result, nil
}
