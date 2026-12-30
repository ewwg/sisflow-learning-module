package policy

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"sort"
	"strings"
	"time"
)

// AuthorizationPrincipal is created by trusted server middleware. It must not
// be populated from model output, request body fields, or user-editable claims.
type AuthorizationPrincipal struct {
	Kind      string `json:"kind"`
	ID        string `json:"id"`
	Caller    string `json:"caller"`
	RequestID string `json:"request_id"`
}

// AuthorizationCommand contains the requested operation and opaque selectors.
// It has no identity/resource attributes, fact map, or policy pin: trusted
// server components resolve those values and select the exact Rule Set version.
type AuthorizationCommand struct {
	DecisionTypeID string `json:"decision_type_id"`
	Operation      string `json:"operation"`
	Scope          string `json:"scope"`
	SubjectRef     string `json:"subject_ref"`
	ResourceRef    string `json:"resource_ref"`
}

type AuthorizationSubjectResolver interface {
	ResolveAuthorizationSubject(context.Context, AuthorizationPrincipal, string) (AuthorizationSubject, error)
}

type AuthorizationResourceResolver interface {
	ResolveAuthorizationResource(context.Context, AuthorizationPrincipal, AuthorizationSubject, string) (AuthorizationResource, error)
}

// AuthorizationFactContext is assembled only after server-side subject and
// resource resolution. Fact providers are trusted domain adapters.
// AuthorizationRuleSetContext is built from trusted, resolved identities.
// A resolver may return a process-pinned version or the active published
// version selected by server policy; it must never accept a client/model pin.
type AuthorizationRuleSetContext struct {
	Principal      AuthorizationPrincipal
	DecisionTypeID string
	Operation      string
	Scope          string
	Subject        AuthorizationSubject
	Resource       AuthorizationResource
}

type AuthorizationRuleSetPin struct {
	RuleSetID string
	Version   int
}

type AuthorizationRuleSetResolver interface {
	ResolveAuthorizationRuleSet(context.Context, AuthorizationRuleSetContext) (AuthorizationRuleSetPin, error)
}

type AuthorizationFactContext struct {
	Principal AuthorizationPrincipal
	Subject   AuthorizationSubject
	Resource  AuthorizationResource
	Operation string
	Scope     string
}

type AuthorizationFactProvider interface {
	Name() string
	FactKeys() []string
	LoadAuthorizationFacts(context.Context, AuthorizationFactContext) (map[string]any, string, error)
}

type AuthorizationServiceResult struct {
	RequestID     string                `json:"request_id"`
	Decision      AuthorizationDecision `json:"decision"`
	PolicyID      string                `json:"policy_id"`
	PolicyVersion int                   `json:"policy_version"`
	AuditID       int64                 `json:"audit_id"`
}

// AuthorizationService is the generic orchestration boundary for server-side
// identity/resource resolution, trusted facts, pinned policy evaluation and
// durable audit. It does not replace legacy enforcement paths until callers
// are explicitly migrated and parity-tested.
type AuthorizationService struct {
	// DB configures the standalone authorization runtime. It is independent of
	// the conversation Engine and its ContextBuilder.
	DB               *sql.DB
	SubjectResolver  AuthorizationSubjectResolver
	ResourceResolver AuthorizationResourceResolver
	RuleSetResolver  AuthorizationRuleSetResolver
	FactProviders    []AuthorizationFactProvider
}

func authorizationDiagnosticsEnabled() bool {
	return strings.TrimSpace(os.Getenv("SISFLOW_AUTHORIZATION_DIAGNOSTICS")) == "1"
}

func authorizationStageStart(db *sql.DB, stage string) time.Time {
	started := time.Now()
	if authorizationDiagnosticsEnabled() {
		stats := db.Stats()
		log.Printf("AuthorizationService stage start: stage=%s db_open=%d db_in_use=%d db_idle=%d db_wait_count=%d db_wait_duration=%s",
			stage, stats.OpenConnections, stats.InUse, stats.Idle, stats.WaitCount, stats.WaitDuration)
	}
	return started
}

