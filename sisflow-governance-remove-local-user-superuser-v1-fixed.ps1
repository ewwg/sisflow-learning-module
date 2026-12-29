# SisFlow Governance: remove local-user / owner-superuser from active authorization.
# Run from the repository root in PowerShell. This edits only current source files,
# creates policy-v22.example.json, and does not touch PostgreSQL or historical data.

$ErrorActionPreference = "Stop"
$Utf8NoBom = New-Object System.Text.UTF8Encoding($false)
$script:PendingWrites = [ordered]@{}

function Read-RepoFile([string]$Path) {
    if (-not (Test-Path -LiteralPath $Path)) { throw "Required file not found: $Path" }
    $content = [System.IO.File]::ReadAllText((Resolve-Path -LiteralPath $Path), [System.Text.Encoding]::UTF8)
    # Normalize checkout line endings before exact source-block validation.
    return $content.Replace("`r`n", "`n").Replace("`r", "`n")
}
function Write-RepoFile([string]$Path, [string]$Content) {
    # Stage changes in memory; no repository file is written until every
    # expected source block has matched successfully.
    $script:PendingWrites[$Path] = $Content
}
function Replace-Exact([string]$Content, [string]$Old, [string]$New, [int]$Expected = 1, [string]$Label = "replacement") {
    $count = ([regex]::Matches($Content, [regex]::Escape($Old))).Count
    if ($count -ne $Expected) { throw "$Label expected $Expected occurrence(s), found $count. No write performed for this file." }
    return $Content.Replace($Old, $New)
}
function Replace-Regex([string]$Content, [string]$Pattern, [string]$New, [int]$Expected = 1, [string]$Label = "regex replacement") {
    $count = ([regex]::Matches($Content, $Pattern)).Count
    if ($count -ne $Expected) { throw "$Label expected $Expected match(es), found $count. No write performed for this file." }
    return [regex]::Replace($Content, $Pattern, [System.Text.RegularExpressions.MatchEvaluator]{ param($m) $New })
}

# 1. Create immutable Governance Policy Graph v22 from v21, dropping only the
# 56 explicit owner-superuser grants. The original v21 file remains untouched.
$policyPath = "governance/examples/v1/policy-v21.example.json"
if (Test-Path -LiteralPath "governance/examples/v1/policy-v22.example.json") {
    throw "Target policy-v22.example.json already exists; refusing to overwrite it."
}
$policy = (Read-RepoFile $policyPath) | ConvertFrom-Json
if ($policy.graph_id -ne "sisflow-ai-governance-policy" -or $policy.version -ne 21 -or @($policy.rules).Count -ne 240) {
    throw "Expected sisflow-ai-governance-policy@21 with exactly 240 rules."
}
$removed = @($policy.rules | Where-Object { $_.subject_role -eq "owner-superuser" })
$kept = @($policy.rules | Where-Object { $_.subject_role -ne "owner-superuser" })
if ($removed.Count -ne 56 -or $kept.Count -ne 184) {
    throw "Policy v22 invariant failed: removed=$($removed.Count), retained=$($kept.Count); expected 56/184."
}
$policy.version = 22
$policy.rules = $kept
$policyJson = ConvertTo-Json -InputObject $policy -Depth 100
Write-RepoFile "governance/examples/v1/policy-v22.example.json" $policyJson

# 2. Remove the special principal kind and service-subject bypass from all
# Governance AuthorizationService resolvers.
$path = "internal/ai/governance_process_authorization.go"
$c = Read-RepoFile $path

$c = Replace-Regex $c '(?s)// governanceLocalUserRoleAttributes returns.*?\n}\n\ntype governanceProcessReadAuthorizer struct' `
    'type governanceProcessReadAuthorizer struct' 1 "remove local-user role snapshot helper"

$c = Replace-Exact $c @'
	switch strings.TrimSpace(actorID) {
	case "local-user":
		return "governance_local_user"
	case governanceDeadlineWorkerPrincipal:
'@ @'
	switch strings.TrimSpace(actorID) {
	case governanceDeadlineWorkerPrincipal:
'@ 1 "remove local-user principal-kind mapping"

$c = Replace-Exact $c '(principal.Kind != "governance_participant" && principal.Kind != "governance_local_user")' `
    '(principal.Kind != "governance_participant")' 2 "pre-start and process resolver principal guards"

