package assessmentengine

import (
	"bytes"
	"errors"
	"testing"
	"time"
)

type memoryStore struct{ rows map[string]Attempt }

func (m *memoryStore) Create(a Attempt) error {
	if m.rows == nil {
		m.rows = map[string]Attempt{}
	}
	if _, ok := m.rows[a.ID]; ok {
		return errors.New("duplicate")
	}
	m.rows[a.ID] = cloneAttempt(a)
	return nil
}
func (m *memoryStore) Get(id string) (Attempt, error) {
	a, ok := m.rows[id]
	if !ok {
		return Attempt{}, ErrNotFound
	}
	return cloneAttempt(a), nil
}
func (m *memoryStore) Update(a Attempt) error {
	if _, ok := m.rows[a.ID]; !ok {
		return ErrNotFound
	}
	m.rows[a.ID] = cloneAttempt(a)
	return nil
}
func testDefinition() Definition {
	return Definition{ID: "assessment-final", Version: "1.0.0", SelectionCount: 2, PassRule: "all_required_correct", PassScore: 1, MaxScore: 1, Items: []Item{{Ref: ItemRef{"item-1", "1.0.0"}, AnswerKey: "a", Weight: .5}, {Ref: ItemRef{"item-2", "1.0.0"}, AnswerKey: "b", Weight: .5}, {Ref: ItemRef{"item-3", "1.0.0"}, AnswerKey: "c", Weight: .5}}}
}
func TestAttemptSelectionPersistedAndNoReplacement(t *testing.T) {
	s := &memoryStore{}
	e := Engine{Store: s, Now: func() time.Time { return time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC) }, Rand: bytes.NewReader(bytes.Repeat([]byte{0x42}, 128))}
	a, err := e.CreateAttempt(testDefinition())
	if err != nil {
		t.Fatal(err)
	}
	if len(a.SelectedItems) != 2 {
		t.Fatalf("selected %d items", len(a.SelectedItems))
	}
	if a.SelectedItems[0] == a.SelectedItems[1] {
		t.Fatal("duplicate selected item")
	}
	persisted, err := s.Get(a.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(persisted.SelectedItems) != 2 || persisted.SelectedItems[0] != a.SelectedItems[0] || persisted.SelectedItems[1] != a.SelectedItems[1] {
		t.Fatal("selection was not persisted in order")
	}
}
func TestAttemptCompletesScoresAndCloses(t *testing.T) {
	s := &memoryStore{}
	e := Engine{Store: s, Rand: bytes.NewReader(bytes.Repeat([]byte{0x11}, 128))}
	a, err := e.CreateAttempt(testDefinition())
	if err != nil {
		t.Fatal(err)
	}
	d := testDefinition()
	for _, ref := range a.SelectedItems {
		item, _ := findItem(d.Items, ref)
		a, err = e.Submit(d, a.ID, ref, item.AnswerKey)
		if err != nil {
			t.Fatal(err)
		}
	}
	if a.Status != StatusPassed || a.Result == nil || a.Result.Score != 1 || a.Result.Correct != 2 {
		t.Fatalf("unexpected result: %+v", a)
	}
	_, err = e.Submit(d, a.ID, a.SelectedItems[0], "a")
	if !errors.Is(err, ErrAttemptClosed) {
		t.Fatalf("expected closed attempt, got %v", err)
	}
}
func TestRejectsUnselectedAndDuplicateResponse(t *testing.T) {
	s := &memoryStore{}
	e := Engine{Store: s, Rand: bytes.NewReader(bytes.Repeat([]byte{0x11}, 128))}
	a, err := e.CreateAttempt(testDefinition())
	if err != nil {
		t.Fatal(err)
	}
	d := testDefinition()
	if _, err = e.Submit(d, a.ID, ItemRef{"not-selected", "1.0.0"}, "a"); !errors.Is(err, ErrItemNotSelected) {
		t.Fatalf("got %v", err)
	}
	ref := a.SelectedItems[0]
	if _, err = e.Submit(d, a.ID, ref, "wrong"); err != nil {
		t.Fatal(err)
	}
	if _, err = e.Submit(d, a.ID, ref, "again"); !errors.Is(err, ErrAlreadyAnswered) {
		t.Fatalf("got %v", err)
	}
}
func TestDefinitionRejectsMissingWeightForRandomBankItem(t *testing.T) {
	d := testDefinition()
	d.Items[2].Weight = 0
	e := Engine{Store: &memoryStore{}}
	if _, err := e.CreateAttempt(d); err == nil {
		t.Fatal("expected incomplete scoring policy to be rejected")
	}
}

func TestFileStoreRestoresAttemptAfterReopen(t *testing.T) {
	dir := t.TempDir()
	first := &FileStore{Dir: dir}
	engine := Engine{Store: first, Rand: bytes.NewReader(bytes.Repeat([]byte{0x22}, 128))}
	created, err := engine.CreateAttempt(testDefinition())
	if err != nil {
		t.Fatal(err)
	}
	// A new store instance models a process restart.
	restarted := &FileStore{Dir: dir}
	restored, err := restarted.Get(created.ID)
	if err != nil {
		t.Fatal(err)
	}
	if restored.Status != StatusActive || len(restored.SelectedItems) != 2 {
		t.Fatalf("restored attempt lost state: %+v", restored)
	}
	if restored.SelectedItems[0] != created.SelectedItems[0] || restored.SelectedItems[1] != created.SelectedItems[1] {
		t.Fatal("restored selection differs from original selection")
	}
}
