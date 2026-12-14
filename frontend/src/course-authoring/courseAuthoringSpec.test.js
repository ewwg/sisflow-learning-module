import test from "node:test";
import assert from "node:assert/strict";
import { draftToEditor, initialLearning, makeSpec } from "./courseAuthoringSpec.js";

const meta = { id: "intro-course", title: "Вводный курс", version: "0.1.0", domainId: "fashion" };
const exercise = { id: "exercise-one", format: "single_choice", prompt: "Какой признак верный?", operation: "recognize", evidence: "Наблюдаемый признак", options: [{ id: "a", label: "Первый" }, { id: "b", label: "Второй" }], correct: "a", assetRef: "" };

test("builds a linked CPS draft with learning map, context, lesson, exercise and route", () => {
  const spec = makeSpec(meta, initialLearning, [exercise]);
  assert.equal(spec.course.id, "intro-course");
  assert.equal(spec.learning_map.sections[0].skills[0].operations[0], "recognize");
  assert.equal(spec.educational_contexts[0].distinctions[0].required_evidence[0], "Наблюдаемый признак");
  assert.equal(spec.exercise_bank[0].answer_key.correct_option, "a");
  assert.deepEqual(spec.assembly.unit_graph.map((unit) => unit.id), ["material-main", "exercise-one"]);
  assert.equal(spec.assembly.unit_graph[0].next, "exercise-one");
});

test("builds hotspot exercise with image assignment and normalized target geometry", () => {
  const spec = makeSpec(meta, initialLearning, [{ ...exercise, id: "hotspot-one", format: "hotspot", assetRef: "asset-dress-front", hotspotX: "0.4", hotspotY: "0.6", hotspotW: "0.2", hotspotH: "0.3" }]);
  assert.equal(spec.exercise_bank[0].interaction_type, "hotspot");
  assert.equal(spec.exercise_bank[0].interaction_data.hotspots[0].x, 0.4);
  assert.equal(spec.exercise_bank[0].answer_key.correct_answer, "target");
  assert.equal(spec.media_assignments[0].asset_ref, "asset-dress-front");
  assert.equal(spec.media_assignments[0].target_ref, "hotspot-one");
});

test("restores an existing CPS draft into editor fields", () => {
  const spec = makeSpec(meta, initialLearning, [exercise]);
  const restored = draftToEditor({ id: meta.id, title: meta.title, version: meta.version, domain: meta.domainId, spec });
  assert.equal(restored.meta.id, meta.id);
  assert.equal(restored.learning.skillTitle, initialLearning.skillTitle);
  assert.equal(restored.exercises[0].prompt, exercise.prompt);
  assert.equal(restored.exercises[0].correct, "a");
});
