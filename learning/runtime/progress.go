package runtime

import (
	"sort"
	"strings"

	"github.com/sisflow/learning-module/learning/coursegraph"
)

type UnitProgressStatus string

const (
	UnitNotStarted UnitProgressStatus = "not_started"
	UnitInProgress UnitProgressStatus = "in_progress"
	UnitCompleted  UnitProgressStatus = "completed"
	UnitIncomplete UnitProgressStatus = "incomplete"
	UnitIncorrect  UnitProgressStatus = "incorrect"
	UnitSkipped    UnitProgressStatus = "skipped"
)

type UnitProgress struct {
	UnitID      string             `json:"unitId"`
	Title       string             `json:"title,omitempty"`
	Status      UnitProgressStatus `json:"status"`
	Visits      int                `json:"visits"`
	Attempts    int                `json:"attempts"`
	Correct     int                `json:"correct"`
	Incorrect   int                `json:"incorrect"`
	LastOutcome string             `json:"lastOutcome,omitempty"`
}

type ProgressDecision struct {
	FromUnitID string `json:"fromUnitId"`
	ToUnitID   string `json:"toUnitId,omitempty"`
	Reason     string `json:"reason"`
}

type ProgressSnapshot struct {
	CurrentUnitID string            `json:"currentUnitId"`
	Completed     int               `json:"completed"`
	Incomplete    int               `json:"incomplete"`
	Incorrect     int               `json:"incorrect"`
	Skipped       int               `json:"skipped"`
	Total         int               `json:"total"`
	CourseTotal   int               `json:"courseTotal"`
	Units         []UnitProgress    `json:"units"`
	LastDecision  *ProgressDecision `json:"lastDecision,omitempty"`
}

// ProgressEngine tracks unit-level learning progress and makes route decisions
// using the transitions already declared by the course JSON. It does not own
// course content or exercise evaluation.
type ProgressEngine struct {
	units        map[string]*UnitProgress
	lastDecision *ProgressDecision
}

func NewProgressEngine() *ProgressEngine {
	return &ProgressEngine{units: make(map[string]*UnitProgress)}
}

func (p *ProgressEngine) ensure(unitID string) *UnitProgress {
	if p.units == nil {
		p.units = make(map[string]*UnitProgress)
	}
	state := p.units[unitID]
	if state == nil {
		state = &UnitProgress{UnitID: unitID, Status: UnitNotStarted}
		p.units[unitID] = state
	}
	return state
}

func (p *ProgressEngine) OnUnitOpened(unitID string) {
	if p == nil || unitID == "" {
		return
	}
	state := p.ensure(unitID)
	if state.Status != UnitCompleted && state.Status != UnitSkipped {
		state.Status = UnitInProgress
	}
	state.Visits++
}

func (p *ProgressEngine) OnAnswer(unitID string, correct bool) {
	if p == nil || unitID == "" {
		return
	}
	state := p.ensure(unitID)
	state.Attempts++
	if correct {
		state.Correct++
		state.LastOutcome = "correct"
	} else {
		state.Incorrect++
		state.LastOutcome = "incorrect"
	}
}

// LastAnswerCorrect reports the latest recorded answer outcome for a unit.
func (p *ProgressEngine) LastAnswerCorrect(unitID string) (bool, bool) {
	if p == nil || unitID == "" || p.units[unitID] == nil {
		return false, false
	}
	switch p.units[unitID].LastOutcome {
	case "correct":
		return true, true
	case "incorrect":
		return false, true
	default:
		return false, false
	}
}

func (p *ProgressEngine) CompleteUnit(unitID string, skipped bool) {
	if p == nil || unitID == "" {
		return
	}
	state := p.ensure(unitID)
	if skipped {
		state.Status = UnitSkipped
		return
	}
	state.Status = UnitCompleted
}