func authorizationStageEnd(ctx context.Context, db *sql.DB, stage string, started time.Time, err error) {
	if !authorizationDiagnosticsEnabled() {
		return
	}
	stats := db.Stats()
	log.Printf("AuthorizationService stage end: stage=%s duration=%s db_open=%d db_in_use=%d db_idle=%d db_wait_count=%d db_wait_duration=%s ctx_err=%v err=%v",
		stage, time.Since(started), stats.OpenConnections, stats.InUse, stats.Idle, stats.WaitCount, stats.WaitDuration, ctx.Err(), err)
}

func (s *AuthorizationService) Authorize(ctx context.Context, principal AuthorizationPrincipal, command AuthorizationCommand) (AuthorizationServiceResult, error) {
	if s == nil {
		return AuthorizationServiceResult{}, errors.New("authorization service database and Registry are required")
	}
	return s.AuthorizeWithResolvers(ctx, principal, command, s.SubjectResolver, s.ResourceResolver)
}

// AuthorizeWithResolvers runs the common authorization pipeline with trusted
// operation-specific identity resolvers. Rule-set resolution, fact providers,
// policy evaluation and audit remain on the shared AuthorizationService.
func (s *AuthorizationService) AuthorizeWithResolvers(ctx context.Context, principal AuthorizationPrincipal, command AuthorizationCommand, subjectResolver AuthorizationSubjectResolver, resourceResolver AuthorizationResourceResolver) (AuthorizationServiceResult, error) {
	db := s.database()
	if s == nil || db == nil {
		return AuthorizationServiceResult{}, errors.New("authorization service database and Registry are required")
	}
	if subjectResolver == nil || resourceResolver == nil || s.RuleSetResolver == nil {
		return AuthorizationServiceResult{}, errors.New("server-side subject, resource and Rule Set resolvers are required")
	}
	if err := validateAuthorizationPrincipal(principal); err != nil {
		return AuthorizationServiceResult{}, err
	}
	if err := validateAuthorizationCommand(command); err != nil {
		return AuthorizationServiceResult{}, err
	}

	// Load the typed Fact Registry directly. The generic authorization runtime
	// must not require the conversation-specific ContextBuilder.
	stageStarted := authorizationStageStart(db, "fact_registry.load")
	definitions, err := loadAuthorizationFactDefinitions(ctx, db)
	authorizationStageEnd(ctx, db, "fact_registry.load", stageStarted, err)
	if err != nil {
		return AuthorizationServiceResult{}, err
	}

	stageStarted = authorizationStageStart(db, "subject.resolve")
	subject, err := subjectResolver.ResolveAuthorizationSubject(ctx, principal, command.SubjectRef)
	authorizationStageEnd(ctx, db, "subject.resolve", stageStarted, err)
	if err != nil {
		return AuthorizationServiceResult{}, fmt.Errorf("resolve authorization subject: %w", err)
	}
	if strings.TrimSpace(subject.Kind) == "" || strings.TrimSpace(subject.ID) == "" {
		return AuthorizationServiceResult{}, errors.New("subject resolver returned an incomplete server identity")
	}
	stageStarted = authorizationStageStart(db, "resource.resolve")
	resource, err := resourceResolver.ResolveAuthorizationResource(ctx, principal, subject, command.ResourceRef)
	authorizationStageEnd(ctx, db, "resource.resolve", stageStarted, err)
	if err != nil {
		return AuthorizationServiceResult{}, fmt.Errorf("resolve authorization resource: %w", err)
	}
	if strings.TrimSpace(resource.Type) == "" || strings.TrimSpace(resource.ID) == "" {
		return AuthorizationServiceResult{}, errors.New("resource resolver returned an incomplete server identity")
	}

	factContext := AuthorizationFactContext{
		Principal: principal, Subject: subject, Resource: resource,
		Operation: command.Operation, Scope: command.Scope,
	}
	stageStarted = authorizationStageStart(db, "facts.load_all")
	facts, provenance, err := s.loadTrustedFacts(ctx, factContext, definitions)
	authorizationStageEnd(ctx, db, "facts.load_all", stageStarted, err)
	if err != nil {
		return AuthorizationServiceResult{}, err
	}
	stageStarted = authorizationStageStart(db, "facts.validate")
	err = validateAuthorizationFacts(definitions, facts)
	authorizationStageEnd(ctx, db, "facts.validate", stageStarted, err)
	if err != nil {
		return AuthorizationServiceResult{}, fmt.Errorf("validate authorization facts: %w", err)
	}

	stageStarted = authorizationStageStart(db, "rule_set.resolve_pin")
	ruleSetPin, err := s.RuleSetResolver.ResolveAuthorizationRuleSet(ctx, AuthorizationRuleSetContext{
		Principal: principal, DecisionTypeID: command.DecisionTypeID,
		Operation: command.Operation, Scope: command.Scope,
		Subject: subject, Resource: resource,
	})
	authorizationStageEnd(ctx, db, "rule_set.resolve_pin", stageStarted, err)
	if err != nil {
		return AuthorizationServiceResult{}, fmt.Errorf("resolve server-pinned authorization Rule Set: %w", err)
	}
	if strings.TrimSpace(ruleSetPin.RuleSetID) == "" || ruleSetPin.Version < 1 {
		return AuthorizationServiceResult{}, errors.New(
			"Rule Set resolver returned an incomplete version pin",
		)
	}

	return s.authorizeResolved(ctx, principal, command, subject, resource, ruleSetPin, facts, provenance)
}

