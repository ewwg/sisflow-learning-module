package policy

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"sort"
	"strings"
)

const ConversationEndPolicyID = "resident-conversation-end"

type Condition struct {
	Path     string `json:"path"`
	Operator string `json:"operator"`
	Value    any    `json:"value,omitempty"`
}
type Rule struct {
	ID        string      `json:"id"`
	Effect    string      `json:"effect"`
	Priority  int         `json:"priority"`
	Order     int         `json:"-"`
	When      []Condition `json:"when"`
	Rationale string      `json:"rationale"`
}
type Document struct {
	PolicyID string `json:"policy_id"`
	Version  int    `json:"version"`
	Scope    string `json:"scope"`
	Source   string `json:"source"`
	Rules    []Rule `json:"rules"`
}
type RuleSet struct {
	RuleSetID      string   `json:"rule_set_id"`
	Version        int      `json:"version"`
	PolicyID       string   `json:"policy_id"`
	PolicyVersion  int      `json:"policy_version"`
	DecisionTypeID string   `json:"decision_type_id"`
	Scope          string   `json:"scope"`
	Outcomes       []string `json:"outcomes"`
	Rules          []Rule   `json:"rules"`
}
type ContextSnapshot struct {
	ConversationID     string         `json:"conversation_id"`
	ResidentID         string         `json:"resident_id"`
	RepresentativeRole string         `json:"representative_role"`
	ContextSource      string         `json:"context_source,omitempty"`
	ContextSourceRef   string         `json:"context_source_ref,omitempty"`
	ContextUpdatedAt   string         `json:"context_updated_at,omitempty"`
	Lifecycle          string         `json:"lifecycle"`
	Facts              map[string]any `json:"facts"`
}
type Decision struct {
	Decision       string          `json:"decision"`
	PolicyID       string          `json:"policy_id,omitempty"`
	PolicyVersion  int             `json:"policy_version,omitempty"`
	RuleSetID      string          `json:"rule_set_id,omitempty"`
	RuleSetVersion int             `json:"rule_set_version,omitempty"`
	DecisionTypeID string          `json:"decision_type_id,omitempty"`
	MatchedRuleIDs []string        `json:"matched_rule_ids"`
	Rationale      string          `json:"rationale"`
	MissingContext []string        `json:"missing_context"`
	Context        ContextSnapshot `json:"context"`
	AuditID        int64           `json:"audit_id,omitempty"`
}
type Engine struct {
	DB             *sql.DB
	ContextBuilder *ContextBuilder
}

// LoadContext reads only the server-maintained context snapshot for this conversation.
// Model-generated chat text is never considered a policy fact.
func (e *Engine) LoadContext(ctx context.Context, conversationID string) (ContextSnapshot, error) {
	if e == nil || e.DB == nil {
		return ContextSnapshot{}, errors.New("policy context provider database unavailable")
	}
	var out ContextSnapshot
	var factsRaw []byte
	err := e.DB.QueryRowContext(ctx, `SELECT c.id::text,c.user_id,c.active_role,COALESCE(c.lifecycle_status,'archived'),
        COALESCE(cpc.facts,'{}'::jsonb),COALESCE(cpc.source,''),COALESCE(cpc.source_ref,''),COALESCE(cpc.updated_at::text,'')
        FROM public.ai_conversations c
        LEFT JOIN public.conversation_policy_context cpc
          ON cpc.conversation_id=c.id AND cpc.user_id=c.user_id
         AND cpc.representative_role=c.active_role
        WHERE c.id=$1::uuid`, conversationID).
		Scan(&out.ConversationID, &out.ResidentID, &out.RepresentativeRole, &out.Lifecycle, &factsRaw, &out.ContextSource, &out.ContextSourceRef, &out.ContextUpdatedAt)
	if err != nil {
		return ContextSnapshot{}, fmt.Errorf("load policy conversation context: %w", err)
	}
	facts := map[string]any{}
	if len(factsRaw) > 0 {
		if err := json.Unmarshal(factsRaw, &facts); err != nil {
			return ContextSnapshot{}, fmt.Errorf("decode conversation policy facts: %w", err)
		}
	}
	out.Facts = facts
	return out, nil
}
func (e *Engine) ActiveDocument(ctx context.Context, policyID string) (Document, error) {
	var raw []byte
	err := e.DB.QueryRowContext(ctx, `SELECT document FROM public.policy_registry_documents WHERE policy_id=$1 AND status='published' ORDER BY version DESC LIMIT 1`, policyID).Scan(&raw)
	if err != nil {
		return Document{}, fmt.Errorf("load published policy %s: %w", policyID, err)
	}
	var d Document
	if err := json.Unmarshal(raw, &d); err != nil {
		return Document{}, err
	}
	return d, nil
}