$preStartReplacement = "`tresolved, err := (governance.AuthorityEngine{}).ResolvePrincipal(org, principal.ID, " + '"workflow."+pin.WorkflowID)'
$c = Replace-Regex $c '(?s)\tif principal\.Kind == "governance_local_user" \{\n.*?\n\t\}\n\tresolved, err := \(governance\.AuthorityEngine\{\}\)\.ResolvePrincipal\(org, principal\.ID, "workflow\."\+pin\.WorkflowID\)' `
    $preStartReplacement 1 "remove pre-start local-user subject"

$c = Replace-Exact $c @'
	// owner-superuser is a trusted local-user privilege, not a participant role.
	// Publish an explicit false fact so Registry rules can distinguish a normal
	// participant from an unknown subject.
	attributes["subject.role.owner-superuser"] = false
'@ "" 1 "remove pre-start owner-superuser fact"

$c = Replace-Exact $c '(principal.Kind != "governance_participant" && principal.Kind != "governance_local_user" && principal.Kind != "governance_system")' `
    '(principal.Kind != "governance_participant" && principal.Kind != "governance_system")' 1 "interaction resolver principal guard"

$c = Replace-Regex $c '(?s)\tif principal\.Kind == "governance_local_user" \{\n.*?\n\t\}\n\tif principal\.Kind == "governance_system" \{' `
    "`tif principal.Kind == `"governance_system`" {" 1 "remove interaction local-user subject"

$c = Replace-Exact $c '"subject.role.owner-superuser": false, ' "" 1 "remove system owner-superuser fact"

$c = Replace-Exact $c @'
	// owner-superuser is reserved for the trusted local-user principal.
	// An explicit false prevents an unresolved allow rule for ordinary actors.
	attrs["subject.role.owner-superuser"] = false
'@ "" 1 "remove interaction owner-superuser fact"


$processReplacement = "`tresource := " + '"workflow." + process.GraphID'
$c = Replace-Regex $c '(?s)\tif principal\.Kind == "governance_local_user" \{\n.*?\n\t\}\n\tresource := "workflow\."\s*\+\s*process\.GraphID' `
    $processReplacement 1 "remove process local-user subject"

$c = Replace-Exact $c @'
	// owner-superuser is reserved for the trusted local-user principal.
	// Keep it explicitly false for every ordinary Governance participant.
	attributes["subject.role.owner-superuser"] = false
'@ "" 1 "remove process owner-superuser fact"

Write-RepoFile $path $c

# 3. Remove the legacy parity-only Owner exception for assignments created by
# local-user. It was never a Registry grant, but it encoded the retired principal.
$path = "internal/ai/governance_tools.go"
$c = Read-RepoFile $path
$oldLegacyComment = @'
	// Process reads are limited to the active assignee, the assignment
	// initiator, or the Owner reviewer when local-user initiated the assignment.
'@
$newLegacyComment = @'
	// Process reads are limited to the active assignee, the assignment initiator,
	// or the process initiator when resolved by the pinned Organization Graph.
'@
$c = Replace-Exact $c $oldLegacyComment $newLegacyComment 1 "legacy parity comment"
$c = Replace-Exact $c 'var assigned, initiated, localInitiated, processInitiator bool' `
    'var assigned, initiated, processInitiator bool' 1 "legacy parity variables"
$c = Replace-Exact $c @'
		  EXISTS (
		    SELECT 1 FROM public.governance_assignments
		    WHERE process_id=$1::uuid AND created_by='local-user'
		  ),
'@ "" 1 "remove local-user-created assignment query"
$c = Replace-Exact $c '`, p.ID, actor).Scan(&assigned, &initiated, &localInitiated, &processInitiator)' `
    '`, p.ID, actor).Scan(&assigned, &initiated, &processInitiator)' 1 "remove local-user parity scan"
$c = Replace-Regex $c '(?s)\tif !assigned && !initiated && localInitiated \{\n.*?\n\t\}\n' "" 1 "remove local-user Owner parity exception"
Write-RepoFile $path $c

# 4. Replace the former positive local-user E2E workflow with an explicit
# fail-closed assertion. Storage fixture values named local-user elsewhere in
# tests remain untouched; they are not authenticated Governance principals.
$path = "internal/ai/governance_authorization_lifecycle_postgres_e2e_test.go"
$c = Read-RepoFile $path
$c = Replace-Exact $c `
    'var mainProcessID, rejectedProcessID, reauthorizedProcessID, localUserProcessID, directiveID, assignmentID, localUserDirectiveID, localUserAssignmentID string' `
    'var mainProcessID, rejectedProcessID, reauthorizedProcessID, directiveID, assignmentID string' 1 "lifecycle test variables"