// AuthorizeResolved sends an already server-resolved operation context through
// the same normalized Registry loader, AuthorizationEngine and append-only
// audit pipeline used by Authorize. It is intended for trusted domain adapters
// whose identity and fact snapshot have already been resolved from server-side
// records. It does not accept a client-selected policy pin.
func (s *AuthorizationService) AuthorizeResolved(
	ctx context.Context,
	principal AuthorizationPrincipal,
	command AuthorizationCommand,
	subject AuthorizationSubject,
	resource AuthorizationResource,
	ruleSetPin AuthorizationRuleSetPin,
	facts map[string]any,
	provenance map[string]FactSource,
) (AuthorizationServiceResult, error) {
	db := s.database()
	if db == nil {
		return AuthorizationServiceResult{}, errors.New("authorization service database and Registry are required")
	}
	if err := validateAuthorizationPrincipal(principal); err != nil {
		return AuthorizationServiceResult{}, err
	}
	if err := validateAuthorizationCommand(command); err != nil {
		return AuthorizationServiceResult{}, err
	}
	if strings.TrimSpace(subject.Kind) == "" || strings.TrimSpace(subject.ID) == "" {
		return AuthorizationServiceResult{}, errors.New("resolved authorization subject is incomplete")
	}
	if strings.TrimSpace(resource.Type) == "" || strings.TrimSpace(resource.ID) == "" {
		return AuthorizationServiceResult{}, errors.New("resolved authorization resource is incomplete")
	}
	if command.SubjectRef != subject.ID || command.ResourceRef != resource.ID {
		return AuthorizationServiceResult{}, errors.New("resolved authorization identities do not match the command selectors")
	}
	if strings.TrimSpace(ruleSetPin.RuleSetID) == "" || ruleSetPin.Version < 1 {
		return AuthorizationServiceResult{}, errors.New("server-resolved Rule Set pin is incomplete")
	}
	definitions, err := loadAuthorizationFactDefinitions(ctx, db)
	if err != nil {
		return AuthorizationServiceResult{}, err
	}
	if facts == nil {
		facts = map[string]any{}
	}
	if provenance == nil {
		provenance = map[string]FactSource{}
	}
	if err := validateAuthorizationFacts(definitions, facts); err != nil {
		return AuthorizationServiceResult{}, fmt.Errorf("validate resolved authorization facts: %w", err)
	}
	factKeys := make([]string, 0, len(facts))
	for key := range facts {
		factKeys = append(factKeys, key)
	}
	if err := validateAuthorizationFactKeys(definitions, factKeys); err != nil {
		return AuthorizationServiceResult{}, fmt.Errorf("validate normative approval of resolved authorization facts: %w", err)
	}
	for key := range provenance {
		if _, exists := facts[key]; !exists {
			return AuthorizationServiceResult{}, fmt.Errorf("authorization fact provenance supplied for absent fact %q", key)
		}
	}
	for key := range facts {
		source, ok := provenance[key]
		if !ok || strings.TrimSpace(source.Provider) == "" || strings.TrimSpace(source.SourceRef) == "" {
			return AuthorizationServiceResult{}, fmt.Errorf("resolved authorization fact %q has no trusted provenance", key)
		}
		if !isServerResolvedAuthorizationFact(key) {
			return AuthorizationServiceResult{}, fmt.Errorf("resolved authorization fact %q is not in a server-owned namespace", key)
		}
	}
	return s.authorizeResolved(ctx, principal, command, subject, resource, ruleSetPin, facts, provenance)
}

