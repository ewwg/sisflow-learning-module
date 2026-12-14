// Package contentproduction validates canonical SisFlow course-production specifications.
package contentproduction

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/sisflow/learning-module/learning/coursegraph"
)

type Spec struct {
	Meta             Metadata             `json:"_meta"`
	Course           Course               `json:"course"`
	Domain           Domain               `json:"domain"`
	LearningMap      LearningMap          `json:"learning_map"`
	Curriculum       Curriculum           `json:"curriculum"`
	Contexts         []EducationalContext `json:"educational_contexts"`
	Lessons          []Lesson             `json:"lessons"`
	ExerciseBank     []Exercise           `json:"exercise_bank"`
	MediaAssignments []MediaAssignment    `json:"media_assignments,omitempty"`
	Assembly         Assembly             `json:"assembly"`
}
type Metadata struct {
	SchemaVersion string `json:"schema_version"`
	Status        string `json:"status"`
}
type Course struct {
	ID       string `json:"id"`
	Version  string `json:"version"`
	Title    string `json:"title"`
	Language string `json:"language"`
}
type Domain struct {
	ID       string   `json:"id"`
	Title    string   `json:"title"`
	Purpose  string   `json:"purpose"`
	Included []string `json:"included"`
	Excluded []string `json:"excluded"`
}
type LearningMap struct {
	Sections  []Section  `json:"sections"`
	Relations []Relation `json:"relations,omitempty"`
}
type Section struct {
	ID     string  `json:"id"`
	Title  string  `json:"title"`
	Skills []Skill `json:"skills"`
}
type Skill struct {
	ID            string   `json:"id"`
	CanonicalCode string   `json:"canonical_code,omitempty"`
	Title         string   `json:"title"`
	Goal          string   `json:"goal"`
	Concepts      []string `json:"concepts"`
	Operations    []string `json:"operations"`
	Evidence      []string `json:"evidence"`
	Prerequisites []string `json:"prerequisites,omitempty"`
}
type Relation struct {
	From string `json:"from"`
	To   string `json:"to"`
	Type string `json:"type"`
}
type Curriculum struct {
	Modules []Module `json:"modules"`
}
type Module struct {
	ID            string   `json:"id"`
	CanonicalCode string   `json:"canonical_code,omitempty"`
	Title         string   `json:"title"`
	Purpose       string   `json:"purpose"`
	Skills        []string `json:"skills"`
	Topics        []Topic  `json:"topics"`
}
type Topic struct {
	ID            string `json:"id"`
	CanonicalCode string `json:"canonical_code,omitempty"`
	Title         string `json:"title"`
	Context       string `json:"educational_context"`
}
type EducationalContext struct {
	ID                string           `json:"id"`
	Section           string           `json:"section"`
	Skill             string           `json:"skill"`
	StudiedConcepts   []string         `json:"studied_concepts"`
	Distinctions      []Distinction    `json:"distinctions"`
	FeaturesRules     []string         `json:"features_rules"`
	OperationsAllowed []string         `json:"operations_allowed"`
	LearningGoal      string           `json:"learning_goal"`
	Difficulty        DifficultyPolicy `json:"difficulty_policy"`
}
type Distinction struct {
	ID               string   `json:"id"`
	Basis            string   `json:"basis"`
	RequiredEvidence []string `json:"required_evidence"`
}
type DifficultyPolicy struct {
	InitialLevel          string `json:"initial_level"`
	HintPolicy            string `json:"hint_policy"`
	UnknownEvidencePolicy string `json:"unknown_evidence_policy"`
}
type Lesson struct {
	ID        string     `json:"id"`
	Title     string     `json:"title"`
	Context   string     `json:"educational_context"`
	Materials []Material `json:"materials"`
}
type Material struct {
	ID                string   `json:"id"`
	Type              string   `json:"type"`
	Stage             string   `json:"stage,omitempty"`
	LearningOperation string   `json:"learning_operation,omitempty"`
	Body              string   `json:"body"`
	KeyPoints         []string `json:"key_points,omitempty"`
	Steps             []string `json:"steps,omitempty"`
	Examples          []string `json:"examples,omitempty"`
	Counterexamples   []string `json:"counterexamples,omitempty"`
	CheckQuestion     string   `json:"check_question,omitempty"`
	ExpectedResponse  string   `json:"expected_response,omitempty"`
}
type Exercise struct {
	ID               string           `json:"id"`
	Learning         *LearningBinding `json:"learning,omitempty"`
	Topic            string           `json:"topic,omitempty"`
	Context          string           `json:"educational_context"`
	Skill            string           `json:"skill"`
	Operation        string           `json:"operation"`
	InteractionType  string           `json:"interaction_type"`
	Prompt           string           `json:"prompt"`
	MediaRefs        []string         `json:"media_refs,omitempty"`
	InteractionData  map[string]any   `json:"interaction_data,omitempty"`
	Options          []Option         `json:"options,omitempty"`
	AnswerKey        map[string]any   `json:"answer_key"`
	RequiredEvidence []string         `json:"required_evidence"`
	Feedback         Feedback         `json:"feedback"`
	Quality          ExerciseQuality  `json:"quality,omitempty"`
}