// ActiveRuleSet loads executable rules only from the normalized Registry.
// The first implementation deliberately selects the default Rule Set for the
// conversation-end policy. Rule relations are rejected until their normative
// runtime semantics have been defined and implemented.
func (e *Engine) ActiveRuleSet(ctx context.Context, policyID string) (RuleSet, error) {
	if e == nil || e.DB == nil {
		return RuleSet{}, errors.New("policy registry database unavailable")
	}
	ruleSetID := policyID + ".default"
	rows, err := e.DB.QueryContext(ctx, `
		SELECT
			rs.rule_set_id,
			rs.version,
			rs.policy_id,
			rs.policy_version,
			rs.decision_type_id,
			rs.scope,
			dt.outcomes,
			r.rule_id,
			r.effect,
			r.priority,
			r.rule_order,
			r.conditions,
			r.rationale,
			(
				SELECT COUNT(*)
				FROM public.policy_registry_rule_relations rel
				WHERE rel.rule_set_id = rs.rule_set_id
				  AND rel.rule_set_version = rs.version
			) AS relation_count
		FROM public.policy_registry_documents d
		JOIN public.policy_registry_rule_sets rs
		  ON rs.policy_id = d.policy_id
		 AND rs.policy_version = d.version
		JOIN public.policy_registry_decision_types dt
		  ON dt.decision_type_id = rs.decision_type_id
		LEFT JOIN public.policy_registry_rules r
		  ON r.rule_set_id = rs.rule_set_id
		 AND r.rule_set_version = rs.version
		WHERE d.policy_id = $1
		  AND d.status = 'published'
		  AND rs.rule_set_id = $2
		ORDER BY r.priority DESC, r.rule_order ASC, r.rule_id ASC
	`, policyID, ruleSetID)
	if err != nil {
		return RuleSet{}, fmt.Errorf("load normalized published Rule Set %s: %w", ruleSetID, err)
	}
	defer rows.Close()

	var out RuleSet
	initialized := false
	for rows.Next() {
		var (
			ruleID, effect, rationale                        sql.NullString
			priority, order                                  sql.NullInt64
			outcomesRaw, conditionsRaw                       []byte
			relationCount                                    int64
			ruleSetVersion, policyVersion                    int
			rowRuleSetID, rowPolicyID, decisionTypeID, scope string
		)
		if err := rows.Scan(
			&rowRuleSetID,
			&ruleSetVersion,
			&rowPolicyID,
			&policyVersion,
			&decisionTypeID,
			&scope,
			&outcomesRaw,
			&ruleID,
			&effect,
			&priority,
			&order,
			&conditionsRaw,
			&rationale,
			&relationCount,
		); err != nil {
			return RuleSet{}, fmt.Errorf("scan normalized Rule Set: %w", err)
		}
		if !initialized {
			out = RuleSet{
				RuleSetID:      rowRuleSetID,
				Version:        ruleSetVersion,
				PolicyID:       rowPolicyID,
				PolicyVersion:  policyVersion,
				DecisionTypeID: decisionTypeID,
				Scope:          scope,
				Rules:          make([]Rule, 0),
			}
			if err := json.Unmarshal(outcomesRaw, &out.Outcomes); err != nil {
				return RuleSet{}, fmt.Errorf("decode decision type outcomes: %w", err)
			}
			initialized = true
		}
		if rowRuleSetID != out.RuleSetID ||
			ruleSetVersion != out.Version ||
			rowPolicyID != out.PolicyID ||
			policyVersion != out.PolicyVersion ||
			decisionTypeID != out.DecisionTypeID ||
			scope != out.Scope {
			return RuleSet{}, errors.New("normalized Rule Set query returned inconsistent metadata")
		}
		if relationCount != 0 {
			return RuleSet{}, fmt.Errorf("Rule Set %s v%d contains %d rule relations; relation semantics are not enabled", ruleSetID, ruleSetVersion, relationCount)
		}
		if !ruleID.Valid {
			continue
		}
		var conditions []Condition
		if err := json.Unmarshal(conditionsRaw, &conditions); err != nil {
			return RuleSet{}, fmt.Errorf("decode normalized rule %s conditions: %w", ruleID.String, err)
		}
		if !priority.Valid || !order.Valid || !effect.Valid || !rationale.Valid {
			return RuleSet{}, fmt.Errorf("normalized rule %s has incomplete fields", ruleID.String)
		}
		out.Rules = append(out.Rules, Rule{
			ID:        ruleID.String,
			Effect:    effect.String,
			Priority:  int(priority.Int64),
			Order:     int(order.Int64),
			When:      conditions,
			Rationale: rationale.String,
		})
	}
	if err := rows.Err(); err != nil {
		return RuleSet{}, fmt.Errorf("iterate normalized Rule Set: %w", err)
	}
	if !initialized {
		return RuleSet{}, fmt.Errorf("published normalized Rule Set %s not found", ruleSetID)
	}
	if out.PolicyID != policyID || out.RuleSetID != ruleSetID ||
		out.DecisionTypeID != "conversation.end" || out.Scope != "conversation.end" {
		return RuleSet{}, fmt.Errorf("normalized Rule Set %s has an unsupported policy or decision contract", ruleSetID)
	}
	requiredOutcomes := map[string]bool{
		"allowed": false, "not_allowed": false, "indeterminate": false,
	}
	for _, outcome := range out.Outcomes {
		if _, required := requiredOutcomes[outcome]; required {
			requiredOutcomes[outcome] = true
		}
	}
	for outcome, present := range requiredOutcomes {
		if !present {
			return RuleSet{}, fmt.Errorf("decision type %s does not declare required outcome %s", out.DecisionTypeID, outcome)
		}
	}
	if len(out.Rules) == 0 {
		return RuleSet{}, fmt.Errorf("normalized Rule Set %s contains no rules", ruleSetID)
	}
	if err := validateDocument(Document{
		PolicyID: out.PolicyID,
		Version:  out.PolicyVersion,
		Scope:    out.Scope,
		Rules:    out.Rules,
	}); err != nil {
		return RuleSet{}, fmt.Errorf("normalized Rule Set %s contains invalid rules: %w", ruleSetID, err)
	}
	return out, nil
}

