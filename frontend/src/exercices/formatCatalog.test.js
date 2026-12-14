import test from "node:test";
import assert from "node:assert/strict";
import {
  buildExerciseCategories,
  getCourseSelectableExercises,
  withFormatCapabilities,
} from "./formatCatalog.js";

test("exercise category counts are derived from the registry", () => {
  const exercises = [
    { format: "single_choice", category: "text" },
    { format: "hotspot", category: "photo" },
    { format: "journal", category: "flow" },
    { format: "photo_fill_blank", category: "text" },
  ];

  assert.deepEqual(buildExerciseCategories(exercises), [
    { id: "all", label: "Все", count: 4 },
    { id: "photo", label: "По фото", count: 1 },
    { id: "text", label: "Текстовые", count: 2 },
    { id: "flow", label: "SisFlow", count: 1 },
  ]);
});

test("only end-to-end native formats are selectable for courses", () => {
  const exercises = withFormatCapabilities([
    { slug: "single", format: "single_choice" },
    { slug: "hotspot", format: "hotspot" },
    { slug: "multi", format: "multi_select" },
    { slug: "journal", format: "journal" },
  ]);

  assert.deepEqual(
    exercises.map(({ slug, courseSupport }) => [slug, courseSupport]),
    [
      ["single", "course_native"],
      ["hotspot", "course_native"],
      ["multi", "adapter_required"],
      ["journal", "standalone_only"],
    ],
  );
  assert.deepEqual(getCourseSelectableExercises(exercises).map((item) => item.slug), ["single", "hotspot"]);
});

test("unknown formats fail closed and require an adapter", () => {
  const [exercise] = withFormatCapabilities([{ format: "future_format" }]);
  assert.equal(exercise.courseSupport, "adapter_required");
});