type LearningBinding struct {
	ConceptID      string `json:"concept_id"`
	EvidenceID     string `json:"evidence_id"`
	VariantID      string `json:"variant_id"`
	TargetLevel    int    `json:"target_level"`
	MechanicID     string `json:"mechanic_id"`
	EvaluationMode string `json:"evaluation_mode"`
}

type ExerciseQuality struct {
	Difficulty           string            `json:"difficulty,omitempty"`
	VariantGroup         string            `json:"variant_group,omitempty"`
	DiagnosticTarget     string            `json:"diagnostic_target,omitempty"`
	Hint                 string            `json:"hint,omitempty"`
	Rationale            string            `json:"rationale,omitempty"`
	DistractorRationales map[string]string `json:"distractor_rationales,omitempty"`
}
type Option struct {
	ID    string `json:"id"`
	Label string `json:"label"`
}
type Feedback struct {
	Correct   string `json:"correct"`
	Incorrect string `json:"incorrect"`
}
type MediaAssignment struct {
	ID               string   `json:"id"`
	AssetRef         string   `json:"asset_ref,omitempty"`
	TargetRef        string   `json:"target_ref"`
	Role             string   `json:"role"`
	Purpose          string   `json:"purpose,omitempty"`
	RequiredEvidence []string `json:"required_evidence,omitempty"`
	TagsAll          []string `json:"tags_all,omitempty"`
	TagsAny          []string `json:"tags_any,omitempty"`
	TagsLikeAny      []string `json:"tags_like_any,omitempty"`
	ScoreBy          string   `json:"score_by,omitempty"`
	TTL              string   `json:"ttl,omitempty"`
	Strict           bool     `json:"strict,omitempty"`
}
type Assembly struct {
	Template        string             `json:"template"`
	Entry           string             `json:"entry"`
	UnitGraph       []GraphUnit        `json:"unit_graph"`
	TransitionGraph *coursegraph.Graph `json:"transition_graph,omitempty"`
}
type GraphUnit struct {
	ID           string `json:"id"`
	Type         string `json:"type"`
	Next         string `json:"next,omitempty"`
	OnCorrect    string `json:"on_correct,omitempty"`
	OnWrong      string `json:"on_wrong,omitempty"`
	OnIncomplete string `json:"on_incomplete,omitempty"`
}

var operations = set("recognize", "differentiate", "identify_features", "compare", "classify", "explain", "describe", "transfer")
var interactions = set("single_choice", "image_choice", "text_input", "multi_choice", "matching", "hotspot", "ordering", "true_false")

func set(v ...string) map[string]bool {
	m := map[string]bool{}
	for _, s := range v {
		m[s] = true
	}
	return m
}
func nonblank(s string) bool { return strings.TrimSpace(s) != "" }
func addID(m map[string]bool, id, path string, errs *[]string) {
	if !nonblank(id) {
		*errs = append(*errs, path+": id is required")
		return
	}
	if m[id] {
		*errs = append(*errs, path+": duplicate id "+id)
	}
	m[id] = true
}
func ref(ok bool, path, value string, errs *[]string) {
	if !ok {
		*errs = append(*errs, fmt.Sprintf("%s: unresolved reference %q", path, value))
	}
}

