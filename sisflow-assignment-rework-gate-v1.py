from pathlib import Path

ROOT = Path.cwd()

def replace_once(path, old, new):
    p = ROOT / path
    data = p.read_text(encoding='utf-8')
    count = data.count(old)
    if count != 1:
        raise SystemExit(f'{path}: expected one match, got {count}: {old[:160]!r}')
    p.write_text(data.replace(old, new, 1), encoding='utf-8', newline='\n')
    print('UPDATED', path)

replace_once('internal/governance/assignments.go',
'''\tif dispatchStatus != "awaiting_user" {
\t\treturn Assignment{}, fmt.Errorf("assignment dispatch is %s; it cannot be started from this state", dispatchStatus)
\t}''',
'''\tif dispatchStatus != "awaiting_user" && dispatchStatus != "awaiting_rework" {
\t\treturn Assignment{}, fmt.Errorf("assignment dispatch is %s; it cannot be started from this state", dispatchStatus)
\t}''')

replace_once('internal/governance/assignments.go',
'''UPDATE public.governance_assignment_dispatch SET status='pending',available_at=now(),locked_until=NULL,last_error=NULL,updated_at=now() WHERE assignment_id=$1::uuid AND status='awaiting_user'`, a.ID)''',
'''UPDATE public.governance_assignment_dispatch SET status='pending',available_at=now(),locked_until=NULL,last_error=NULL,updated_at=now() WHERE assignment_id=$1::uuid AND status IN ('awaiting_user','awaiting_rework')`, a.ID)''')

replace_once('internal/governance/assignments.go',
'''func restartAssignmentDispatchCycleTx(ctx context.Context, tx *sql.Tx, assignmentID, reason string) error {
\tvar previousExecutionID, nextExecutionID string''',
'''func assignmentRestartDispatchStatus(reason string) string {
\tif reason == "return" {
\t\treturn "awaiting_rework"
\t}
\treturn "awaiting_user"
}

func restartAssignmentDispatchCycleTx(ctx context.Context, tx *sql.Tx, assignmentID, reason string) error {
\tvar previousExecutionID, nextExecutionID string''')

replace_once('internal/governance/assignments.go',
'''UPDATE public.governance_assignment_dispatch
\t\tSET status='awaiting_user', execution_id=gen_random_uuid(), attempts=0,
\t\t    available_at=now(), locked_until=NULL, last_error=NULL, updated_at=now()
\t\tWHERE assignment_id=$1::uuid RETURNING execution_id::text`, assignmentID).Scan(&nextExecutionID)''',
'''UPDATE public.governance_assignment_dispatch
\t\tSET status=$2, execution_id=gen_random_uuid(), attempts=0,
\t\t    available_at=now(), locked_until=NULL, last_error=NULL, updated_at=now()
\t\tWHERE assignment_id=$1::uuid RETURNING execution_id::text`, assignmentID, assignmentRestartDispatchStatus(reason)).Scan(&nextExecutionID)''')

replace_once('internal/governance/assignment_execution_cycle_test.go',
'''mock.ExpectQuery(regexp.QuoteMeta(`UPDATE public.governance_assignment_dispatch
\t\tSET status='awaiting_user', execution_id=gen_random_uuid(), attempts=0,
\t\t    available_at=now(), locked_until=NULL, last_error=NULL, updated_at=now()
\t\tWHERE assignment_id=$1::uuid RETURNING execution_id::text`)).
\t\tWithArgs("assignment-1").''',
'''mock.ExpectQuery(regexp.QuoteMeta(`UPDATE public.governance_assignment_dispatch
\t\tSET status=$2, execution_id=gen_random_uuid(), attempts=0,
\t\t    available_at=now(), locked_until=NULL, last_error=NULL, updated_at=now()
\t\tWHERE assignment_id=$1::uuid RETURNING execution_id::text`)).
\t\tWithArgs("assignment-1", "awaiting_rework").''')

replace_once('internal/governance/assignment_execution_cycle_test.go',
'''func TestRestartAssignmentDispatchCycleAllocatesFreshExecutionID(t *testing.T) {''',
'''func TestAssignmentRestartDispatchStatusSeparatesReturnFromResolution(t *testing.T) {
\tif got := assignmentRestartDispatchStatus("return"); got != "awaiting_rework" {
\t\tt.Fatalf("return must wait for an explicit rework start, got %q", got)
\t}
\tfor _, reason := range []string{"resolve_blocker", "resolve_clarification"} {
\t\tif got := assignmentRestartDispatchStatus(reason); got != "awaiting_user" {
\t\t\tt.Fatalf("%s must preserve the normal start gate, got %q", reason, got)
\t\t}
\t}
}

func TestRestartAssignmentDispatchCycleAllocatesFreshExecutionID(t *testing.T) {''')

