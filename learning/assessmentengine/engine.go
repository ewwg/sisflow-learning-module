// Package assessmentengine implements deterministic, server-authoritative
// assessment attempts. It is intentionally separate from learning mastery
// aggregation (learning/runtime.BuildAssessment).
package assessmentengine

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"sort"
	"strings"
	"time"
)

var (
	ErrNotFound        = errors.New("assessment attempt not found")
	ErrAttemptClosed   = errors.New("assessment attempt is not active")
	ErrItemNotSelected = errors.New("item is not part of this attempt")
	ErrAlreadyAnswered = errors.New("item already answered")
)

type ItemRef struct {
	ID      string `json:"id"`
	Version string `json:"version"`
}

type Item struct {
	Ref       ItemRef `json:"ref"`
	AnswerKey string  `json:"answer_key"`
	Weight    float64 `json:"weight"`
}

type Definition struct {
	ID             string  `json:"id"`
	Version        string  `json:"version"`
	SelectionCount int     `json:"selection_count"`
	Items          []Item  `json:"items"`
	PassRule       string  `json:"pass_rule"` // all_required_correct
	PassScore      float64 `json:"pass_score"`
	MaxScore       float64 `json:"max_score"`
}

type Response struct {
	Item       ItemRef   `json:"item"`
	Answer     string    `json:"answer"`
	Correct    bool      `json:"correct"`
	RecordedAt time.Time `json:"recorded_at"`
}

type Status string

const (
	StatusActive Status = "active"
	StatusPassed Status = "passed"
	StatusFailed Status = "failed"
)

type Result struct {
	Score    float64 `json:"score"`
	MaxScore float64 `json:"max_score"`
	Passed   bool    `json:"passed"`
	Correct  int     `json:"correct"`
	Total    int     `json:"total"`
}

type Attempt struct {
	ID            string     `json:"id"`
	Assessment    ItemRef    `json:"assessment"`
	Status        Status     `json:"status"`
	SelectedItems []ItemRef  `json:"selected_items"`
	Responses     []Response `json:"responses"`
	Result        *Result    `json:"result,omitempty"`
	StartedAt     time.Time  `json:"started_at"`
	SubmittedAt   *time.Time `json:"submitted_at,omitempty"`
}

type Store interface {
	Create(Attempt) error
	Get(string) (Attempt, error)
	Update(Attempt) error
}

type Engine struct {
	Store Store
	Now   func() time.Time
	Rand  io.Reader
}

func (e *Engine) CreateAttempt(def Definition) (Attempt, error) {
	if e == nil || e.Store == nil {
		return Attempt{}, errors.New("assessment store is required")
	}
	if err := validateDefinition(def); err != nil {
		return Attempt{}, err
	}
	count := def.SelectionCount
	pool := append([]Item(nil), def.Items...)
	// Cryptographic Fisher-Yates; selected refs and versions are snapshotted.
	rng := e.Rand
	if rng == nil {
		rng = rand.Reader
	}
	for i := len(pool) - 1; i > 0; i-- {
		j, err := randomIndex(rng, i+1)
		if err != nil {
			return Attempt{}, fmt.Errorf("select assessment items: %w", err)
		}
		pool[i], pool[j] = pool[j], pool[i]
	}
	selected := make([]ItemRef, count)
	for i := 0; i < count; i++ {
		selected[i] = pool[i].Ref
	}
	id, err := randomID(rng)
	if err != nil {
		return Attempt{}, err
	}
	now := e.now()
	a := Attempt{ID: id, Assessment: ItemRef{ID: def.ID, Version: def.Version}, Status: StatusActive, SelectedItems: selected, Responses: []Response{}, StartedAt: now}
	if err := e.Store.Create(a); err != nil {
		return Attempt{}, fmt.Errorf("persist assessment attempt: %w", err)
	}
	return cloneAttempt(a), nil
}