$c = Replace-Exact $c @'
		for _, aid := range []string{assignmentID, localUserAssignmentID} {
			if aid == "" || aid == assignmentID {
				continue
			}
			_, _ = db.ExecContext(cleanCtx, `DELETE FROM public.governance_assignment_dispatch_events WHERE assignment_id=$1::uuid`, aid)
			_, _ = db.ExecContext(cleanCtx, `DELETE FROM public.governance_assignment_dispatch WHERE assignment_id=$1::uuid`, aid)
			_, _ = db.ExecContext(cleanCtx, `DELETE FROM public.governance_assignment_events WHERE assignment_id=$1::uuid`, aid)
			_, _ = db.ExecContext(cleanCtx, `DELETE FROM public.governance_assignment_schedule_slots WHERE assignment_id=$1::uuid`, aid)
			_, _ = db.ExecContext(cleanCtx, `DELETE FROM public.governance_assignments WHERE id=$1::uuid`, aid)
		}
'@ '' 1 "remove retired assignment cleanup loop"
$c = Replace-Exact $c 'for _, did := range []string{directiveID, localUserDirectiveID} {' `
    'for _, did := range []string{directiveID} {' 1 "lifecycle directive cleanup"
$c = Replace-Exact $c 'for _, processID := range []string{mainProcessID, rejectedProcessID, reauthorizedProcessID, localUserProcessID} {' `
    'for _, processID := range []string{mainProcessID, rejectedProcessID, reauthorizedProcessID} {' 1 "lifecycle process cleanup"

$oldBlock = @'
	// The trusted Governance/API principal is distinct from Owner and sissy.
	// It is server-injected as local-user and receives its own Registry subject kind.
	localUserProcess, localErr := runtime.Store.StartProcessWithAuthority(ctx, workflowID, workflowVersion,
		organizationID, organizationVersion, policyID, policyVersion, "local-user",
		map[string]any{"purpose": "Stage 6.7 local-user API principal E2E", "test_suffix": suffix})
	if localErr != nil {
		t.Fatalf("start process as trusted local-user: %v", localErr)
	}
	localUserProcessID = localUserProcess.ID
	localUserProcess, localErr = runtime.Store.AdvanceProcessWithAuthority(ctx, localUserProcess.ID, "local-user", "workflow.advance", nil)
	if localErr != nil {
		t.Fatalf("advance process as trusted local-user: %v", localErr)
	}
	localUserProcess, localErr = runtime.Store.DecideAnalysis(ctx, localUserProcess.ID, "local-user", true, "E2E trusted local-user analysis decision")
	if localErr != nil {
		t.Fatalf("record analysis decision as trusted local-user: %v", localErr)
	}
	localUserDirective, localErr := runtime.Store.CreateDirective(ctx, localUserProcess.ID, "local-user", "Local-user E2E directive "+suffix, "Verify trusted local-user Registry authorization.")
	if localErr != nil {
		t.Fatalf("create directive as trusted local-user: %v", localErr)
	}
	localUserDirectiveID = localUserDirective.ID
	localUserAssignment, localErr := runtime.Store.CreateAssignmentWithExecution(ctx, localUserDirective.ID, "local-user", "trainer",
		"Local-user E2E assignment "+suffix, "Verify trusted local-user assignment authorization.", nil)
	if localErr != nil {
		t.Fatalf("create assignment as trusted local-user: %v", localErr)
	}
	localUserAssignmentID = localUserAssignment.ID
'@
$newBlock = @'
	// local-user is a storage key in legacy rows, not a Governance participant
	// or a trusted API principal. It must not be able to start a new process.
	if _, localErr := runtime.Store.StartProcessWithAuthority(ctx, workflowID, workflowVersion,
		organizationID, organizationVersion, policyID, policyVersion, "local-user",
		map[string]any{"purpose": "Stage 6.7 retired local-user principal denial E2E", "test_suffix": suffix}); localErr == nil {
		t.Fatal("retired local-user identifier unexpectedly started a Governance process")
	}
'@
$c = Replace-Exact $c $oldBlock $newBlock 1 "replace local-user positive E2E"

$c = Replace-Exact $c 'if startObservations != 4 || distinctStartProcesses != 4 || brokenStartAuditLinks != 0 {' `
    'if startObservations != 3 || distinctStartProcesses != 3 || brokenStartAuditLinks != 0 {' 1 "workflow start count condition"
$c = Replace-Exact $c 'workflow.start observations=%d want=4 distinct_processes=%d want=4 broken_audit_links=%d want=0' `
    'workflow.start observations=%d want=3 distinct_processes=%d want=3 broken_audit_links=%d want=0' 1 "workflow start count message"
$c = Replace-Exact $c 'AND p.process_id IN ($1::uuid,$2::uuid,$3::uuid,$4::uuid)' `
    'AND p.process_id IN ($1::uuid,$2::uuid,$3::uuid)' 1 "workflow start SQL placeholders"
$c = Replace-Exact $c 'mainProcess.ID, rejectedProcess.ID, reauthProcess.ID, localUserProcessID).Scan(&startObservations, &distinctStartProcesses, &brokenStartAuditLinks)' `
    'mainProcess.ID, rejectedProcess.ID, reauthProcess.ID).Scan(&startObservations, &distinctStartProcesses, &brokenStartAuditLinks)' 1 "workflow start count args"