func (s *AuthorizationService) authorizeResolved(
	ctx context.Context,
	principal AuthorizationPrincipal,
	command AuthorizationCommand,
	subject AuthorizationSubject,
	resource AuthorizationResource,
	ruleSetPin AuthorizationRuleSetPin,
	facts map[string]any,
	provenance map[string]FactSource,
) (AuthorizationServiceResult, error) {
	db := s.database()
	callerFacts := make(map[string]any, len(facts))
	trustedFacts := make(map[string]any, len(facts))
	for key, value := range facts {
		if isServerResolvedAuthorizationFact(key) {
			trustedFacts[key] = value
		} else {
			callerFacts[key] = value
		}
	}
	request := AuthorizationRequest{
		DecisionTypeID: command.DecisionTypeID, Operation: command.Operation, Scope: command.Scope,
		Subject: subject, Resource: resource, Facts: callerFacts, trustedFacts: trustedFacts,
	}
	stageStarted := authorizationStageStart(db, "rule_set.load_normalized")
	pinned, err := (&Engine{DB: db}).LoadAuthorizationRuleSet(ctx, ruleSetPin.RuleSetID, ruleSetPin.Version)
	authorizationStageEnd(ctx, db, "rule_set.load_normalized", stageStarted, err)
	if err != nil {
		return AuthorizationServiceResult{}, err
	}
	stageStarted = authorizationStageStart(db, "policy.evaluate")
	decision, err := (AuthorizationEngine{}).EvaluateAuthorizationRuleSet(request, pinned)
	authorizationStageEnd(ctx, db, "policy.evaluate", stageStarted, err)
	if err != nil {
		return AuthorizationServiceResult{}, fmt.Errorf("evaluate authorization Rule Set: %w", err)
	}
	stageStarted = authorizationStageStart(db, "audit.persist")
	auditID, err := s.audit(ctx, principal, command, request, pinned.RuleSet, decision, facts, provenance)
	authorizationStageEnd(ctx, db, "audit.persist", stageStarted, err)
	if err != nil {
		return AuthorizationServiceResult{}, fmt.Errorf("persist authorization decision; request fails closed: %w", err)
	}
	return AuthorizationServiceResult{RequestID: principal.RequestID, Decision: decision,
		PolicyID: pinned.RuleSet.PolicyID, PolicyVersion: pinned.RuleSet.PolicyVersion, AuditID: auditID}, nil
}

func validateAuthorizationPrincipal(principal AuthorizationPrincipal) error {
	for field, value := range map[string]string{
		"principal.kind":       principal.Kind,
		"principal.id":         principal.ID,
		"principal.caller":     principal.Caller,
		"principal.request_id": principal.RequestID,
	} {
		if strings.TrimSpace(value) == "" {
			return fmt.Errorf("%s is required", field)
		}
	}
	return nil
}

func validateAuthorizationCommand(command AuthorizationCommand) error {
	for field, value := range map[string]string{
		"decision_type_id": command.DecisionTypeID,
		"operation":        command.Operation,
		"scope":            command.Scope,
		"subject_ref":      command.SubjectRef,
		"resource_ref":     command.ResourceRef,
	} {
		if strings.TrimSpace(value) == "" {
			return fmt.Errorf("authorization command: %s is required", field)
		}
	}
	return nil
}