// CompleteExercise derives the terminal exercise status from recorded answer
// evidence. An explicit skip takes precedence over any answers already given.
func (p *ProgressEngine) CompleteExercise(unitID string, skipped bool) {
	if p == nil || unitID == "" {
		return
	}
	state := p.ensure(unitID)
	if skipped {
		state.Status = UnitSkipped
		return
	}
	switch {
	case state.Attempts == 0:
		state.Status = UnitIncomplete
	case state.Correct == 0:
		state.Status = UnitIncorrect
	default:
		state.Status = UnitCompleted
	}
}

// DecideNext resolves the same JSON transition fields used by CourseRuntime,
// while recording why a route was selected for diagnostics and UI feedback.
func (p *ProgressEngine) DecideNext(unit CourseUnit, units []CourseUnit, currentIndex int, ctx CourseActionContext) (string, string) {
	target, reason := "", "course_finished"
	switch {
	case ctx.ForceNext:
		if unit.Next != nil {
			target, reason = *unit.Next, "forced_next"
			break
		}
		if currentIndex+1 < len(units) {
			target, reason = units[currentIndex+1].ID, "forced_next"
		}
	case ctx.LastEvaluationCorrect != nil && *ctx.LastEvaluationCorrect && unit.OnCorrect != nil:
		target, reason = *unit.OnCorrect, "answer_correct"
	case ctx.LastEvaluationCorrect != nil && !*ctx.LastEvaluationCorrect && unit.OnWrong != nil:
		target, reason = *unit.OnWrong, "answer_incorrect"
	case ctx.ExerciseIncomplete && unit.OnIncomplete != nil:
		target, reason = *unit.OnIncomplete, "answer_incomplete"
	case unit.Next != nil:
		target, reason = *unit.Next, "declared_next"
	case currentIndex+1 < len(units):
		target, reason = units[currentIndex+1].ID, "sequential_fallback"
	}
	p.lastDecision = &ProgressDecision{FromUnitID: unit.ID, ToUnitID: target, Reason: reason}
	return target, reason
}

// ProgressRoute is an explicit result of resolving a canonical graph transition.
// A terminal route is distinct from a missing route: the latter is an error,
// never an implicit course completion.
type ProgressRoute struct {
	TargetUnitID string
	Terminal     bool
	Found        bool
	Reason       string
}

// ResolveNextWithGraph resolves navigation from the canonical Transition Graph.
// When a graph is present it is authoritative: no legacy or sequential fallback
// is used if a matching transition is absent.
func (p *ProgressEngine) ResolveNextWithGraph(unit CourseUnit, ctx CourseActionContext, graph *coursegraph.Graph) ProgressRoute {
	record := func(route ProgressRoute) ProgressRoute {
		if p != nil {
			p.lastDecision = &ProgressDecision{FromUnitID: unit.ID, ToUnitID: route.TargetUnitID, Reason: route.Reason}
		}
		return route
	}
	if graph == nil {
		return record(ProgressRoute{Reason: "transition_graph:missing"})
	}
	nodeByUnit := make(map[string]string, len(graph.Nodes))
	nodes := make(map[string]coursegraph.Node, len(graph.Nodes))
	for _, node := range graph.Nodes {
		nodes[node.ID] = node
		if node.Kind == coursegraph.NodeKindUnit {
			nodeByUnit[node.UnitRef] = node.ID
		}
	}
	from := nodeByUnit[unit.ID]
	if from == "" {
		return record(ProgressRoute{Reason: "transition_graph:unit_not_in_graph:" + unit.ID})
	}
	actions := []string{"continue", "complete_course"}
	switch {
	case ctx.Skipped:
		actions = []string{"skip"}
	case !ctx.ForceNext && (ctx.LastEvaluationCorrect != nil || ctx.ExerciseIncomplete):
		actions = []string{"submit"}
	}
	var outcome coursegraph.EvaluationOutcome
	switch {
	case ctx.ExerciseIncomplete:
		outcome = coursegraph.OutcomeIncomplete
	case ctx.LastEvaluationCorrect != nil && *ctx.LastEvaluationCorrect:
		outcome = coursegraph.OutcomeCorrect
	case ctx.LastEvaluationCorrect != nil:
		outcome = coursegraph.OutcomeIncorrect
	}
	var targetNode, selectedAction string
	for _, action := range actions {
		for _, tr := range graph.Transitions {
			if tr.From != from || tr.Action != action {
				continue
			}
			if tr.Condition.Type == coursegraph.ConditionAlways || (tr.Condition.Type == coursegraph.ConditionEvaluation && tr.Condition.Outcome == outcome) {
				targetNode, selectedAction = tr.To, action
				break
			}
		}
		if targetNode != "" {
			break
		}
	}
	if targetNode == "" {
		return record(ProgressRoute{Reason: "transition_graph:no_matching_transition:" + strings.Join(actions, ",")})
	}
	node, ok := nodes[targetNode]
	if !ok {
		return record(ProgressRoute{Reason: "transition_graph:unknown_target:" + targetNode})
	}
	if node.Kind == coursegraph.NodeKindUnit {
		return record(ProgressRoute{TargetUnitID: node.UnitRef, Found: true, Reason: "transition_graph:" + selectedAction})
	}
	if node.Kind == coursegraph.NodeKindTerminal {
		return record(ProgressRoute{Terminal: true, Found: true, Reason: "transition_graph:terminal:" + string(node.TerminalState)})
	}
	return record(ProgressRoute{Reason: "transition_graph:invalid_target_kind:" + targetNode})
}

