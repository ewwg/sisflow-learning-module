# SisFlow Authority Engine v1

**Base:** `sisflow-learning-module-v206-2-governance-foundation.zip`
**Status:** core resolver and policy enforcement implemented; server identity bridge and persistence integration remain pending.

## Purpose

Resolve an actor's active roles from a validated Organization Graph and evaluate a command/resource request against a validated Policy Graph. This is a server-side authorization primitive, not an executor and not a data-access matrix.

## Principal resolution

`AuthorityEngine.ResolvePrincipal(org, participantID, resource)`:

1. Validates the Organization Graph.
2. Requires the participant to exist and be active.
3. Collects all active role assignments for that participant.
4. If an assignment has a non-empty `scope`, includes it only when the requested resource matches the exact scope or namespace wildcard. Empty scope is unscoped; Policy Graph rules still apply.
5. Rejects a participant with no applicable active roles.
6. Marks the resulting Principal with an unexported server-side trust marker and carries Organization Graph ID/version.

A Principal decoded from JSON or constructed by ordinary client input is untrusted. `PolicyEngine.Evaluate` returns default deny for it even if its exported fields claim `authority=superuser`.

## Superuser

Superuser is declared on a Role using `authority: "superuser"`. Validation requires:

- the role is marked `system: true`;
- at most one Superuser role exists in an Organization Graph version;
- an active Superuser assignment belongs to an active human participant.

`authority_level` remains descriptive only. It is not compared to infer permissions. Owner's Superuser authority is resolved from the Organization Graph, not from a role name or request field.

## Multiple roles

A participant may hold multiple active roles. Policy evaluation considers rules matching any resolved role. Existing priority semantics remain: highest priority wins, deny wins a tie, no match denies.

## Relationships

`reports_to`, `coordinates_with`, `delegates_to`, `owns_domain` and `assigned_to` are organizational topology. None grants permissions implicitly. Delegation semantics, inherited authority and conflict resolution are not implemented until explicitly specified.

## Current graph example

`governance/examples/v1/organization.example.json` describes the agreed initial topology:

- `local-user` as Owner / Superuser;
- AI Core reporting to Owner;
- Intervention Manager reporting to AI Core;
- Execution Layer reporting to Intervention Manager.

The example is not seeded, published or activated. It is a proposal/configuration example only. Curator, Trainer and Psychologist remain AI operating roles/modes; this graph does not assign them data visibility or command rights.

## Security and integration boundary

- No HTTP endpoint accepts Principal, roles, or authority from a client.
- The application must resolve its trusted identity (currently the single-user server identity) before calling AuthorityEngine.
- No HTTP graph-publish or process-mutation endpoint is added.
- Graph version pinning for Organization and Policy on process instances is not yet implemented.
- No role-specific data-source visibility rules are introduced.
- No Assignment executor or autonomous command execution is introduced.

## Tests

Unit tests cover active/inactive participant resolution, multiple roles, scope filtering, unknown participants, explicit Superuser constraints, client-forged Superuser rejection, multi-role policy matching and default deny.