$c = Replace-Exact $c "AND process_id IN (`$1::uuid,`$2::uuid,`$3::uuid)" `
    "AND process_id IN (`$1::uuid,`$2::uuid)" 1 "analysis decision SQL placeholders"
$c = Replace-Exact $c "details->'attributes'->>'approved'=`$4" "details->'attributes'->>'approved'=`$3" 1 "analysis decision approved placeholder"
$c = Replace-Exact $c 'mainProcess.ID, rejectedProcess.ID, localUserProcessID, approved).Scan(&count)' `
    'mainProcess.ID, rejectedProcess.ID, approved).Scan(&count)' 1 "analysis decision count args"
$c = Replace-Exact $c 'WHERE p.process_id IN ($1::uuid,$2::uuid,$3::uuid,$4::uuid)' `
    'WHERE p.process_id IN ($1::uuid,$2::uuid,$3::uuid)' 1 "audit link SQL placeholders"
$c = Replace-Exact $c 'mainProcess.ID, rejectedProcess.ID, reauthProcess.ID, localUserProcessID).Scan(&brokenLinks)' `
    'mainProcess.ID, rejectedProcess.ID, reauthProcess.ID).Scan(&brokenLinks)' 1 "audit link count args"
$c = Replace-Exact $c 'WHERE process_id IN ($1::uuid,$2::uuid,$3::uuid,$4::uuid)' `
    'WHERE process_id IN ($1::uuid,$2::uuid,$3::uuid)' 1 "duplicate audit SQL placeholders"
$c = Replace-Exact $c ') duplicates`, mainProcess.ID, rejectedProcess.ID, reauthProcess.ID, localUserProcessID).Scan(&duplicateIDs)' `
    ') duplicates`, mainProcess.ID, rejectedProcess.ID, reauthProcess.ID).Scan(&duplicateIDs)' 1 "duplicate audit count args"
Write-RepoFile $path $c

# 5. Update the governance configuration note so it no longer documents the
# retired trusted local-user / owner-superuser model.
$path = "governance/CONFIGURATION.md"
$c = Read-RepoFile $path
$c = Replace-Exact $c @'
It also defines the separate trusted `local-user` / `owner-superuser` Governance API
principal. `local-user` is server-injected by the trusted local API and is not an
Organization participant, Owner AI role, or the human learner `sissy`.
'@ @'
The Governance API does not introduce a synthetic participant or service identity
for human operators. Mutating API requests require an explicitly configured
server-trusted Governance participant; absent that identity, the API fails closed.
The `local-user` value may remain in legacy storage and audit rows, but it is not
a valid participant or authorization principal for new Governance operations.
'@ 1 "remove retired principal documentation"
$c += @'

## Policy Graph v22 and Registry Rule Set v8 — removal of synthetic superuser

Policy Graph v22 removes the 56 global `owner-superuser` grants. It retains the
184 participant/system rules from Policy Graph v21, including the narrow
`governance-deadline-worker` escalation permission. Registry Rule Set v8 is
derived from the published v22 graph and removes the corresponding normalized
rules while retaining all other rule definitions and their relative order.
The v21 → Rule Set v7 pin and all earlier process pins remain immutable. No
historical process, decision, event, or audit row is rewritten.

`local-user` is not an Organization participant and is no longer accepted as a
Governance authorization principal. The value may still appear in legacy
`created_by`, `user_id`, conversation, or notification storage fields; those
separate storage semantics are not changed by this authorization release.
'@
Write-RepoFile $path $c

foreach ($entry in $script:PendingWrites.GetEnumerator()) {
    $fullPath = Join-Path (Get-Location) $entry.Key
    $parent = Split-Path -Parent $fullPath
    if (-not (Test-Path -LiteralPath $parent)) { throw "Target directory not found: $parent" }
    $output = ([string]$entry.Value).Replace("`r`n", "`n").Replace("`r", "`n").Replace("`n", [Environment]::NewLine)
    [System.IO.File]::WriteAllText($fullPath, $output, $Utf8NoBom)
}

Write-Host "Prepared Policy Graph v22 (184 rules) and updated Governance authorization sources."
Write-Host "Files written: $($script:PendingWrites.Count)"
Write-Host "Next: set config.json Governance policy version to 22, run governance-bootstrap, then apply migration 20261229_01_governance_remove_local_user_superuser.sql."