// DecideNextWithGraph is retained as a compatibility helper for callers that
// only need a unit target and diagnostic reason. Runtime navigation uses
// ResolveNextWithGraph so a terminal transition cannot be confused with a
// missing transition.
func (p *ProgressEngine) DecideNextWithGraph(unit CourseUnit, units []CourseUnit, currentIndex int, ctx CourseActionContext, graph *coursegraph.Graph) (string, string) {
	if graph == nil {
		return p.DecideNext(unit, units, currentIndex, ctx)
	}
	route := p.ResolveNextWithGraph(unit, ctx, graph)
	if p != nil {
		p.lastDecision = &ProgressDecision{FromUnitID: unit.ID, ToUnitID: route.TargetUnitID, Reason: route.Reason}
	}
	return route.TargetUnitID, route.Reason
}

func (p *ProgressEngine) Snapshot(currentUnitID string, units []CourseUnit) ProgressSnapshot {
	return p.SnapshotWithFinished(currentUnitID, units, false)
}

// SnapshotWithFinished excludes conditional units that were never entered from
// the denominator after the route has finished. During an active session the
// denominator remains the full course size, so unfinished required work stays
// visible. Unvisited units remain in Units with not_started status for audit.
func (p *ProgressEngine) SnapshotWithFinished(currentUnitID string, units []CourseUnit, finished bool) ProgressSnapshot {
	snapshot := ProgressSnapshot{CurrentUnitID: currentUnitID, CourseTotal: len(units), Units: make([]UnitProgress, 0, len(units))}
	if !finished {
		snapshot.Total = len(units)
	}
	for _, unit := range units {
		state := p.ensure(unit.ID)
		copyState := *state
		copyState.Title = unit.Title
		snapshot.Units = append(snapshot.Units, copyState)
		if finished && state.Visits > 0 {
			snapshot.Total++
		}
		switch state.Status {
		case UnitCompleted:
			snapshot.Completed++
		case UnitIncomplete:
			snapshot.Incomplete++
		case UnitIncorrect:
			snapshot.Incorrect++
		case UnitSkipped:
			snapshot.Skipped++
		}
	}
	if p.lastDecision != nil {
		decision := *p.lastDecision
		snapshot.LastDecision = &decision
	}
	sort.SliceStable(snapshot.Units, func(i, j int) bool {
		return unitIndex(units, snapshot.Units[i].UnitID) < unitIndex(units, snapshot.Units[j].UnitID)
	})
	return snapshot
}

func unitIndex(units []CourseUnit, id string) int {
	for i := range units {
		if units[i].ID == id {
			return i
		}
	}
	return len(units)
}

func (p *ProgressEngine) Reset() {
	if p == nil {
		return
	}
	p.units = make(map[string]*UnitProgress)
	p.lastDecision = nil
}
