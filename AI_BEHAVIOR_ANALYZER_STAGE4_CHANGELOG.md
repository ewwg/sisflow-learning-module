# SisFlow AI — Behavior Analyzer Stage 4

## Purpose
Add a deterministic, transient analyzer for learning telemetry. It produces descriptive observations from recorded answer and interaction events; it does not create psychological profiles, diagnose, infer motivation, or persist behavior scores.

## Implementation
- Added `internal/ai/behavior_analyzer.go` and focused tests.
- Extracts only explicitly present fields from `learning_answer_submitted`, `learning_answer_evaluated`, and `exercise_answer_changed` records (and attempt/response timing fields when present).
- Reports submitted/evaluated counts, correct/incorrect counts, accuracy only when `correct` is explicitly boolean, answer-change count, maximum observed retry depth, mean first-response time, and chronological first-to-last correctness direction where timestamps exist.
- Explicitly reports missing evidence and limitations; does not convert missing fields into zero/false.
- Integrates with the existing Orchestrator after read-only Data Access retrieval. The computed summary is supplied to the final LLM call as descriptive telemetry, and returned as `behavior_analysis` in the chat API and saved assistant-message metadata.
- No database migration or new persistence. No autonomous initiation or intervention actions.

## Safety and interpretation boundaries
- Raw event content remains subject to existing Data Access and context limits.
- The analyzer is deterministic and transient; it does not write `user_skill_profiles`, `session_skill_results`, or memory.
- Answer changes and retries are interface events, not proof of uncertainty, difficulty, motivation, emotion, or personality.
- Accuracy is computed only from evaluation records with an explicit boolean `correct` field.

## Validation
- `gofmt` applied to changed Go files.
- `git diff --check` passed.
- Isolated Go tests for the analyzer: 4 passed using the installed Go 1.23.2 toolchain in a minimal test module.
- Full project tests were not run: repository declares Go 1.26.0; local toolchain is Go 1.23.2.
- PostgreSQL/OpenRouter end-to-end integration was not run.

## Apply target
Patch is generated against `sisflow-learning-module-v20312-ai-role-decision-stage3.zip` (Stage 3 baseline). Apply only to the corresponding Stage 3 source tree.