// PreviewConversationEnd evaluates the active published Rule Set without writing
// an audit row. It is intended for read-only permission displays; the mutating
// end operation must still call CheckConversationEnd and audit a fresh decision.
func (e *Engine) PreviewConversationEnd(ctx context.Context, conversationID string) (Decision, error) {
	if e == nil || e.DB == nil {
		return Decision{}, errors.New("policy context provider database unavailable")
	}
	if e.ContextBuilder != nil && e.ContextBuilder.HasProviders() {
		if err := e.RefreshConversationContext(ctx, conversationID); err != nil {
			return Decision{}, fmt.Errorf("refresh authoritative conversation policy context: %w", err)
		}
	}
	snapshot, err := e.LoadContext(ctx, conversationID)
	if err != nil {
		return Decision{}, err
	}
	result := Decision{
		Decision: "indeterminate", MatchedRuleIDs: []string{},
		MissingContext: []string{}, Context: snapshot,
		Rationale: "Недостаточно подтверждённых серверных данных для решения.",
	}
	ruleSet, err := e.ActiveRuleSet(ctx, ConversationEndPolicyID)
	if err != nil {
		return Decision{}, err
	}
	result.PolicyID, result.PolicyVersion = ruleSet.PolicyID, ruleSet.PolicyVersion
	result.RuleSetID, result.RuleSetVersion, result.DecisionTypeID = ruleSet.RuleSetID, ruleSet.Version, ruleSet.DecisionTypeID
	if snapshot.Lifecycle != "active" {
		result.MissingContext = append(result.MissingContext, "conversation.lifecycle=active")
		result.Rationale = "Контакт уже не находится в активном состоянии."
		return result, nil
	}
	result.Decision, result.MatchedRuleIDs, result.Rationale, result.MissingContext = evaluateRules(ruleSet.Rules, snapshot.Facts)
	return result, nil
}