func (s *AuthorizationService) loadTrustedFacts(ctx context.Context, request AuthorizationFactContext, definitions map[string]FactDefinition) (map[string]any, map[string]FactSource, error) {
	providers := append([]AuthorizationFactProvider(nil), s.FactProviders...)
	// Validate interface values before sorting: a nil provider would otherwise
	// panic when the sort comparator calls Name().
	for _, provider := range providers {
		if provider == nil {
			return nil, nil, errors.New("authorization fact provider has no name")
		}
	}
	sort.Slice(providers, func(i, j int) bool { return providers[i].Name() < providers[j].Name() })
	facts := make(map[string]any)
	provenance := make(map[string]FactSource)
	providerNames := map[string]bool{}
	factOwners := map[string]string{}
	for _, provider := range providers {
		if provider == nil || strings.TrimSpace(provider.Name()) == "" {
			return nil, nil, errors.New("authorization fact provider has no name")
		}
		name := provider.Name()
		if providerNames[name] {
			return nil, nil, fmt.Errorf("duplicate authorization fact provider %q", name)
		}
		providerNames[name] = true
		keys := provider.FactKeys()
		if len(keys) == 0 {
			return nil, nil, fmt.Errorf("authorization fact provider %q declares no fact keys", name)
		}
		providerKeys := map[string]bool{}
		for _, key := range keys {
			if strings.TrimSpace(key) == "" || providerKeys[key] {
				return nil, nil, fmt.Errorf("authorization fact provider %q declares an empty or duplicate fact key %q", name, key)
			}
			providerKeys[key] = true
		}
		if err := validateAuthorizationFactKeys(definitions, keys); err != nil {
			return nil, nil, fmt.Errorf("authorization fact provider %q: %w", name, err)
		}
		for _, key := range keys {
			if definitions[key].Owner != name {
				return nil, nil, fmt.Errorf("authorization fact provider %q does not own registered fact %q (owner %q)", name, key, definitions[key].Owner)
			}
		}
		for _, key := range keys {
			if previous, exists := factOwners[key]; exists {
				return nil, nil, fmt.Errorf("authorization fact %q is declared by both %q and %q", key, previous, name)
			}
			factOwners[key] = name
		}
		stageName := "fact_provider." + name
		stageStarted := authorizationStageStart(s.database(), stageName)
		provided, sourceRef, err := provider.LoadAuthorizationFacts(ctx, request)
		authorizationStageEnd(ctx, s.database(), stageName, stageStarted, err)
		if err != nil {
			return nil, nil, fmt.Errorf("authorization fact provider %q: %w", name, err)
		}
		if len(provided) > 0 && strings.TrimSpace(sourceRef) == "" {
			return nil, nil, fmt.Errorf("authorization fact provider %q returned facts without a source reference", name)
		}
		for key, value := range provided {
			if factOwners[key] != name {
				return nil, nil, fmt.Errorf("authorization fact provider %q returned undeclared fact %q", name, key)
			}
			if _, exists := facts[key]; exists {
				return nil, nil, fmt.Errorf("multiple authorization fact providers returned %q", key)
			}
			facts[key] = value
			provenance[key] = FactSource{Provider: name, SourceRef: sourceRef}
		}
	}
	return facts, provenance, nil
}

