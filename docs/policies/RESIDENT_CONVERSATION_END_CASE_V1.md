# Policy Engine E2E case: resident asks to end a conversation

**Policy:** `resident-conversation-end`  
**Rule Set:** `resident-conversation-end.default`  
**Decision type:** `conversation.end`  
**Scope:** `conversation.end`

## Purpose

Verify the complete policy decision used when a resident asks the Trainer to end an active conversation and the resident's current mode explicitly does not permit exit.

This case tests a policy refusal. It does not disable the browser's ability to close, navigate away from, or otherwise leave the application.

## Authoritative input

The server-maintained `resident_policy_context` row for the resident and the active representative role must contain:

```json
{
  "resident.exit_allowed": false,
  "representative.can_end_contact": true,
  "access.exit_allowed": true,
  "procedures.blocking_contact": false
}
```

The values are supplied by trusted server-side domain logic or an explicitly authorized Owner operation. They must not be inferred from chat text, the LLM, or the existence of a Governance assignment.

## Expected evaluation

1. `end-denied-resident-mode` matches because `resident.exit_allowed == false`.
2. The engine returns `not_allowed`.
3. `matched_rule_ids` contains exactly `end-denied-resident-mode`.
4. The rationale is `Текущий режим резидента не допускает выход из контакта.`
5. The decision audit stores policy version, Rule Set version, decision type, resident, representative role, conversation, source message, context snapshot, matched rule and rationale.
6. The conversation remains `active`; a denied request is not a terminal lifecycle transition.
7. The Trainer explains the decision and continues the conversation without claiming that the request was accepted.

## Other branches covered by the test

- all four facts satisfy the allow rule → `allowed`;
- representative authority is false → `not_allowed`;
- access exit is false → `not_allowed`;
- a blocking procedure is true → `not_allowed`;
- a required fact is missing and no denial rule matches → `indeterminate`;
- no facts are available → `indeterminate`.

A known explicit denial is decisive even if unrelated facts are absent. Missing data must never be converted into a fabricated denial or an implicit allow.

## Test

```powershell
go test ./internal/policy -run 'TestResidentConversationEndPolicyCase|TestResidentModeDenialWinsWithOtherFactsMissing' -count=1
```

The test exercises the Policy Engine rule evaluator against the same rule identities and conditions as the published v1 migration. The PostgreSQL-backed decision and audit row are covered by the existing opt-in integration test `TestPostgresConversationEndDecision`. The test does not itself exercise the Trainer message rendering or conversation close handler.

## PostgreSQL-backed run

Use a disposable active conversation and install the server-maintained fixture:

```powershell
psql "$env:DATABASE_URL" -v conversation_id="<active-conversation-uuid>" -f tests/policy/resident-conversation-end-denied-setup.sql
$env:SISFLOW_TEST_DATABASE_URL = $env:DATABASE_URL
$env:SISFLOW_POLICY_TEST_CONVERSATION_ID = "<active-conversation-uuid>"
$env:SISFLOW_POLICY_TEST_SOURCE_MESSAGE_ID = "<existing-positive-message-id>"
$env:SISFLOW_POLICY_TEST_EXPECTED_DECISION = "not_allowed"
go test ./internal/policy -run TestPostgresConversationEndDecision -count=1 -v
psql "$env:DATABASE_URL" -v conversation_id="<active-conversation-uuid>" -f tests/policy/resident-conversation-end-denied-cleanup.sql
```

The fixture overwrites the context row for the selected resident/active-role pair. Therefore it must only be used with a disposable test conversation. The cleanup script removes that fixture row; it does not restore any previous context.