func (e *Engine) CheckConversationEnd(ctx context.Context, conversationID string, sourceMessageID int64) (Decision, error) {
	if sourceMessageID <= 0 {
		return Decision{}, errors.New("source message id is required")
	}
	// Refresh only from registered trusted domain providers. If no providers
	// are registered, retain the explicitly maintained context row; never
	// synthesize facts from conversation text or Governance assignment state.
	if e != nil && e.ContextBuilder != nil && e.ContextBuilder.HasProviders() {
		if err := e.RefreshConversationContext(ctx, conversationID); err != nil {
			return Decision{}, fmt.Errorf("refresh authoritative conversation policy context: %w", err)
		}
	}
	snapshot, err := e.LoadContext(ctx, conversationID)
	if err != nil {
		return Decision{}, err
	}
	// Active conversations use the generic AuthorizationService. Keep the
	// legacy policy_decisions write during migration so existing readers and
	// reports remain compatible. Non-active conversations retain the legacy
	// indeterminate path because lifecycle is a conversation-specific guard.
	if snapshot.Lifecycle == "active" {
		return e.checkConversationEndWithAuthorizationService(ctx, snapshot, sourceMessageID)
	}
	result := Decision{Decision: "indeterminate", MatchedRuleIDs: []string{}, MissingContext: []string{}, Context: snapshot, Rationale: "Недостаточно подтверждённых серверных данных для решения."}
	ruleSet, err := e.ActiveRuleSet(ctx, ConversationEndPolicyID)
	if err != nil {
		return Decision{}, err
	}
	if snapshot.Lifecycle != "active" {
		result.PolicyID, result.PolicyVersion = ruleSet.PolicyID, ruleSet.PolicyVersion
		result.RuleSetID, result.RuleSetVersion, result.DecisionTypeID = ruleSet.RuleSetID, ruleSet.Version, ruleSet.DecisionTypeID
		result.MissingContext = append(result.MissingContext, "conversation.lifecycle=active")
		result.Rationale = "Контакт уже не находится в активном состоянии."
		return e.audit(ctx, result, ruleSet.PolicyID, ruleSet.PolicyVersion, sourceMessageID)
	}
	result.PolicyID, result.PolicyVersion = ruleSet.PolicyID, ruleSet.PolicyVersion
	result.RuleSetID, result.RuleSetVersion, result.DecisionTypeID = ruleSet.RuleSetID, ruleSet.Version, ruleSet.DecisionTypeID
	result.Decision, result.MatchedRuleIDs, result.Rationale, result.MissingContext = evaluateRules(ruleSet.Rules, snapshot.Facts)
	return e.audit(ctx, result, ruleSet.PolicyID, ruleSet.PolicyVersion, sourceMessageID)
}