// Submit accepts exactly one response for a selected Item. The item version
// is checked against the attempt snapshot, not against a mutable current bank.
func (e *Engine) Submit(def Definition, attemptID string, ref ItemRef, answer string) (Attempt, error) {
	if e == nil || e.Store == nil {
		return Attempt{}, errors.New("assessment store is required")
	}
	a, err := e.Store.Get(attemptID)
	if err != nil {
		return Attempt{}, err
	}
	if a.Status != StatusActive {
		return Attempt{}, ErrAttemptClosed
	}
	selected := false
	for _, r := range a.SelectedItems {
		if r == ref {
			selected = true
			break
		}
	}
	if !selected {
		return Attempt{}, ErrItemNotSelected
	}
	for _, response := range a.Responses {
		if response.Item == ref {
			return Attempt{}, ErrAlreadyAnswered
		}
	}
	item, ok := findItem(def.Items, ref)
	if !ok {
		return Attempt{}, fmt.Errorf("selected item %s@%s is absent from assessment definition", ref.ID, ref.Version)
	}
	a.Responses = append(a.Responses, Response{Item: ref, Answer: answer, Correct: strings.TrimSpace(answer) == item.AnswerKey, RecordedAt: e.now()})
	if len(a.Responses) == len(a.SelectedItems) {
		result, scoreErr := score(def, a)
		if scoreErr != nil {
			return Attempt{}, scoreErr
		}
		a.Result = &result
		if result.Passed {
			a.Status = StatusPassed
		} else {
			a.Status = StatusFailed
		}
		now := e.now()
		a.SubmittedAt = &now
	}
	if err := e.Store.Update(a); err != nil {
		return Attempt{}, fmt.Errorf("persist assessment response: %w", err)
	}
	return cloneAttempt(a), nil
}

func validateDefinition(d Definition) error {
	if strings.TrimSpace(d.ID) == "" || strings.TrimSpace(d.Version) == "" {
		return errors.New("assessment id and version are required")
	}
	if d.SelectionCount < 1 || d.SelectionCount > len(d.Items) {
		return errors.New("selection_count must be between 1 and item bank size")
	}
	if d.PassRule != "all_required_correct" {
		return fmt.Errorf("unsupported pass rule %q", d.PassRule)
	}
	if d.MaxScore <= 0 || d.PassScore < 0 || d.PassScore > d.MaxScore {
		return errors.New("invalid scoring thresholds")
	}
	seen := map[ItemRef]bool{}
	for _, item := range d.Items {
		if item.Ref.ID == "" || item.Ref.Version == "" || item.AnswerKey == "" {
			return errors.New("every item requires id, version and answer key")
		}
		if seen[item.Ref] {
			return fmt.Errorf("duplicate item ref %s@%s", item.Ref.ID, item.Ref.Version)
		}
		seen[item.Ref] = true
		if item.Weight <= 0 {
			return fmt.Errorf("item %s has no positive scoring weight", item.Ref.ID)
		}
	}
	return nil
}

func score(d Definition, a Attempt) (Result, error) {
	if len(a.Responses) != len(a.SelectedItems) {
		return Result{}, errors.New("cannot score incomplete attempt")
	}
	weights := make(map[ItemRef]float64, len(d.Items))
	for _, it := range d.Items {
		weights[it.Ref] = it.Weight
	}
	var got float64
	correct := 0
	for _, r := range a.Responses {
		if r.Correct {
			got += weights[r.Item]
			correct++
		}
	}
	// The selected sample's maximum is the sum of its own item weights.
	var maximum float64
	for _, r := range a.SelectedItems {
		maximum += weights[r]
	}
	if maximum <= 0 {
		return Result{}, errors.New("selected items have no scoring weight")
	}
	// Scale the selected sample to the assessment's declared max score.
	normalized := got / maximum * d.MaxScore
	passed := correct == len(a.SelectedItems) && normalized >= d.PassScore
	return Result{Score: normalized, MaxScore: d.MaxScore, Passed: passed, Correct: correct, Total: len(a.SelectedItems)}, nil
}

func findItem(items []Item, ref ItemRef) (Item, bool) {
	for _, it := range items {
		if it.Ref == ref {
			return it, true
		}
	}
	return Item{}, false
}
func (e *Engine) now() time.Time {
	if e.Now != nil {
		return e.Now().UTC()
	}
	return time.Now().UTC()
}
func randomIndex(r io.Reader, n int) (int, error) {
	x, err := rand.Int(r, big.NewInt(int64(n)))
	if err != nil {
		return 0, err
	}
	return int(x.Int64()), nil
}
func randomID(r io.Reader) (string, error) {
	b := make([]byte, 16)
	if _, err := io.ReadFull(r, b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}
func cloneAttempt(a Attempt) Attempt {
	b, _ := json.Marshal(a)
	var out Attempt
	_ = json.Unmarshal(b, &out)
	return out
}

// SortedSelectedIDs is a stable presentation helper; it never changes the
// selection order persisted on the Attempt.
func SortedSelectedIDs(a Attempt) []string {
	out := make([]string, 0, len(a.SelectedItems))
	for _, r := range a.SelectedItems {
		out = append(out, r.ID)
	}
	sort.Strings(out)
	return out
}
