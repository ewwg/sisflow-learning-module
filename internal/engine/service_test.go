package engine

import (
	"testing"

	"github.com/sisflow/learning-module/internal/content"
	"github.com/sisflow/learning-module/internal/domain"
	"github.com/sisflow/learning-module/internal/store"
	// "github.com/sisflow/learning-module/internal/store"
)

func TestCorrectAnswerProducesMetrics(t *testing.T) {
	c := &content.Catalog{Trainers: map[string]domain.Trainer{"t": {ID: "t", Version: "1", Locale: "ru", Stages: []domain.Stage{{ID: "s", Tasks: []domain.Task{{ID: "q", Type: "single_choice", CorrectOptionID: "yes", Metadata: map[string]string{"knowledge_gap": "x"}}}}}}}}
	svc := NewService(c, store.NewMemory())
	s, err := svc.CreateSession(CreateSessionInput{TrainerID: "t", UserID: "u"})
	if err != nil {
		t.Fatal(err)
	}
	ev, err := svc.Respond(s.ID, domain.Response{StageID: "s", TaskID: "q", OptionID: "yes"})
	if err != nil {
		t.Fatal(err)
	}
	if !ev.Correct {
		t.Fatal("expected correct")
	}
	ms, err := svc.Metrics(s.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(ms) == 0 {
		t.Fatal("expected metrics")
	}
}