func evaluateRules(rules []Rule, facts map[string]any) (string, []string, string, []string) {
	decision := "indeterminate"
	matchedRuleIDs := []string{}
	rationale := "Недостаточно подтверждённых серверных данных для решения."
	missing := map[string]bool{}
	for _, r := range rules {
		matched, absent := matches(r.When, facts)
		for _, p := range absent {
			missing[p] = true
		}
		if matched && (r.Effect == "allowed" || r.Effect == "not_allowed") {
			decision = r.Effect
			matchedRuleIDs = []string{r.ID}
			rationale = r.Rationale
			break
		}
	}
	missingContext := make([]string, 0, len(missing))
	for path := range missing {
		missingContext = append(missingContext, path)
	}
	sort.Strings(missingContext)
	if decision == "indeterminate" && len(missingContext) == 0 {
		rationale = "Ни одно опубликованное правило не дало однозначного решения."
	}
	return decision, matchedRuleIDs, rationale, missingContext
}
func matches(conditions []Condition, facts map[string]any) (bool, []string) {
	if len(conditions) == 0 {
		return false, nil
	}
	missing := []string{}
	for _, c := range conditions {
		value, ok := facts[c.Path]
		if !ok {
			missing = append(missing, c.Path)
			continue
		}
		equal := reflect.DeepEqual(value, c.Value)
		switch c.Operator {
		case "equals":
			if !equal {
				return false, missing
			}
		case "not_equals":
			if equal {
				return false, missing
			}
		case "exists":
			if !ok {
				return false, missing
			}
		default:
			return false, append(missing, "unsupported_operator:"+c.Operator)
		}
	}
	return len(missing) == 0, missing
}
func (e *Engine) audit(ctx context.Context, d Decision, policyID string, version int, sourceMessageID int64) (Decision, error) {
	facts, _ := json.Marshal(d.Context)
	matched, _ := json.Marshal(d.MatchedRuleIDs)
	missing, _ := json.Marshal(d.MissingContext)
	err := e.DB.QueryRowContext(ctx, `INSERT INTO public.policy_decisions(policy_id,policy_version,rule_set_id,rule_set_version,decision_type_id,decision,subject_id,subject_role,resource_type,resource_id,source_message_id,context_snapshot,matched_rule_ids,rationale,missing_context) VALUES($1,$2,$3,$4,$5,$6,$7,$8,'conversation',$9,$10,$11::jsonb,$12::jsonb,$13,$14::jsonb) RETURNING id`, policyID, version, d.RuleSetID, d.RuleSetVersion, d.DecisionTypeID, d.Decision, d.Context.ResidentID, d.Context.RepresentativeRole, d.Context.ConversationID, sourceMessageID, string(facts), string(matched), d.Rationale, string(missing)).Scan(&d.AuditID)
	if err != nil {
		return Decision{}, fmt.Errorf("audit policy decision: %w", err)
	}
	return d, nil
}

