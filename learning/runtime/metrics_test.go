package runtime

import "testing"

func TestConsecutiveWrongResetsOnNewScreen(t *testing.T) {
	m := NewMetrics()
	m.OnScreenOpened("exercise-a")
	m.OnAnswer(false)
	m.OnAnswer(false)
	if got := m.ConsecutiveWrong(); got != 2 {
		t.Fatalf("want streak 2, got %d", got)
	}
	m.OnScreenOpened("exercise-b")
	if got := m.ConsecutiveWrong(); got != 0 {
		t.Fatalf("streak leaked into next exercise: %d", got)
	}
	m.OnAnswer(false)
	if got := m.ConsecutiveWrong(); got != 1 {
		t.Fatalf("new exercise streak should start at 1, got %d", got)
	}
}