// Validate checks structural completeness and all cross-artifact references.
func (s Spec) Validate() []string {
	var e []string
	required := map[string]string{"_meta.schema_version": s.Meta.SchemaVersion, "course.id": s.Course.ID, "course.version": s.Course.Version, "course.title": s.Course.Title, "domain.id": s.Domain.ID, "domain.title": s.Domain.Title, "domain.purpose": s.Domain.Purpose, "assembly.template": s.Assembly.Template, "assembly.entry": s.Assembly.Entry}
	for p, v := range required {
		if !nonblank(v) {
			e = append(e, p+": required")
		}
	}
	if len(s.LearningMap.Sections) == 0 {
		e = append(e, "learning_map.sections: at least one section required")
	}
	sections, skills, contexts, lessons, materials, exercises, units := map[string]bool{}, map[string]bool{}, map[string]bool{}, map[string]bool{}, map[string]bool{}, map[string]bool{}, map[string]bool{}
	skillOps := map[string]map[string]bool{}
	skillConcepts, skillEvidence := map[string]map[string]bool{}, map[string]map[string]bool{}
	skillSection := map[string]string{}
	canonicalSkills := map[string]bool{}
	canonicalModules := map[string]bool{}
	canonicalTopics := map[string]bool{}
	topicContext := map[string]string{}
	topicModule := map[string]string{}
	topicCanonical := map[string]string{}
	topicCountByContext := map[string]int{}
	contextSkill := map[string]string{}
	contextOps := map[string]map[string]bool{}
	contextEvidence := map[string]map[string]bool{}
	contextLessons := map[string]int{}
	contextExercises := map[string]map[string]bool{}
	skillContexts, skillLessons, skillExercises := map[string]int{}, map[string]int{}, map[string]int{}
	skillModules, contextTopics := map[string]int{}, map[string]int{}
	for i, x := range s.LearningMap.Sections {
		p := fmt.Sprintf("learning_map.sections[%d]", i)
		addID(sections, x.ID, p, &e)
		if !nonblank(x.Title) {
			e = append(e, p+".title: required")
		}
		for j, k := range x.Skills {
			q := fmt.Sprintf("%s.skills[%d]", p, j)
			addID(skills, k.ID, q, &e)
			if !nonblank(k.Title) || !nonblank(k.Goal) {
				e = append(e, q+": title and goal required")
			}
			skillOps[k.ID] = set(k.Operations...)
			skillConcepts[k.ID] = set(k.Concepts...)
			skillEvidence[k.ID] = set(k.Evidence...)
			skillSection[k.ID] = x.ID
			if k.CanonicalCode != "" {
				if canonicalSkills[k.CanonicalCode] {
					e = append(e, q+": duplicate canonical_code "+k.CanonicalCode)
				}
				canonicalSkills[k.CanonicalCode] = true
			}
			if len(k.Operations) == 0 || len(k.Evidence) == 0 {
				e = append(e, q+": operations and evidence required")
			}
			for _, op := range k.Operations {
				if !operations[op] {
					e = append(e, q+": unsupported operation "+op)
				}
			}
		}
	}
	for i, c := range s.Contexts {
		p := fmt.Sprintf("educational_contexts[%d]", i)
		addID(contexts, c.ID, p, &e)
		ref(sections[c.Section], p+".section", c.Section, &e)
		ref(skills[c.Skill], p+".skill", c.Skill, &e)
		contextSkill[c.ID] = c.Skill
		contextOps[c.ID] = set(c.OperationsAllowed...)
		contextExercises[c.ID] = map[string]bool{}
		contextEvidence[c.ID] = map[string]bool{}
		if skills[c.Skill] {
			skillContexts[c.Skill]++
			if skillSection[c.Skill] != c.Section {
				e = append(e, p+": section does not own referenced skill")
			}
		}
		for _, concept := range c.StudiedConcepts {
			if !skillConcepts[c.Skill][concept] {
				e = append(e, p+": studied concept is not declared by skill: "+concept)
			}
		}
		for _, d := range c.Distinctions {
			for _, ev := range d.RequiredEvidence {
				if !skillEvidence[c.Skill][ev] {
					e = append(e, p+".distinctions."+d.ID+": evidence is not declared by skill: "+ev)
				}
				contextEvidence[c.ID][ev] = true
			}
		}
		if !nonblank(c.LearningGoal) || len(c.OperationsAllowed) == 0 {
			e = append(e, p+": learning_goal and operations_allowed required")
		}
		for _, op := range c.OperationsAllowed {
			if !operations[op] {
				e = append(e, p+": unsupported operation "+op)
			}
			if !skillOps[c.Skill][op] {
				e = append(e, p+": operation not declared by skill: "+op)
			}
		}
		for j, d := range c.Distinctions {
			if !nonblank(d.ID) || !nonblank(d.Basis) || len(d.RequiredEvidence) == 0 {
				e = append(e, fmt.Sprintf("%s.distinctions[%d]: id, basis and required_evidence required", p, j))
			}
		}
	}
	for i, m := range s.Curriculum.Modules {
		p := fmt.Sprintf("curriculum.modules[%d]", i)
		if !nonblank(m.ID) || !nonblank(m.Title) || !nonblank(m.Purpose) {
			e = append(e, p+": id, title and purpose required")
		}
		for j, k := range m.Skills {
			ref(skills[k], fmt.Sprintf("%s.skills[%d]", p, j), k, &e)
			if skills[k] {
				skillModules[k]++
			}
		}
		if m.CanonicalCode != "" {
			if canonicalModules[m.CanonicalCode] {
				e = append(e, p+": duplicate canonical_code "+m.CanonicalCode)
			}
			canonicalModules[m.CanonicalCode] = true
		}
		for j, t := range m.Topics {
			q := fmt.Sprintf("%s.topics[%d]", p, j)
			if !nonblank(t.ID) || !nonblank(t.Title) {
				e = append(e, q+": id and title required")
			}
			topicContext[t.ID] = t.Context
			topicCountByContext[t.Context]++
			topicModule[t.ID] = m.ID
			topicCanonical[t.ID] = t.CanonicalCode
			if t.CanonicalCode != "" {
				if canonicalTopics[t.CanonicalCode] {
					e = append(e, q+": duplicate canonical_code "+t.CanonicalCode)
				}
				canonicalTopics[t.CanonicalCode] = true
			}
			ref(contexts[t.Context], q+".educational_context", t.Context, &e)
			if contexts[t.Context] {
				contextTopics[t.Context]++
			}
			if contexts[t.Context] && contextSkill[t.Context] != "" && !containsString(m.Skills, contextSkill[t.Context]) {
				e = append(e, q+": topic context skill is not included in module skills")
			}
		}
	}
	for i, l := range s.Lessons {
		p := fmt.Sprintf("lessons[%d]", i)
		addID(lessons, l.ID, p, &e)
		ref(contexts[l.Context], p+".educational_context", l.Context, &e)
		if contexts[l.Context] {
			contextLessons[l.Context]++
			skillLessons[contextSkill[l.Context]]++
		}
		if !nonblank(l.Title) || len(l.Materials) == 0 {
			e = append(e, p+": title and at least one material required")
		}
		stages := map[string]bool{}
		for j, m := range l.Materials {
			q := fmt.Sprintf("%s.materials[%d]", p, j)
			addID(materials, m.ID, q, &e)
			if !nonblank(m.Type) || !nonblank(m.Body) {
				e = append(e, q+": type and body required")
			}
			if m.Stage != "" {
				allowed := set("explanation", "example", "counterexample", "feature_analysis", "application", "self_check", "summary")
				if !allowed[m.Stage] {
					e = append(e, q+": unsupported stage "+m.Stage)
				}
				stages[m.Stage] = true
			}
			if m.Stage == "example" && len(m.Examples) == 0 {
				e = append(e, q+": example stage requires examples")
			}
			if m.Stage == "counterexample" && len(m.Counterexamples) == 0 {
				e = append(e, q+": counterexample stage requires counterexamples")
			}
			if m.Stage == "feature_analysis" && len(m.KeyPoints) == 0 {
				e = append(e, q+": feature_analysis stage requires key_points")
			}
			if m.Stage == "application" && len(m.Steps) == 0 {
				e = append(e, q+": application stage requires steps")
			}
			if m.Stage == "self_check" && (!nonblank(m.CheckQuestion) || !nonblank(m.ExpectedResponse)) {
				e = append(e, q+": self_check requires check_question and expected_response")
			}
		}
		// Enforce the complete learning sequence only for lessons that opt into staged authoring.
		if len(stages) > 0 {
			for _, stage := range []string{"explanation", "example", "counterexample", "feature_analysis", "application", "self_check", "summary"} {
				if !stages[stage] {
					e = append(e, p+": staged lesson is missing stage "+stage)
				}
			}
		}
	}
	for i, x := range s.ExerciseBank {
		p := fmt.Sprintf("exercise_bank[%d]", i)
		addID(exercises, x.ID, p, &e)
		ref(contexts[x.Context], p+".educational_context", x.Context, &e)
		ref(skills[x.Skill], p+".skill", x.Skill, &e)
		if x.Topic != "" {
			ref(topicContext[x.Topic] != "", p+".topic", x.Topic, &e)
			if topicContext[x.Topic] != "" && topicContext[x.Topic] != x.Context {
				e = append(e, p+": topic educational context does not match exercise context")
			}
		}
		var selectedTopic string
		if x.Topic != "" {
			selectedTopic = x.Topic
		} else if topicCountByContext[x.Context] == 1 {
			for topicID, contextID := range topicContext {
				if contextID == x.Context {
					selectedTopic = topicID
					break
				}
			}
		}
		var module *Module
		if selectedTopic != "" {
			moduleID := topicModule[selectedTopic]
			for mi := range s.Curriculum.Modules {
				if s.Curriculum.Modules[mi].ID == moduleID {
					module = &s.Curriculum.Modules[mi]
					break
				}
			}
		}
		var skill *Skill
		for si := range s.LearningMap.Sections {
			for ki := range s.LearningMap.Sections[si].Skills {
				if s.LearningMap.Sections[si].Skills[ki].ID == x.Skill {
					skill = &s.LearningMap.Sections[si].Skills[ki]
				}
			}
		}
		canonicalConfigured := skill != nil && skill.CanonicalCode != ""
		if module != nil && module.CanonicalCode != "" {
			canonicalConfigured = true
		}
		if selectedTopic != "" && topicCanonical[selectedTopic] != "" {
			canonicalConfigured = true
		}
		if selectedTopic == "" {
			for _, candidateModule := range s.Curriculum.Modules {
				for _, candidateTopic := range candidateModule.Topics {
					if candidateTopic.Context == x.Context && (candidateModule.CanonicalCode != "" || candidateTopic.CanonicalCode != "") {
						canonicalConfigured = true
					}
				}
			}
		}
		if x.Topic == "" && topicCountByContext[x.Context] > 1 && canonicalConfigured {
			e = append(e, p+": topic is required when a canonical skill is used by multiple curriculum topics")
		}
		if canonicalConfigured && (module == nil || skill == nil || module.CanonicalCode == "" || topicCanonical[selectedTopic] == "" || skill.CanonicalCode == "") {
			e = append(e, p+": canonical module, topic and skill codes must be configured together and the exercise topic must resolve")
		}
		if contexts[x.Context] && contextSkill[x.Context] != x.Skill {
			e = append(e, p+": exercise skill does not match educational context skill")
		}
		if contexts[x.Context] {
			contextExercises[x.Context][x.Operation] = true
			skillExercises[x.Skill]++
		}
		if !operations[x.Operation] || !skillOps[x.Skill][x.Operation] {
			e = append(e, p+": operation is unsupported or not declared by skill")
		}
		if !interactions[x.InteractionType] {
			e = append(e, p+": unsupported interaction_type "+x.InteractionType)
		}
		for key := range x.InteractionData {
			switch key {
			case "mode", "basis", "case_sensitive", "hotspots", "highlight":
			default:
				e = append(e, p+": unsupported interaction_data key "+key)
			}
		}
		if v, ok := x.InteractionData["mode"]; ok {
			mode, valid := v.(string)
			if !valid || (mode != "identify" && mode != "locate" && mode != "locate_multi") {
				e = append(e, p+": interaction_data.mode must be identify, locate or locate_multi")
			}
		}
		if _, ok := x.InteractionData["hotspots"]; ok && x.InteractionType != "hotspot" {
			e = append(e, p+": hotspots interaction_data requires interaction_type hotspot")
		}
		for _, ev := range x.RequiredEvidence {
			if !skillEvidence[x.Skill][ev] {
				e = append(e, p+": required evidence is not declared by skill: "+ev)
			}
			if contexts[x.Context] && len(contextEvidence[x.Context]) > 0 && !contextEvidence[x.Context][ev] {
				e = append(e, p+": required evidence is not covered by a context distinction: "+ev)
			}
		}
		if !nonblank(x.Prompt) || len(x.AnswerKey) == 0 || len(x.RequiredEvidence) == 0 {
			e = append(e, p+": prompt, answer_key and required_evidence required")
		}
		if x.Learning != nil {
			b := x.Learning
			if !nonblank(b.ConceptID) || !nonblank(b.EvidenceID) || !nonblank(b.VariantID) || b.TargetLevel < 1 || b.TargetLevel > 5 || !nonblank(b.MechanicID) {
				e = append(e, p+".learning: concept_id, evidence_id, variant_id, target_level (1..5), and mechanic_id are required")
			}
			if b.EvaluationMode != "backend" && b.EvaluationMode != "client" && b.EvaluationMode != "hybrid" {
				e = append(e, p+".learning: evaluation_mode must be backend, client, or hybrid")
			}
		}
		if x.InteractionType == "single_choice" || x.InteractionType == "image_choice" || x.InteractionType == "multi_choice" {
			opts := set()
			found := false
			for _, o := range x.Options {
				if !nonblank(o.ID) || !nonblank(o.Label) || opts[o.ID] {
					e = append(e, p+": invalid or duplicate option")
				}
				opts[o.ID] = true
			}
			if len(x.Options) < 2 {
				e = append(e, p+": at least two options required")
			}
			if a, ok := x.AnswerKey["correct_option"].(string); ok {
				found = opts[a]
			}
			if !found {
				e = append(e, p+": answer_key.correct_option must reference an option")
			}
		}
		if !nonblank(x.Feedback.Correct) || !nonblank(x.Feedback.Incorrect) {
			e = append(e, p+": correct and incorrect feedback required")
		}
		if x.Quality.Difficulty != "" || x.Quality.VariantGroup != "" || x.Quality.DiagnosticTarget != "" || x.Quality.Hint != "" || x.Quality.Rationale != "" || len(x.Quality.DistractorRationales) > 0 {
			if !set("introductory", "basic", "intermediate", "advanced")[x.Quality.Difficulty] {
				e = append(e, p+": quality.difficulty must be introductory, basic, intermediate or advanced")
			}
			if !nonblank(x.Quality.DiagnosticTarget) || !nonblank(x.Quality.Hint) || !nonblank(x.Quality.Rationale) {
				e = append(e, p+": quality requires diagnostic_target, hint and rationale")
			}
			if x.Quality.VariantGroup == "" {
				e = append(e, p+": quality.variant_group is required")
			}
			if x.InteractionType == "single_choice" || x.InteractionType == "image_choice" || x.InteractionType == "multi_choice" {
				for _, o := range x.Options {
					if o.ID != x.AnswerKey["correct_option"] && !nonblank(x.Quality.DistractorRationales[o.ID]) {
						e = append(e, p+": missing quality.distractor_rationales for option "+o.ID)
					}
				}
			}
		}
	}
	for i, u := range s.Assembly.UnitGraph {
		p := fmt.Sprintf("assembly.unit_graph[%d]", i)
		addID(units, u.ID, p, &e)
	}
	ref(units[s.Assembly.Entry], "assembly.entry", s.Assembly.Entry, &e)
	for i, u := range s.Assembly.UnitGraph {
		p := fmt.Sprintf("assembly.unit_graph[%d]", i)
		for n, v := range map[string]string{"next": u.Next, "on_correct": u.OnCorrect, "on_wrong": u.OnWrong, "on_incomplete": u.OnIncomplete} {
			if v != "" {
				ref(units[v], p+"."+n, v, &e)
			}
		}
	}
	if g := s.Assembly.TransitionGraph; g != nil {
		for i, unit := range s.Assembly.UnitGraph {
			if unit.Next != "" || unit.OnCorrect != "" || unit.OnWrong != "" || unit.OnIncomplete != "" {
				e = append(e, fmt.Sprintf("assembly.unit_graph[%d]: legacy transition fields must be empty when assembly.transition_graph is present", i))
			}
		}
		for _, graphErr := range g.Validate() {
			e = append(e, "assembly.transition_graph."+graphErr)
		}
		graphUnitRefs := map[string]bool{}
		for _, node := range g.Nodes {
			if node.Kind != coursegraph.NodeKindUnit || node.UnitRef == "" {
				continue
			}
			if !units[node.UnitRef] {
				e = append(e, "assembly.transition_graph.nodes."+node.ID+".unit_ref: unresolved assembly.unit_graph reference "+node.UnitRef)
			}
			graphUnitRefs[node.UnitRef] = true
		}
		for id := range units {
			if !graphUnitRefs[id] {
				e = append(e, "assembly.transition_graph: missing unit node for assembly.unit_graph unit "+id)
			}
		}
		if entry, ok := graphUnitRefs[s.Assembly.Entry]; !ok || !entry {
			e = append(e, "assembly.transition_graph.entry: entry unit must reference assembly.entry")
		}
	}
	// Production-quality checks: every declared skill must be taught and assessed,
	// and every operation in an educational context must have an exercise.
	for _, section := range s.LearningMap.Sections {
		for _, skill := range section.Skills {
			if skillModules[skill.ID] == 0 {
				e = append(e, "learning_map.skill "+skill.ID+": not assigned to any curriculum module")
			}
			if skillContexts[skill.ID] == 0 {
				e = append(e, "learning_map.skill "+skill.ID+": no educational context")
			}
			if skillLessons[skill.ID] == 0 {
				e = append(e, "learning_map.skill "+skill.ID+": no lesson")
			}
			if skillExercises[skill.ID] == 0 {
				e = append(e, "learning_map.skill "+skill.ID+": no assessment exercise")
			}
		}
	}
	for id, ops := range contextOps {
		if contextTopics[id] == 0 {
			e = append(e, "educational_context "+id+": not represented by a curriculum topic")
		}
		if contextLessons[id] == 0 {
			e = append(e, "educational_context "+id+": no lesson")
		}
		for op := range ops {
			if !contextExercises[id][op] {
				e = append(e, "educational_context "+id+": no exercise covers operation "+op)
			}
		}
	}
	mediaIDs := map[string]bool{}
	materialSkill := map[string]string{}
	for _, l := range s.Lessons {
		if skill := contextSkill[l.Context]; skill != "" {
			for _, m := range l.Materials {
				materialSkill[m.ID] = skill
			}
		}
	}
	exerciseByID := map[string]Exercise{}
	for _, x := range s.ExerciseBank {
		exerciseByID[x.ID] = x
	}
	for i, m := range s.MediaAssignments {
		p := fmt.Sprintf("media_assignments[%d]", i)
		if !nonblank(m.ID) || !nonblank(m.TargetRef) || !nonblank(m.Role) {
			e = append(e, p+": id, target_ref and role required")
		}
		if mediaIDs[m.ID] {
			e = append(e, p+": duplicate id "+m.ID)
		}
		mediaIDs[m.ID] = true
		isMaterial, isExercise := materials[m.TargetRef], exercises[m.TargetRef]
		if !isMaterial && !isExercise {
			e = append(e, p+": target_ref must reference a material or exercise")
		}
		if m.Role != "lesson" && m.Role != "exercise" {
			e = append(e, p+": role must be lesson or exercise (the runtime PhotoQuery contract)")
		} else if (isMaterial && m.Role != "lesson") || (isExercise && m.Role != "exercise") {
			e = append(e, p+": role does not match target_ref type")
		}
		if m.Purpose != "" && !set("illustration", "example", "counterexample", "comparison", "detail", "reference")[m.Purpose] {
			e = append(e, p+": unsupported purpose "+m.Purpose)
		}
		if !nonblank(m.AssetRef) && len(m.TagsAll)+len(m.TagsAny)+len(m.TagsLikeAny) == 0 {
			e = append(e, p+": at least one selector is required: asset_ref, tags_all, tags_any or tags_like_any")
		}
		for groupIndex, group := range [][]string{m.TagsAll, m.TagsAny, m.TagsLikeAny} {
			for _, tag := range group {
				if !validMediaTag(tag) {
					e = append(e, p+": invalid media tag "+fmt.Sprintf("%q", tag))
				}
				if groupIndex == 2 && !strings.Contains(tag, "%") {
					e = append(e, p+": tags_like_any entries must contain a % wildcard: "+fmt.Sprintf("%q", tag))
				}
			}
		}
		if m.ScoreBy != "" && m.ScoreBy != "person" && m.ScoreBy != "garment" {
			e = append(e, p+": score_by must be person or garment")
		}
		if m.TTL != "" {
			d, err := time.ParseDuration(m.TTL)
			if err != nil || d <= 0 {
				e = append(e, p+": ttl must be a positive Go duration, for example 15m or 1h")
			}
		}
		if isMaterial {
			for _, ev := range m.RequiredEvidence {
				if !skillEvidence[materialSkill[m.TargetRef]][ev] {
					e = append(e, p+": required_evidence is not declared by the target material skill: "+ev)
				}
				if ctx := materialContext(s.Lessons, m.TargetRef); ctx != "" && len(contextEvidence[ctx]) > 0 && !contextEvidence[ctx][ev] {
					e = append(e, p+": required_evidence is not covered by the target material context: "+ev)
				}
			}
		}
		if x, ok := exerciseByID[m.TargetRef]; ok {
			for _, ev := range m.RequiredEvidence {
				if !containsString(x.RequiredEvidence, ev) {
					e = append(e, p+": required_evidence is not required by target exercise: "+ev)
				}
			}
		}
	}
	return e
}

