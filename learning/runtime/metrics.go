package runtime

import (
	"sync"
	"time"
)

type Event struct {
	TS      time.Time      `json:"ts"`
	Type    string         `json:"type"`
	UnitID  string         `json:"unitId,omitempty"`
	Payload map[string]any `json:"payload,omitempty"`
}

type MetricsSnapshot struct {
	AttemptsOnScreen   int   `json:"attemptsOnScreen"`
	ConsecutiveWrong   int   `json:"consecutiveWrong"`
	ConsecutiveCorrect int   `json:"consecutiveCorrect"`
	HintsUsed          int   `json:"hintsUsed"`
	SkipsUsed          int   `json:"skipsUsed"`
	TimeOnScreenMS     int64 `json:"timeOnScreenMs"`
	HasAnswered        bool  `json:"hasAnswered"`
}

type Metrics struct {
	mu sync.Mutex

	events []Event

	sessionStartedAt time.Time

	consecutiveWrong   int
	consecutiveCorrect int

	hintsUsed int
	skipsUsed int

	currentScreenID  string
	screenOpenedAt   time.Time
	answeredOnScreen bool
	attemptsOnScreen int
}

func NewMetrics() *Metrics {
	return &Metrics{
		events:           make([]Event, 0, 64),
		sessionStartedAt: time.Now(),
	}
}

// ─── Запись событий ──────────────────────────────────────

func (m *Metrics) LogEvent(
	eventType string,
	unitID string,
	payload map[string]any,
) {
	if m == nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()

	m.events = append(m.events, Event{
		TS:      time.Now(),
		Type:    eventType,
		UnitID:  unitID,
		Payload: payload,
	})
}

func (m *Metrics) OnScreenOpened(unitID string) {
	if m == nil {
		return
	}
	m.mu.Lock()
	m.currentScreenID = unitID
	m.screenOpenedAt = time.Now()
	m.answeredOnScreen = false
	m.attemptsOnScreen = 0
	// Consecutive-answer streaks are local to one exercise/screen.
	// Course-wide totals remain in the event history and ProgressEngine.
	m.consecutiveWrong = 0
	m.consecutiveCorrect = 0
	m.mu.Unlock()

	m.LogEvent("screen_opened", unitID, nil)
}

func (m *Metrics) OnAnswer(correct bool) {
	if m == nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()

	m.answeredOnScreen = true

	if correct {
		m.consecutiveCorrect++
		m.consecutiveWrong = 0
	} else {
		m.consecutiveWrong++
		m.consecutiveCorrect = 0
	}
}

func (m *Metrics) OnAttempt() {
	if m == nil {
		return
	}
	m.mu.Lock()
	m.attemptsOnScreen++
	m.mu.Unlock()
}

func (m *Metrics) OnHint(unitID string, payload map[string]any) {
	if m == nil {
		return
	}
	m.mu.Lock()
	m.hintsUsed++
	if unitID == "" {
		unitID = m.currentScreenID
	}
	m.mu.Unlock()
	m.LogEvent("hint_used", unitID, payload)
}

func (m *Metrics) OnSkip() {
	if m == nil {
		return
	}
	m.mu.Lock()
	m.skipsUsed++
	m.mu.Unlock()

	m.LogEvent("skip_used", m.currentScreenID, nil)
}

// ─── Чтение ──────────────────────────────────────────────

func (m *Metrics) ConsecutiveWrong() int {
	if m == nil {
		return 0
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.consecutiveWrong
}

func (m *Metrics) ConsecutiveCorrect() int {
	if m == nil {
		return 0
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.consecutiveCorrect
}

func (m *Metrics) HintsUsed() int {
	if m == nil {
		return 0
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.hintsUsed
}

func (m *Metrics) SkipsUsed() int {
	if m == nil {
		return 0
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.skipsUsed
}

func (m *Metrics) AttemptsOnScreen() int {
	if m == nil {
		return 0
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.attemptsOnScreen
}

func (m *Metrics) TimeOnScreen() time.Duration {
	if m == nil {
		return 0
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return time.Since(m.screenOpenedAt)
}

func (m *Metrics) HasAnswered() bool {
	if m == nil {
		return false
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.answeredOnScreen
}

// Snapshot returns an immutable evidence view for backend decision policies.
// It intentionally contains server-observed runtime facts only; client-side
// interaction telemetry remains supplemental until explicitly ingested.
func (m *Metrics) Snapshot() MetricsSnapshot {
	if m == nil {
		return MetricsSnapshot{}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	var elapsed int64
	if !m.screenOpenedAt.IsZero() {
		elapsed = time.Since(m.screenOpenedAt).Milliseconds()
	}
	return MetricsSnapshot{
		AttemptsOnScreen:   m.attemptsOnScreen,
		ConsecutiveWrong:   m.consecutiveWrong,
		ConsecutiveCorrect: m.consecutiveCorrect,
		HintsUsed:          m.hintsUsed,
		SkipsUsed:          m.skipsUsed,
		TimeOnScreenMS:     elapsed,
		HasAnswered:        m.answeredOnScreen,
	}
}

func (m *Metrics) Events() []Event {
	if m == nil {
		return nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]Event, len(m.events))
	copy(out, m.events)
	return out
}

// EventCount returns the number of recorded events. It is used by journal
// replay to restore original action timestamps without changing event order.
func (m *Metrics) EventCountByType(eventType string) int {
	if m == nil {
		return 0
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	count := 0
	for _, event := range m.events {
		if event.Type == eventType {
			count++
		}
	}
	return count
}

func (m *Metrics) EventCount() int {
	if m == nil {
		return 0
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.events)
}

// StampEventsSince assigns the durable action timestamp to events reconstructed
// while replaying one journal action. Older journals without timestamps retain
// their replay-time timestamps.
func (m *Metrics) StampEventsSince(start int, at time.Time) {
	if m == nil || at.IsZero() {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if start < 0 {
		start = 0
	}
	if start > len(m.events) {
		return
	}
	for i := start; i < len(m.events); i++ {
		m.events[i].TS = at
	}
}

// StampEventsRange restores timestamps for a bounded slice of replayed events.
func (m *Metrics) StampEventsRange(start, end int, at time.Time) {
	if m == nil || at.IsZero() {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if start < 0 {
		start = 0
	}
	if end > len(m.events) {
		end = len(m.events)
	}
	if start > end {
		return
	}
	for i := start; i < end; i++ {
		m.events[i].TS = at
	}
}