replace_once('internal/ai/governance_tools.go',
'''[]string{"start_process", "create_directive", "create_assignment", "assignment_action", "advance_process", "reauthorize_process_policy", "read_process", "read_process_events", "send_message", "send_request", "send_recommendation", "open_consultation", "submit_report", "list_interactions", "read_interaction"}''',
'''[]string{"start_process", "create_directive", "create_assignment", "assignment_action", "start_assignment", "advance_process", "reauthorize_process_policy", "read_process", "read_process_events", "send_message", "send_request", "send_recommendation", "open_consultation", "submit_report", "list_interactions", "read_interaction"}''')

replace_once('internal/ai/governance_tools.go',
'''\tcase "assignment_action":
\t\tif strings.TrimSpace(args.AssignmentID) == "" || strings.TrimSpace(args.Action) == "" {
\t\t\treturn nil, fmt.Errorf("assignment_id and action are required")
\t\t}
\t\tassignment, err := g.Store.AssignmentAction(ctx, args.AssignmentID, actor, args.Action, args.Payload)
\t\tif err != nil {
\t\t\treturn nil, err
\t\t}
\t\treturn map[string]any{"assignment": assignment, "actor_id": actor}, nil
\tcase "advance_process":''',
'''\tcase "assignment_action":
\t\tif strings.TrimSpace(args.AssignmentID) == "" || strings.TrimSpace(args.Action) == "" {
\t\t\treturn nil, fmt.Errorf("assignment_id and action are required")
\t\t}
\t\tassignment, err := g.Store.AssignmentAction(ctx, args.AssignmentID, actor, args.Action, args.Payload)
\t\tif err != nil {
\t\t\treturn nil, err
\t\t}
\t\treturn map[string]any{"assignment": assignment, "actor_id": actor}, nil
\tcase "start_assignment":
\t\tif strings.TrimSpace(args.AssignmentID) == "" {
\t\t\treturn nil, fmt.Errorf("assignment_id is required")
\t\t}
\t\tassignment, err := g.Store.StartAssignment(ctx, args.AssignmentID, actor, actor)
\t\tif err != nil {
\t\t\treturn nil, err
\t\t}
\t\treturn map[string]any{"assignment": assignment, "actor_id": actor}, nil
\tcase "advance_process":''')

replace_once('internal/ai/governance_tools.go',
'''\tcase "assignment_action":
\t\tcommands := map[string]string{''',
'''\tcase "start_assignment":
\t\treturn "assignment.start", nil
\tcase "assignment_action":
\t\tcommands := map[string]string{''')

replace_once('cmd/server/governance_ai_executor.go',
'''\treviewCtx := ai.WithGovernanceParticipant(ctx, reviewerParticipantID)
\torchestration, err := orchestrator.ChatWithDecisionAndEmbeddingForRole(reviewCtx, "local-user", role.ID, messages, ai.Decision{}, nil, "", "", 0)
\treviewCtx = ai.WithGovernanceExecutionProcess(reviewCtx, assignment.ProcessID)''',
'''\treviewCtx := ai.WithGovernanceParticipant(ctx, reviewerParticipantID)
\treviewCtx = ai.WithGovernanceExecutionProcess(reviewCtx, assignment.ProcessID)
\torchestration, err := orchestrator.ChatWithDecisionAndEmbeddingForRole(reviewCtx, "local-user", role.ID, messages, ai.Decision{}, nil, "", "", 0)''')

migration = ROOT / 'db/migrations/20261216_01_governance_assignment_rework_gate.sql'
migration.parent.mkdir(parents=True, exist_ok=True)
replace_once('internal/ai/governance_tools.go',
'''Для advance_process context является частичным обновлением контекста до проверки условия Workflow.''',
'''Возвращённое поручение не запускается автоматически: после явного решения о доработке назначенный исполнитель вызывает operation=\"start_assignment\" с assignment_id. Для advance_process context является частичным обновлением контекста до проверки условия Workflow.''')

migration.write_text("""-- Returned assignments are held until the assignee explicitly starts rework.
ALTER TABLE public.governance_assignment_dispatch
    DROP CONSTRAINT IF EXISTS governance_assignment_dispatch_status_check;

ALTER TABLE public.governance_assignment_dispatch
    ADD CONSTRAINT governance_assignment_dispatch_status_check
    CHECK (status IN (
        'pending',
        'processing',
        'awaiting_user',
        'awaiting_rework',
        'awaiting_review',
        'waiting_resolution',
        'not_dispatchable',
        'completed',
        'failed',
        'execution_started'
    ));
""", encoding='utf-8', newline='\n')
print('CREATED db/migrations/20261216_01_governance_assignment_rework_gate.sql')
