package assets


import (
	"errors"
	"sync"

	"github.com/sisflow/learning-module/internal/domain"
)

var ErrSessionNotFound = errors.New("session not found")

type Repository interface {
	CreateSession(session domain.Session) error
	GetSession(id string) (domain.Session, error)
	UpdateSession(session domain.Session) error

	AddEvent(event domain.Event) error
	ListEvents(sessionID string) ([]domain.Event, error)

	AddMetric(metric domain.Metric) error
	ListMetrics(sessionID string) ([]domain.Metric, error)
}

type Memory struct {
	mu       sync.RWMutex
	sessions map[string]domain.Session
	events   map[string][]domain.Event
	metrics  map[string][]domain.Metric
}

func NewMemory() *Memory {
	return &Memory{
		sessions: make(map[string]domain.Session),
		events:   make(map[string][]domain.Event),
		metrics:  make(map[string][]domain.Metric),
	}
}

func (m *Memory) CreateSession(session domain.Session) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	m.sessions[session.ID] = session
	return nil
}

func (m *Memory) GetSession(id string) (domain.Session, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	session, ok := m.sessions[id]
	if !ok {
		return domain.Session{}, ErrSessionNotFound
	}

	return session, nil
}

func (m *Memory) UpdateSession(session domain.Session) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if _, ok := m.sessions[session.ID]; !ok {
		return ErrSessionNotFound
	}

	m.sessions[session.ID] = session
	return nil
}

func (m *Memory) AddEvent(event domain.Event) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	m.events[event.SessionID] = append(m.events[event.SessionID], event)
	return nil
}

func (m *Memory) ListEvents(sessionID string) ([]domain.Event, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	items := m.events[sessionID]
	out := make([]domain.Event, len(items))
	copy(out, items)

	return out, nil
}

func (m *Memory) AddMetric(metric domain.Metric) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	m.metrics[metric.SessionID] = append(m.metrics[metric.SessionID], metric)
	return nil
}

func (m *Memory) ListMetrics(sessionID string) ([]domain.Metric, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	items := m.metrics[sessionID]
	out := make([]domain.Metric, len(items))
	copy(out, items)

	return out, nil
}