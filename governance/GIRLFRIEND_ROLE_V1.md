# Girlfriend role — Organization v4 / Policy v7

This change adds `girlfriend` as an ordinary dynamic SisFlow AI role. It does not
change model routing: an active model/provider assignment must be configured
through the existing `ai_role_model_assignments` catalog.

The role receives only inter-role communication and its own assignment
execution/review permissions. It does not receive `directive.issue` or
`assignment.create`. The published Policy Graph remains authoritative; the
`ai_roles.permissions` array is not a substitute for Policy evaluation.

## Publication and rollout

1. Apply `db/migrations/20261214_01_register_girlfriend_role.sql` after the
   existing 20261213 migrations.
2. Assign a model to `girlfriend` using the existing role/model/provider catalog.
3. Set active Governance graph selection to Organization v4, Policy v7,
   Workflow v3.
4. Run `go run ./cmd/governance-bootstrap` to publish the new immutable graph
   versions, then restart SisFlow.
5. Create new processes after publication. Existing processes remain pinned to
   their original graph versions unless explicitly reauthorized by an authorized
   initiator.

The graph files and role catalog seed are included here. This patch does not
claim to change the existing Dispatch worker or its conversation lifecycle.
Those runtime changes require a separate implementation and integration test;
no test results are asserted by this artifact.
