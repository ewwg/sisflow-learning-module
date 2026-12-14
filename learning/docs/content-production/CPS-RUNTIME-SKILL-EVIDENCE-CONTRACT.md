# CPS → Runtime → Skill Evidence Contract

## Purpose

This contract keeps course-local CPS identifiers separate from the canonical SisFlow curriculum identifiers used to accumulate learner skill evidence.

## CPS authoring fields

- `learning_map.sections[].skills[].id`: course-local skill identifier.
- `learning_map.sections[].skills[].canonical_code`: exact `public.skills.code` value.
- `curriculum.modules[].id`: course-local module identifier.
- `curriculum.modules[].canonical_code`: exact `public.modules.code` value.
- `curriculum.modules[].topics[].id`: course-local topic identifier.
- `curriculum.modules[].topics[].canonical_code`: exact `public.module_topics.code` value.
- `exercise_bank[].topic`: course-local `curriculum.modules[].topics[].id` reference.
- `exercise_bank[].educational_context`: course-local educational context reference.
- `exercise_bank[].required_evidence`: evidence criteria associated with the exercise.
- `exercise_bank[].learning`: explicit Concept/Evidence/Variant binding (`concept_id`, `evidence_id`, `variant_id`, `target_level`, `mechanic_id`, `evaluation_mode`).
- `exercise_bank[].learning`: explicit Concept/Evidence/Variant binding (`concept_id`, `evidence_id`, `variant_id`, `target_level`, `mechanic_id`, `evaluation_mode`).

When any canonical code is configured for an assessed exercise, all three canonical codes (module, topic, skill) must be configured. If multiple curriculum topics share an educational context, the exercise must explicitly name `topic`; otherwise the compiler cannot safely assign it to one topic.

## Runtime bundle fields

Each compiled exercise preserves:

- `learning`: the explicit Concept/Evidence/Variant binding, unchanged from CPS;

- `learning`: the explicit Concept/Evidence/Variant binding, unchanged from CPS;

- `skill`: original course-local CPS skill ID;
- `skill_code`: canonical database skill code;
- `module_code`: canonical database module code;
- `topic_code`: canonical database topic code;
- `context_id`: course-local educational context ID;
- `required_evidence`: the exercise's declared evidence criteria;
- `operation`: canonical operation code.

The compiler may infer a topic only when exactly one curriculum topic uses the exercise's educational context. It never substitutes a CPS-local ID for a database ID.

## Evaluation and persistence

The Learning Runtime copies these fields into `Evaluation` and emits them with `learning_answer_evaluated` telemetry. The server resolves the canonical database records through:

`modules.code → module_topics.code → module_skill_operations → skills.code / operations.code`.

Legacy bundles that provide `topic_id` continue to use the existing database-ID path. New CPS bundles use `module_code + topic_code + skill_code`.

`session_skill_results.evidence.required_evidence` stores the union of criteria declared by exercises contributing to that skill result. This is traceability of assessed criteria; it is **not** itself a claim that each criterion was independently observed or mastered. An explicit `learning` binding is the separate authoritative path: backend evaluation emits an EvidenceObservation candidate, the server persists it to Learning History, and the ConceptState projection rebuilds mastery from those History observations. This current path treats an objectively correct answer as the configured target level and an incorrect answer as level zero; it does not perform semantic/NLP interpretation of free-form responses.

## Preconditions

Before a published course can contribute canonical skill progress, the corresponding records and relation must already exist in SisFlow's canonical tables:

- `modules.code`;
- `module_topics.code` belonging to that module;
- `skills.code`;
- `operations.code`;
- `module_skill_operations` connecting that topic, skill, and operation.

The compiler does not create or guess those records.

## Compatibility and scope

- Existing `topic_id` bundles remain supported.
- Existing course-local `skill` remains available to the runtime.
- This change transports context and evidence metadata; it does not add NLP scoring, semantic `reframe` evaluation, or automatic creation of canonical curriculum rows.

## Dresses course vertical slice (2026-12-02)

The course `dresses-topic-1-4_NEW` maps to the existing canonical records: Skill `21` / `t1_4_platya`, Module `2` / `clothing-types`, Topic `21` / `1.4`. Its four course-local teaching sections remain pedagogical sections; a separate explicit course-local Topic reference points assessed exercises to the single canonical DB Topic `1.4`.

The six assessed exercises bind to Concept `dress_recognition_and_description` and six distinct Evidence records. Each currently has one published backend `single_choice` Variant at target level 1; Variant difficulty is 2 and therefore distinct from target level. Each Evidence uses a two-observation window with one success required, so a correct first-pass answer can establish the baseline level while a subsequent incorrect attempt can still affect the recent window. The Evidence definitions include levels 1–5, but this course only assesses level 1. Higher-level progression requires additional authored Variants and assessment coverage; it is not inferred from the current six questions.

## Dresses course vertical slice (2026-12-02)

The course `dresses-topic-1-4_NEW` maps to the existing canonical records: Skill `21` / `t1_4_platya`, Module `2` / `clothing-types`, Topic `21` / `1.4`. Its four course-local teaching sections remain pedagogical sections; a separate explicit course-local Topic reference points assessed exercises to the single canonical DB Topic `1.4`.

The six assessed exercises bind to Concept `dress_recognition_and_description` and six distinct Evidence records. Each currently has one published backend `single_choice` Variant at target level 1; Variant difficulty is 2 and therefore distinct from target level. Each Evidence uses a two-observation window with one success required, so a correct first-pass answer can establish the baseline level while a subsequent incorrect attempt can still affect the recent window. The Evidence definitions include levels 1–5, but this course only assesses level 1. Higher-level progression requires additional authored Variants and assessment coverage; it is not inferred from the current six questions.