func containsString(values []string, target string) bool {
	for _, v := range values {
		if v == target {
			return true
		}
	}
	return false
}

func Load(path string) (Spec, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return Spec{}, err
	}
	var s Spec
	err = json.Unmarshal(b, &s)
	return s, err
}
func (s Spec) ValidateError() error {
	e := s.Validate()
	if len(e) == 0 {
		return nil
	}
	return fmt.Errorf("production spec invalid:\n - %s", strings.Join(e, "\n - "))
}

func validMediaTag(tag string) bool {
	if !nonblank(tag) {
		return false
	}
	prefixes := []string{"type:", "cat:", "main_cat:", "subtype:", "color:", "color_temp:", "color_depth:", "color_sat:", "material:", "finish:", "smoothness:", "transparency:", "silhouette:", "shape:", "fit:", "length:", "neckline:", "sleeves:", "waist_design:", "hem:", "collar:", "scene:", "style:", "form:", "mat:", "fin:", "sil:", "len:"}
	for _, prefix := range prefixes {
		if strings.HasPrefix(tag, prefix) {
			return true
		}
	}
	return false
}

func materialContext(lessons []Lesson, materialID string) string {
	for _, lesson := range lessons {
		for _, material := range lesson.Materials {
			if material.ID == materialID {
				return lesson.Context
			}
		}
	}
	return ""
}

func SkillIDsForSection(learningMap LearningMap, sectionID string) []string {
	for _, section := range learningMap.Sections {
		if section.ID != sectionID {
			continue
		}

		ids := make([]string, 0, len(section.Skills))

		for _, skill := range section.Skills {
			if skill.ID == "" {
				continue
			}

			ids = append(ids, skill.ID)
		}

		return ids
	}

	return nil
}
