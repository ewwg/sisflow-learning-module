package engine

import (
	"errors"
	"fmt"
	"time"

	"github.com/sisflow/learning-module/internal/content"
	"github.com/sisflow/learning-module/internal/domain"
	"github.com/sisflow/learning-module/internal/metrics"
	"github.com/sisflow/learning-module/internal/store"
)

var ErrTrainerNotFound = errors.New("trainer not found")
var ErrSessionNotFound = errors.New("session not found")
var ErrTaskNotFound = errors.New("task not found")

type Service struct {
	catalog *content.Catalog
	repo    store.Repository
	metric  *metrics.Engine
}

func NewService(c *content.Catalog, r store.Repository) *Service {
	return &Service{catalog: c, repo: r, metric: metrics.New(r)}
}
func (s *Service) Trainers() []domain.Trainer { return s.catalog.List() }
func (s *Service) Trainer(id string) (domain.Trainer, error) {
	t, ok := s.catalog.Get(id)
	if !ok {
		return domain.Trainer{}, ErrTrainerNotFound
	}
	return t, nil
}

type CreateSessionInput struct {
	UserID      string `json:"user_id"`
	ExternalRef string `json:"external_ref,omitempty"`
	TrainerID   string `json:"trainer_id"`
	Mode        string `json:"mode"`
	Locale      string `json:"locale"`
}

func (s *Service) CreateSession(in CreateSessionInput) (domain.Session, error) {
	t, err := s.Trainer(in.TrainerID)
	if err != nil {
		return domain.Session{}, err
	}
	if in.Mode == "" {
		in.Mode = "standalone"
	}
	if in.Locale == "" {
		in.Locale = t.Locale
	}
	now := time.Now().UTC()
	id := fmt.Sprintf("ses_%d", now.UnixNano())
	x := domain.Session{ID: id, TrainerID: t.ID, TrainerVersion: t.Version, UserID: in.UserID, ExternalRef: in.ExternalRef, Mode: in.Mode, Locale: in.Locale, Status: "active", StartedAt: now, UpdatedAt: now}
	if err := s.repo.CreateSession(x); err != nil {
		return domain.Session{}, err
	}
	_ = s.repo.AddEvent(domain.Event{ID: "evt_" + id + "_created", SessionID: id, Type: "session.created", CreatedAt: now})
	return x, nil
}
func (s *Service) Session(id string) (domain.Session, error) {
	x, err := s.repo.GetSession(id)
	if err != nil {
		return domain.Session{}, ErrSessionNotFound
	}
	return x, nil
}
func (s *Service) CurrentTask(id string) (domain.Stage, domain.Task, error) {
	x, err := s.Session(id)
	if err != nil {
		return domain.Stage{}, domain.Task{}, err
	}
	t, err := s.Trainer(x.TrainerID)
	if err != nil {
		return domain.Stage{}, domain.Task{}, err
	}
	if x.CurrentStage >= len(t.Stages) {
		return domain.Stage{}, domain.Task{}, ErrTaskNotFound
	}
	st := t.Stages[x.CurrentStage]
	if x.CurrentTask >= len(st.Tasks) {
		return domain.Stage{}, domain.Task{}, ErrTaskNotFound
	}
	return st, st.Tasks[x.CurrentTask], nil
}
func (s *Service) Respond(id string, r domain.Response) (domain.Evaluation, error) {
	x, err := s.Session(id)
	if err != nil {
		return domain.Evaluation{}, err
	}
	st, task, err := s.CurrentTask(id)
	if err != nil {
		return domain.Evaluation{}, err
	}
	if r.StageID != st.ID || r.TaskID != task.ID {
		return domain.Evaluation{}, errors.New("response does not match current task")
	}
	ev := domain.Evaluation{Correct: true, Result: "recorded", NextAction: "advance", Score: 1, Details: map[string]string{}}
	switch task.Type {
	case "single_choice":
		ev.Correct = r.OptionID == task.CorrectOptionID
		if ev.Correct {
			ev.Result = "correct"
			ev.Score = 10
		} else {
			ev.Result = "incorrect"
			ev.Score = 0
			ev.KnowledgeGap = task.Metadata["knowledge_gap"]
			ev.NextAction = "remediate"
		}
	case "transfer":
		ev.Result = "transfer_recorded"
	}
	now := time.Now().UTC()
	_ = s.repo.AddEvent(domain.Event{ID: fmt.Sprintf("evt_%d", now.UnixNano()), SessionID: id, Type: "response.evaluated", StageID: st.ID, TaskID: task.ID, Payload: ev, CreatedAt: now})
	s.metric.RecordResponse(id, st, task, r, ev)
	if ev.NextAction == "advance" {
		x.CurrentTask++
		if x.CurrentTask >= len(st.Tasks) {
			x.CurrentStage++
			x.CurrentTask = 0
		}
		if x.CurrentStage >= len(s.mustTrainer(x.TrainerID).Stages) {
			x.Status = "completed"
		}
		x.UpdatedAt = now
		_ = s.repo.UpdateSession(x)
	}
	return ev, nil
}
func (s *Service) mustTrainer(id string) domain.Trainer { t, _ := s.Trainer(id); return t }

func (s *Service) Progress(id string) (domain.Progress, error) {
	x, err := s.Session(id)
	if err != nil {
		return domain.Progress{}, err
	}
	t, err := s.Trainer(x.TrainerID)
	if err != nil {
		return domain.Progress{}, err
	}
	evs, _ := s.repo.ListEvents(id)
	p := domain.Progress{SessionID: id, Stage: x.CurrentStage + 1, TotalStages: len(t.Stages), Status: x.Status}
	for _, e := range evs {
		if e.Type == "response.evaluated" {
			p.CompletedTasks++
			if v, ok := e.Payload.(domain.Evaluation); ok && v.Correct {
				p.CorrectAnswers++
			}
			if v, ok := e.Payload.(domain.Evaluation); ok && v.NextAction == "remediate" {
				p.RemediationCount++
			}
		}
	}
	return p, nil
}
func (s *Service) Metrics(id string) ([]domain.Metric, error) { return s.repo.ListMetrics(id) }
func (s *Service) Events(id string) ([]domain.Event, error)   { return s.repo.ListEvents(id) }
