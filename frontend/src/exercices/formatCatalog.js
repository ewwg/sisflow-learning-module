/**
 * Shared metadata for exercise-format discovery and course authoring.
 *
 * `course_native` means the format is accepted end-to-end by the current CPS
 * compiler, SisFlow runtime evaluator and standard Course Player without a
 * format adapter. `adapter_required` means it exists in Practice but must not
 * be silently inserted into a course until an explicit adapter is supplied.
 * `standalone_only` marks tools whose lifecycle is not a course exercise.
 */
export const COURSE_FORMAT_SUPPORT = Object.freeze({
  single_choice: "course_native",
  hotspot: "course_native",

  // Practice formats that need a deliberate mapping to the course contract.
  multi_select: "adapter_required",
  fill_blank: "adapter_required",
  step_ordering: "adapter_required",
  test_quiz: "adapter_required",
  photo_single_choice: "adapter_required",
  photo_fill_blank: "adapter_required",
  photo_true_false: "adapter_required",
  photo_match: "adapter_required",
  photo_describe: "adapter_required",
  photo_flashcards: "adapter_required",
  visual_flash: "adapter_required",
  color_palette_quiz: "adapter_required",
  capsule_builder: "adapter_required",
  layering_builder: "adapter_required",
  moodboard: "adapter_required",
  swipe_review: "adapter_required",
  texture_zoom: "adapter_required",
  timeline: "adapter_required",
  trend_compare: "adapter_required",
  visual_match: "adapter_required",
  bug_hunter: "adapter_required",
  categorization: "adapter_required",
  cinematic_caption: "adapter_required",
  color_lock_module: "adapter_required",

  // These are standalone tools/conditioning modules, not ordinary graded
  // Exercise Bank items in the current course runtime.
  affirmation_loop: "standalone_only",
  daily_quest_dashboard: "standalone_only",
  reflection_diary: "standalone_only",
  mood_tracker: "standalone_only",
  journal: "standalone_only",
  achievement_system: "standalone_only",
  audio_trainer: "standalone_only",
  mirror_mode: "standalone_only",
  pose_analyzer: "standalone_only",
  routine_scheduler: "standalone_only",
  coach_channel: "standalone_only",
  hypnosis_player: "standalone_only",
  voice_library: "standalone_only",
  regression_detector: "standalone_only",
});

export function withFormatCapabilities(exercises) {
  return exercises.map((exercise) => ({
    ...exercise,
    courseSupport: COURSE_FORMAT_SUPPORT[exercise.format] ?? "adapter_required",
  }));
}

export function buildExerciseCategories(exercises) {
  const counts = exercises.reduce((result, exercise) => {
    result[exercise.category] = (result[exercise.category] ?? 0) + 1;
    return result;
  }, {});

  return [
    { id: "all", label: "Все", count: exercises.length },
    { id: "photo", label: "По фото", count: counts.photo ?? 0 },
    { id: "text", label: "Текстовые", count: counts.text ?? 0 },
    { id: "flow", label: "SisFlow", count: counts.flow ?? 0 },
  ];
}

export function getCourseSelectableExercises(exercises) {
  return exercises.filter((exercise) => exercise.courseSupport === "course_native");
}
