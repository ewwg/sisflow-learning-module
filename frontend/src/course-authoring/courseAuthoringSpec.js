export const initialLearning = {
  domainTitle: "Основы предметной области",
  domainPurpose: "Освоить базовые понятия и научиться применять их на практике.",
  sectionTitle: "Основной раздел",
  skillTitle: "Базовый навык",
  skillGoal: "Научиться распознавать и применять ключевой признак.",
  concept: "Основное понятие",
  moduleTitle: "Основной модуль",
  modulePurpose: "Последовательно освоить базовый навык.",
  topicTitle: "Введение",
  lessonTitle: "Введение в тему",
  lessonBody: "Кратко опишите понятие, основные признаки и принцип выполнения задания.",
};

export function makeSpec(meta, learning, exercises) {
  const exerciseBank = exercises.map((e) => {
    const item = {
      id: e.id,
      educational_context: "context-main",
      skill: "skill-main",
      operation: e.operation,
      interaction_type: e.format === "hotspot" ? "hotspot" : "single_choice",
      prompt: e.prompt.trim(),
      answer_key: e.format === "hotspot" ? { correct_answer: "target" } : { correct_option: e.correct },
      required_evidence: [e.evidence.trim()],
      feedback: {
        correct: "Верно. Ответ соответствует изученному признаку.",
        incorrect: "Проверь, на какой признак опирается задание, и попробуй ещё раз.",
      },
    };
    if (e.format === "single_choice") {
      item.options = e.options.filter((o) => o.label.trim()).map((o) => ({ id: o.id, label: o.label.trim() }));
    }
    if (e.format === "hotspot") {
      item.interaction_data = {
        mode: "locate",
        hotspots: [{ id: "target", shape: "rect", x: Number(e.hotspotX), y: Number(e.hotspotY), w: Number(e.hotspotW), h: Number(e.hotspotH), correct: true }],
      };
    }
    return item;
  });
  const operations = [...new Set(exercises.map((e) => e.operation))];
  const evidence = [...new Set(exercises.map((e) => e.evidence.trim()).filter(Boolean))];
  return {
    _meta: { schema_version: "5.9.1.gpt", status: "draft" },
    course: { id: meta.id, version: meta.version || "0.1.0", title: meta.title.trim(), language: "ru" },
    domain: { id: meta.domainId || "general", title: learning.domainTitle.trim(), purpose: learning.domainPurpose.trim(), included: [], excluded: [] },
    learning_map: {
      sections: [{ id: "section-main", title: learning.sectionTitle.trim(), skills: [{
        id: "skill-main", title: learning.skillTitle.trim(), goal: learning.skillGoal.trim(),
        concepts: [learning.concept.trim()], operations, evidence,
      }] }],
    },
    curriculum: { modules: [{ id: "module-main", title: learning.moduleTitle.trim(), purpose: learning.modulePurpose.trim(), skills: ["skill-main"], topics: [{ id: "topic-main", title: learning.topicTitle.trim(), educational_context: "context-main" }] }] },
    educational_contexts: [{
      id: "context-main", section: "section-main", skill: "skill-main", studied_concepts: [learning.concept.trim()],
      distinctions: evidence.map((value, index) => ({ id: `distinction-${index + 1}`, basis: value, required_evidence: [value] })),
      features_rules: [], operations_allowed: operations, learning_goal: learning.skillGoal.trim(),
      difficulty_policy: { initial_level: "basic", hint_policy: "show_after_attempt", unknown_evidence_policy: "do_not_infer" },
    }],
    lessons: [{ id: "lesson-main", title: learning.lessonTitle.trim(), educational_context: "context-main", materials: [{ id: "material-main", type: "lesson_text", body: learning.lessonBody.trim() }] }],
    exercise_bank: exerciseBank,
    media_assignments: exercises.filter((e) => e.format === "hotspot" && e.assetRef.trim()).map((e) => ({ id: `media-${e.id}`, asset_ref: e.assetRef.trim(), target_ref: e.id, role: "exercise", purpose: "illustration" })),
    assembly: { template: "course-template", entry: "material-main", unit_graph: [{ id: "material-main", type: "lesson", next: exerciseBank[0]?.id || "" }, ...exerciseBank.map((e, index) => ({ id: e.id, type: "exercise", ...(exerciseBank[index + 1] ? { next: exerciseBank[index + 1].id } : {}) }))] },
  };
}

export function draftToEditor(draft) {
  const spec = draft?.spec;
  if (!spec) return null;
  const skill = spec.learning_map?.sections?.[0]?.skills?.[0];
  const module = spec.curriculum?.modules?.[0];
  const lesson = spec.lessons?.[0];
  const exercises = (spec.exercise_bank || []).map((exercise) => ({
    id: exercise.id,
    format: exercise.interaction_type === "hotspot" ? "hotspot" : "single_choice",
    title: exercise.prompt,
    prompt: exercise.prompt,
    operation: exercise.operation,
    evidence: exercise.required_evidence?.[0] || "Основной признак",
    options: exercise.options || [],
    correct: exercise.answer_key?.correct_option || "a",
    assetRef: spec.media_assignments?.find((m) => m.target_ref === exercise.id)?.asset_ref || "",
    hotspotX: exercise.interaction_data?.hotspots?.[0]?.x ?? 0.5,
    hotspotY: exercise.interaction_data?.hotspots?.[0]?.y ?? 0.5,
    hotspotW: exercise.interaction_data?.hotspots?.[0]?.w ?? 0.2,
    hotspotH: exercise.interaction_data?.hotspots?.[0]?.h ?? 0.2,
  }));
  return {
    meta: { id: draft.id, title: draft.title, version: draft.version, domainId: draft.domain || "general" },
    learning: {
      ...initialLearning,
      domainTitle: spec.domain?.title || initialLearning.domainTitle,
      domainPurpose: spec.domain?.purpose || initialLearning.domainPurpose,
      sectionTitle: spec.learning_map?.sections?.[0]?.title || initialLearning.sectionTitle,
      skillTitle: skill?.title || initialLearning.skillTitle,
      skillGoal: skill?.goal || initialLearning.skillGoal,
      concept: skill?.concepts?.[0] || initialLearning.concept,
      moduleTitle: module?.title || initialLearning.moduleTitle,
      modulePurpose: module?.purpose || initialLearning.modulePurpose,
      topicTitle: module?.topics?.[0]?.title || initialLearning.topicTitle,
      lessonTitle: lesson?.title || initialLearning.lessonTitle,
      lessonBody: lesson?.materials?.[0]?.body || initialLearning.lessonBody,
    },
    exercises,
  };
}