func (s *AuthorizationService) audit(ctx context.Context, principal AuthorizationPrincipal, command AuthorizationCommand, request AuthorizationRequest, ruleSet RuleSet, decision AuthorizationDecision, facts map[string]any, provenance map[string]FactSource) (int64, error) {
	requestSnapshot := map[string]any{
		"principal":         principal,
		"command":           command,
		"resolved_subject":  request.Subject,
		"resolved_resource": request.Resource,
		"selected_policy":   map[string]any{"policy_id": ruleSet.PolicyID, "version": ruleSet.PolicyVersion},
		"selected_rule_set": map[string]any{"rule_set_id": ruleSet.RuleSetID, "version": ruleSet.Version},
	}
	requestRaw, err := json.Marshal(requestSnapshot)
	if err != nil {
		return 0, fmt.Errorf("encode authorization request snapshot: %w", err)
	}
	factsRaw, err := json.Marshal(facts)
	if err != nil {
		return 0, fmt.Errorf("encode authorization facts snapshot: %w", err)
	}
	provenanceRaw, err := json.Marshal(provenance)
	if err != nil {
		return 0, fmt.Errorf("encode authorization fact provenance: %w", err)
	}
	matchedRaw, err := json.Marshal(decision.MatchedRuleIDs)
	if err != nil {
		return 0, fmt.Errorf("encode matched rules: %w", err)
	}
	missingRaw, err := json.Marshal(decision.MissingContext)
	if err != nil {
		return 0, fmt.Errorf("encode missing context: %w", err)
	}

	var id int64
	db := s.database()
	if db == nil {
		return 0, errors.New("authorization audit database is unavailable")
	}
	err = db.QueryRowContext(ctx, `
		INSERT INTO public.policy_authorization_decisions (
			correlation_id, actor_kind, actor_id, caller,
			decision_type_id, operation, scope,
			subject_kind, subject_id, resource_type, resource_id,
			policy_id, policy_version, rule_set_id, rule_set_version,
			outcome, matched_rule_ids, missing_context, rationale,
			request_snapshot, facts_snapshot, fact_provenance
		) VALUES (
			$1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,
			$16,$17::jsonb,$18::jsonb,$19,$20::jsonb,$21::jsonb,$22::jsonb
		) RETURNING id
	`, principal.RequestID, principal.Kind, principal.ID, principal.Caller,
		command.DecisionTypeID, command.Operation, command.Scope,
		request.Subject.Kind, request.Subject.ID, request.Resource.Type, request.Resource.ID,
		ruleSet.PolicyID, ruleSet.PolicyVersion, ruleSet.RuleSetID, ruleSet.Version,
		decision.Outcome, string(matchedRaw), string(missingRaw), decision.Rationale,
		string(requestRaw), string(factsRaw), string(provenanceRaw)).Scan(&id)
	if err != nil {
		return 0, err
	}
	return id, nil
}

func (s *AuthorizationService) database() *sql.DB {
	if s == nil {
		return nil
	}
	if s.DB != nil {
		return s.DB
	}
	return nil
}

func loadAuthorizationFactDefinitions(ctx context.Context, db *sql.DB) (map[string]FactDefinition, error) {
	if db == nil {
		return nil, errors.New("authorization Fact Registry database is unavailable")
	}
	rows, err := db.QueryContext(ctx, `
		SELECT fact_key, value_type, description, owner, normative_status
		FROM public.policy_registry_fact_definitions
		WHERE status = 'active'
		ORDER BY fact_key
	`)
	if err != nil {
		return nil, fmt.Errorf("load active authorization Fact Registry definitions: %w", err)
	}
	defer rows.Close()
	definitions := make(map[string]FactDefinition)
	for rows.Next() {
		var definition FactDefinition
		if err := rows.Scan(&definition.Key, &definition.ValueType, &definition.Description, &definition.Owner, &definition.NormativeStatus); err != nil {
			return nil, fmt.Errorf("scan authorization Fact Registry definition: %w", err)
		}
		if err := validateFactDefinition(definition); err != nil {
			return nil, fmt.Errorf("invalid authorization Fact Registry definition: %w", err)
		}
		if _, exists := definitions[definition.Key]; exists {
			return nil, fmt.Errorf("duplicate authorization Fact Registry definition %q", definition.Key)
		}
		definitions[definition.Key] = definition
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate authorization Fact Registry definitions: %w", err)
	}
	return definitions, nil
}

func validateAuthorizationFactKeys(definitions map[string]FactDefinition, keys []string) error {
	for _, key := range keys {
		definition, ok := definitions[key]
		if !ok {
			return fmt.Errorf("policy fact %q is not registered in the active Fact Registry", key)
		}
		if definition.NormativeStatus != "approved" {
			return fmt.Errorf("policy fact %q is not normatively approved (status %q)", key, definition.NormativeStatus)
		}
	}
	return nil
}

func validateAuthorizationFacts(definitions map[string]FactDefinition, facts map[string]any) error {
	for key, value := range facts {
		definition, ok := definitions[key]
		if !ok {
			return fmt.Errorf("policy fact %q is not registered in the active Fact Registry", key)
		}
		if err := validateFactValue(definition, value); err != nil {
			return err
		}
	}
	return nil
}
