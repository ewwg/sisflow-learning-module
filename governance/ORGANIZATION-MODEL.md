# SisFlow Organization Graph — department model

## Compatibility

Organization Graph v1 remains backward compatible. The optional `departments` collection introduces first-class organizational units without changing existing participant, role, assignment, or relationship semantics.

Each department has: `id`, `name`, optional `description`, `head_participant_id`, `head_role_id`, optional `parent_department_id`, `member_participant_ids`, and `status`. Validation checks unique department IDs, participant and role references, active head-role assignment, head membership, parent references, and parent cycles.

Departments are not AI participants and are not roles. A participant may hold a role while belonging to an organizational department. Reporting relationships remain explicit participant relationships.

## Methodology Department

The v5 graph adds `methodology-head` as a distinct agent participant and `methodology_head` as a distinct role. The department head reports to Owner; Owner delegates the `department.methodology` scope. The role has authority level 60, matching peer functional leadership roles; it does not gain authority over Curator, Trainer, Psychologist, Content Provider, or Подружка.

The initial membership contains only the head because the source v4 graph did not define department staff. No other departments are fabricated.

## Authority boundary

The head may organize the Methodology Department, set methodological standards, review programs and learning materials, and assign executors within that department. System-wide educational methodology changes are proposals to Owner, not unilateral decisions. Owner retains explicit higher-priority permissions and an override command. The new methodology commands are `contract_only` until runtime handlers are implemented.


## Complete four-department structure (v6)

The agreed structure consists of four peer departments, each with its own head reporting directly to Owner: Отдел режима и контроля, Методологический отдел, Профильный блок, and Административный аппарат. No intermediate management tier is introduced, and department heads do not exercise administrative authority over one another.

### Отдел режима и контроля

The head independently conducts planned and unplanned inspections throughout SisFlow; requests information from any department; requests explanations; records violations; and independently reviews and sanctions every violation covered by the Code of Violations. The Code defines the available sanctions (including remark, warning, reprimand, fine, and temporary privilege restriction); the list is not closed in this graph. The head may cancel, soften, replace, or review sanctions and may apply temporary restrictions within the Code, including pending review of a serious incident. A violation not covered by the Code is recorded and reported to Owner; the head does not invent new violation categories or sanctions. The head may propose amendments to the Code, which take effect only after Owner approval.

### Профильный блок

Coordinates education, appearance and aesthetics, practical skills, psychological support, and the medical direction.

### Административный аппарат

Maintains documents, appointments, notifications, records, and reporting.

### Authority boundary

Each head acts only within the assigned department remit. All four heads report directly to Owner. There are no department-to-department reporting lines or cross-department administrative powers. Owner retains the right to intervene in any department decision.


## Organizational regulations

The agreed organizational decisions are documented as separate regulations:

- `organization/01-organization-charter.md` — General Regulation on SisFlow Organization.
- `organization/02-methodology-department.md` — Regulation on the Methodology Department.
- `organization/03-regime-control-department.md` — Regulation on the Regime and Control Department.
- `organization/04-profile-block.md` — Regulation on the Profile Block.
- `organization/05-administrative-apparatus.md` — Regulation on the Administrative Apparatus.

The Interdepartmental Cooperation Regulation is intentionally not included in this set: its content remains open for discussion and is not represented as an approved document.