// UpsertConversationContext stores an authoritative fact snapshot scoped to one
// conversation. The INSERT..SELECT verifies that the supplied resident and role
// still match the server-side conversation identity.
func (e *Engine) UpsertConversationContext(ctx context.Context, conversationID, userID, representativeRole string, facts map[string]any, factSources map[string]FactSource, source, sourceRef, actor string) error {
	if e == nil || e.DB == nil {
		return errors.New("policy context provider database unavailable")
	}
	if strings.TrimSpace(conversationID) == "" || strings.TrimSpace(userID) == "" || strings.TrimSpace(representativeRole) == "" || strings.TrimSpace(source) == "" || strings.TrimSpace(actor) == "" {
		return errors.New("conversation, user, representative role, source and actor are required")
	}
	if e.ContextBuilder == nil {
		return errors.New("policy Fact Registry context builder is not configured")
	}
	if err := e.loadFactDefinitions(ctx); err != nil {
		return err
	}
	if err := e.ContextBuilder.ValidateFacts(facts); err != nil {
		return fmt.Errorf("validate trusted policy facts: %w", err)
	}
	for key := range factSources {
		if _, ok := facts[key]; !ok {
			return fmt.Errorf("policy fact provenance supplied for absent fact %q", key)
		}
	}
	factsRaw, err := json.Marshal(facts)
	if err != nil {
		return fmt.Errorf("encode conversation policy facts: %w", err)
	}
	sourcesRaw, err := json.Marshal(factSources)
	if err != nil {
		return fmt.Errorf("encode conversation policy fact provenance: %w", err)
	}
	result, err := e.DB.ExecContext(ctx, `
		INSERT INTO public.conversation_policy_context
			(conversation_id,user_id,representative_role,facts,fact_sources,source,source_ref,updated_by,updated_at)
		SELECT c.id,c.user_id,c.active_role,$4::jsonb,$5::jsonb,$6,$7,$8,now()
		FROM public.ai_conversations c
		WHERE c.id=$1::uuid AND c.user_id=$2 AND c.active_role=$3
		ON CONFLICT (conversation_id) DO UPDATE SET
			user_id=EXCLUDED.user_id, representative_role=EXCLUDED.representative_role,
			facts=EXCLUDED.facts, fact_sources=EXCLUDED.fact_sources,
			source=EXCLUDED.source, source_ref=EXCLUDED.source_ref,
			updated_by=EXCLUDED.updated_by, updated_at=now()
	`, conversationID, userID, representativeRole, string(factsRaw), string(sourcesRaw), source, sourceRef, actor)
	if err != nil {
		return fmt.Errorf("upsert conversation policy context: %w", err)
	}
	rows, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("check conversation policy context upsert: %w", err)
	}
	if rows != 1 {
		return errors.New("conversation policy identity does not match supplied resident and representative role")
	}
	return nil
}

// UpsertResidentContext is an integration point for trusted SisFlow domain services.
// It must never be exposed as an LLM tool or populated from resident chat text.
func (e *Engine) UpsertResidentContext(ctx context.Context, userID, representativeRole string, facts map[string]any, source, sourceRef, actor string) error {
	if e == nil || e.DB == nil {
		return errors.New("policy context provider database unavailable")
	}
	if strings.TrimSpace(userID) == "" || strings.TrimSpace(representativeRole) == "" || strings.TrimSpace(source) == "" || strings.TrimSpace(actor) == "" {
		return errors.New("user, representative role, source and actor are required")
	}
	if e.ContextBuilder == nil {
		return errors.New("policy Fact Registry context builder is not configured")
	}
	if err := e.loadFactDefinitions(ctx); err != nil {
		return err
	}
	if err := e.ContextBuilder.ValidateFacts(facts); err != nil {
		return fmt.Errorf("validate trusted policy facts: %w", err)
	}
	raw, err := json.Marshal(facts)
	if err != nil {
		return err
	}
	_, err = e.DB.ExecContext(ctx, `INSERT INTO public.resident_policy_context(user_id,representative_role,facts,source,source_ref,updated_by,updated_at) VALUES($1,$2,$3::jsonb,$4,$5,$6,now()) ON CONFLICT(user_id,representative_role) DO UPDATE SET facts=EXCLUDED.facts,source=EXCLUDED.source,source_ref=EXCLUDED.source_ref,updated_by=EXCLUDED.updated_by,updated_at=now()`, userID, representativeRole, string(raw), source, sourceRef, actor)
	return err
}

func validateDocument(d Document) error {
	seen := map[string]bool{}
	for _, r := range d.Rules {
		if strings.TrimSpace(r.ID) == "" || seen[r.ID] {
			return fmt.Errorf("policy rule ids must be non-empty and unique")
		}
		seen[r.ID] = true
		if r.Effect != "allowed" && r.Effect != "not_allowed" {
			return fmt.Errorf("policy rule %s has unsupported effect %q", r.ID, r.Effect)
		}
		if len(r.When) == 0 {
			return fmt.Errorf("policy rule %s must have conditions", r.ID)
		}
		for _, c := range r.When {
			if strings.TrimSpace(c.Path) == "" || (c.Operator != "equals" && c.Operator != "not_equals" && c.Operator != "exists") {
				return fmt.Errorf("policy rule %s has invalid condition", r.ID)
			}
		}
	}
	return nil
}

