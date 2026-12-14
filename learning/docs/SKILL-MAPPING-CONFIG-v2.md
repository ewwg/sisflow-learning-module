# Skill Mapping configuration v2

`learning/skill-mappings.json` is a versioned configuration layer over the existing SisFlow Skills catalog. It is not a second Skill registry and it is independent of course ownership.

## Mapping graph

Each `mappings[]` entry links one Concept to one existing Skill. The graph is many-to-many:

- one Concept may contribute to multiple Skills;
- one Skill may be developed by multiple Concepts;
- `topic_id` and `topic_code` are optional provenance/context only;
- `role` is descriptive (`primary` or `contributing`);
- `weight` is a positive contribution weight;
- `required` means that the ConceptState must exist before this Skill can be assessed.

The same Concept/Skill pair may appear only once. A Concept may appear in any number of distinct Skill mappings.

## Aggregation policies

Every mapped Skill must have exactly one entry in `policies[]`. There is deliberately no implicit global aggregation rule.

Supported `aggregation` values:

- `minimum`: lowest assessed ConceptLevel;
- `weighted_mean`: weighted mean of assessed ConceptLevels, rounded down to the nearest integer level;
- `maximum`: highest assessed ConceptLevel.

`minimum_assessed` sets the minimum number of available ConceptStates required for assessment. If omitted or zero, it defaults to one. A missing required ConceptState always makes the Skill `not_assessed`; missing optional ConceptStates are ignored. Missing state is never silently converted to level zero.

## Versioning and output

- Top-level `version` is the mapping graph version.
- Each policy has its own `version`.
- SkillLevel responses include both `mapping_version` and `policy_version`, along with assessed/total Concept counts.
- When mappings or aggregation semantics change, increment the relevant version. Historical reports must retain the versions under which they were calculated.

## Current example

The Concept `skirt_silhouette_identification` contributes to the existing Skill `silhouette_differentiation` (ID `188`). The dresses Concept `dress_recognition_and_description` contributes to the existing Skill `t1_4_platya` (ID `21`, Topic `1.4`). Both initial policies use `minimum`; this is content configuration, not a hard-coded rule for other Skills.