// SaveDraft and Publish implement immutable published versions. A new version
// is always drafted first; publishing retires the previous active version.
func (e *Engine) SaveDraft(ctx context.Context, d Document, actor string) error {
	if e == nil || e.DB == nil {
		return errors.New("policy registry database unavailable")
	}
	if strings.TrimSpace(actor) == "" || d.PolicyID == "" || d.Version < 1 || d.Scope == "" || len(d.Rules) == 0 {
		return errors.New("policy id, version, scope, rules and actor are required")
	}
	if d.PolicyID != ConversationEndPolicyID || d.Scope != "conversation.end" {
		return fmt.Errorf("unsupported policy identity or scope")
	}
	if err := validateDocument(d); err != nil {
		return err
	}
	raw, err := json.Marshal(d)
	if err != nil {
		return err
	}
	tx, err := e.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	res, err := tx.ExecContext(ctx, `INSERT INTO public.policy_registry_documents(policy_id,version,status,document,created_by) VALUES($1,$2,'draft',$3::jsonb,$4) ON CONFLICT(policy_id,version) DO NOTHING`, d.PolicyID, d.Version, string(raw), actor)
	if err != nil {
		return err
	}
	inserted, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if inserted == 1 {
		if _, err = tx.ExecContext(ctx, `INSERT INTO public.policy_registry_publication_history(policy_id,policy_version,event_type,actor,details) VALUES($1,$2,'document_registered',$3,'{}'::jsonb)`, d.PolicyID, d.Version, actor); err != nil {
			return fmt.Errorf("record policy registration history: %w", err)
		}
	} else {
		res, err = tx.ExecContext(ctx, `UPDATE public.policy_registry_documents SET document=$3::jsonb WHERE policy_id=$1 AND version=$2 AND status='draft'`, d.PolicyID, d.Version, string(raw))
		if err != nil {
			return err
		}
		updated, rowsErr := res.RowsAffected()
		if rowsErr != nil {
			return rowsErr
		}
		if updated == 0 {
			return fmt.Errorf("published or retired policy versions are immutable")
		}
	}
	return tx.Commit()
}
func (e *Engine) Publish(ctx context.Context, policyID string, version int, actor string) error {
	if e == nil || e.DB == nil {
		return errors.New("policy registry database unavailable")
	}
	if strings.TrimSpace(actor) == "" {
		return errors.New("publisher actor is required")
	}
	tx, err := e.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var status string
	var documentRaw []byte
	if err = tx.QueryRowContext(ctx, `SELECT status,document FROM public.policy_registry_documents WHERE policy_id=$1 AND version=$2 FOR UPDATE`, policyID, version).Scan(&status, &documentRaw); err != nil {
		return err
	}
	if status != "draft" {
		return fmt.Errorf("only draft policy versions can be published")
	}
	var document Document
	if err = json.Unmarshal(documentRaw, &document); err != nil {
		return fmt.Errorf("decode policy document before publication: %w", err)
	}
	if document.PolicyID != policyID || document.Version != version {
		return fmt.Errorf("policy document identity does not match publication target")
	}
	if err = validateDocument(document); err != nil {
		return fmt.Errorf("validate policy document before publication: %w", err)
	}
	if err = syncNormalizedRuleSet(ctx, tx, document); err != nil {
		return fmt.Errorf("synchronize normalized policy rules: %w", err)
	}
	var previousVersion sql.NullInt64
	err = tx.QueryRowContext(ctx, `SELECT version FROM public.policy_registry_documents WHERE policy_id=$1 AND status='published' FOR UPDATE`, policyID).Scan(&previousVersion)
	if err != nil && err != sql.ErrNoRows {
		return err
	}
	if previousVersion.Valid {
		if _, err = tx.ExecContext(ctx, `UPDATE public.policy_registry_documents SET status='retired' WHERE policy_id=$1 AND version=$2 AND status='published'`, policyID, previousVersion.Int64); err != nil {
			return err
		}
		details, marshalErr := json.Marshal(map[string]any{"replaced_by_version": version})
		if marshalErr != nil {
			return marshalErr
		}
		if _, err = tx.ExecContext(ctx, `INSERT INTO public.policy_registry_publication_history(policy_id,policy_version,event_type,actor,details) VALUES($1,$2,'retired',$3,$4::jsonb)`, policyID, previousVersion.Int64, actor, string(details)); err != nil {
			return fmt.Errorf("record policy retirement history: %w", err)
		}
	}
	if _, err = tx.ExecContext(ctx, `UPDATE public.policy_registry_documents SET status='published',published_by=$3,published_at=now() WHERE policy_id=$1 AND version=$2`, policyID, version, actor); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO public.policy_registry_publication_history(policy_id,policy_version,event_type,actor,details) VALUES($1,$2,'published',$3,'{}'::jsonb)`, policyID, version, actor); err != nil {
		return fmt.Errorf("record policy publication history: %w", err)
	}
	return tx.Commit()
}

// syncNormalizedRuleSet projects the draft document into the normalized
// Registry tables. It runs in the publication transaction, so the document,
// normalized rules and publication history become visible atomically.
func syncNormalizedRuleSet(ctx context.Context, tx *sql.Tx, document Document) error {
	ruleSetID := document.PolicyID + ".default"
	metadata, err := json.Marshal(map[string]any{
		"source":                   document.Source,
		"compatibility_projection": false,
	})
	if err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO public.policy_registry_rule_sets(rule_set_id,version,policy_id,policy_version,decision_type_id,scope,metadata) VALUES($1,$2,$3,$4,$5,$6,$7::jsonb) ON CONFLICT(rule_set_id,version) DO UPDATE SET policy_id=EXCLUDED.policy_id,policy_version=EXCLUDED.policy_version,decision_type_id=EXCLUDED.decision_type_id,scope=EXCLUDED.scope,metadata=EXCLUDED.metadata`, ruleSetID, document.Version, document.PolicyID, document.Version, "conversation.end", document.Scope, string(metadata)); err != nil {
		return fmt.Errorf("upsert normalized rule set: %w", err)
	}

	// Remove rules omitted from the revised draft. Foreign keys deliberately
	// prevent removal when a rule is still referenced by an explicit relation.
	args := []any{ruleSetID, document.Version}
	placeholders := make([]string, 0, len(document.Rules))
	for i, rule := range document.Rules {
		args = append(args, rule.ID)
		placeholders = append(placeholders, fmt.Sprintf("$%d", i+3))
	}
	deleteQuery := `DELETE FROM public.policy_registry_rules WHERE rule_set_id=$1 AND rule_set_version=$2 AND rule_id NOT IN (` + strings.Join(placeholders, ",") + `)`
	if _, err = tx.ExecContext(ctx, deleteQuery, args...); err != nil {
		return fmt.Errorf("remove obsolete normalized rules: %w", err)
	}

	for i, rule := range document.Rules {
		conditions, marshalErr := json.Marshal(rule.When)
		if marshalErr != nil {
			return marshalErr
		}
		if _, err = tx.ExecContext(ctx, `INSERT INTO public.policy_registry_rules(rule_set_id,rule_set_version,rule_id,priority,rule_order,effect,conditions,rationale) VALUES($1,$2,$3,$4,$5,$6,$7::jsonb,$8) ON CONFLICT(rule_set_id,rule_set_version,rule_id) DO UPDATE SET priority=EXCLUDED.priority,rule_order=EXCLUDED.rule_order,effect=EXCLUDED.effect,conditions=EXCLUDED.conditions,rationale=EXCLUDED.rationale`, ruleSetID, document.Version, rule.ID, rule.Priority, i, rule.Effect, string(conditions), rule.Rationale); err != nil {
			return fmt.Errorf("upsert normalized rule %s: %w", rule.ID, err)
		}
	}
	return nil
}
