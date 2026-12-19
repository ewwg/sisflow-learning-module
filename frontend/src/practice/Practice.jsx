import React, { useEffect, useRef, useState } from "react";
import { CATEGORIES, EXERCISES } from "../exercices/registry";
import { SlotPhotoProvider, goldenRuleResolver } from "../exercices/photo/photoSlotContext";
import { trackActivityEvent } from "../lib/telemetry";
import { apiFetch } from "../lib/api";
import { useProfile } from "../lib/useProfile";
import ErrorBoundary from "../appshell/ErrorBoundary";
import "./practice.css";

const LEVELS = {
  1: { label: "Лёгкий", color: "#3f7350" },
  2: { label: "Средний", color: "#9a6410" },
  3: { label: "Сложный", color: "#a04545" },
};

// Наши новые (F1-F6)
import PhotoSingleChoice from "../exercices/photo/PhotoSingleChoice";
import PhotoFillBlank from "../exercices/photo/PhotoFillBlank";
import PhotoTrueFalse from "../exercices/photo/PhotoTrueFalse";
import PhotoMatch from "../exercices/photo/PhotoMatch";
import DescribeOutfitQuiz from "../exercices/photo/DescribeOutfitQuiz";
import FlashcardsQuiz from "../exercices/photo/FlashcardsQuiz";

// Старые фото-компоненты
import HotspotQuiz from "../exercices/photo/HotspotQuiz";
import ColorPaletteQuiz from "../exercices/photo/ColorPaletteQuiz";
import CapsuleBuilderQuiz from "../exercices/photo/CapsuleBuilderQuiz";
import LayeringBuilderQuiz from "../exercices/photo/LayeringBuilderQuiz";
import MoodboardQuiz from "../exercices/photo/MoodboardQuiz";
import SwipeReviewQuiz from "../exercices/photo/SwipeReviewQuiz";
import TextureZoomQuiz from "../exercices/photo/TextureZoomQuiz";
import TimelineQuiz from "../exercices/photo/TimelineQuiz";
import TrendCompareQuiz from "../exercices/photo/TrendCompareQuiz";
import VisualMatch from "../exercices/photo/VisualMatch";

// Текстовые компоненты
import SingleChoice from "../exercices/text/SingleChoice";
import MultiSelect from "../exercices/text/MultiSelect";
import FillintheBlank from "../exercices/text/FillintheBlank";
import BugHunter from "../exercices/text/BugHunter";
import Categorization from "../exercices/text/Categorization";
import StepOrdering from "../exercices/text/StepOrdering";
import TestQuiz from "../exercices/text/TestQuiz";
import CinematicCaptionQuiz from "../exercices/photo/CinematicCaptionQuiz";
import VisualFlashTrainer from "../exercices/photo/VisualFlashTrainer";

// SisFlow пилотный модуль «Color Lock» (обёртка над ColorPaletteQuiz)
import ColorLockModule from "../exercices/flow/ColorLockModule";

// SisFlow conditioning-модули (аффирмации, квесты, рефлексия)
import AffirmationLoop from "../exercices/flow/AffirmationLoop";
import DailyQuestDashboard from "../exercices/flow/DailyQuestDashboard";
import ReflectionDiary from "../exercices/flow/ReflectionDiary";

// SisFlow Sprint 1 (P0): трекер настроения, дневник, достижения
import MoodTracker from "../exercices/flow/MoodTracker";
import JournalComponent from "../exercices/flow/JournalComponent";
import AchievementSystem from "../exercices/flow/AchievementSystem";

// SisFlow Sprint 2-3 (P1/P2): аудио, зеркало, поза, рутина, канал, гипноз, детектор
import AudioTrainer from "../exercices/flow/AudioTrainer";
import MirrorMode from "../exercices/flow/MirrorMode";
import PoseAnalyzer from "../exercices/flow/PoseAnalyzer";
import RoutineScheduler from "../exercices/flow/RoutineScheduler";
import CoachChannel from "../exercices/flow/CoachChannel";
import HypnosisPlayer from "../exercices/flow/HypnosisPlayer";
import RegressionDetector from "../exercices/flow/RegressionDetector";

import TrackedVideoSession from "../exercices/flow/TrackedVideoSession";
import MorningCheckin from "../exercices/flow/MorningCheckin";

// PhotoComponents:

// в PhotoComponents:


const PhotoComponents = {
  morning_checkin: MorningCheckin,
  // Новые F1-F6
  photo_single_choice: PhotoSingleChoice,
  photo_fill_blank: PhotoFillBlank,
  photo_true_false: PhotoTrueFalse,
  photo_match: PhotoMatch,
  photo_describe: DescribeOutfitQuiz,
  photo_flashcards: FlashcardsQuiz,
  cinematic_caption: CinematicCaptionQuiz,
  visual_flash: VisualFlashTrainer,
  video_session: TrackedVideoSession,
  // Старые фото
  hotspot: HotspotQuiz,
  color_palette_quiz: ColorPaletteQuiz,
  color_palette: ColorPaletteQuiz,      // алиас на всякий случай
  capsule_builder: CapsuleBuilderQuiz,
  layering_builder: LayeringBuilderQuiz,
  moodboard: MoodboardQuiz,
  swipe_review: SwipeReviewQuiz,
  texture_zoom: TextureZoomQuiz,
  timeline: TimelineQuiz,
  trend_compare: TrendCompareQuiz,
  visual_match: VisualMatch,

  // Текстовые
  single_choice: SingleChoice,
  multi_select: MultiSelect,
  fill_blank: FillintheBlank,
  bug_hunter: BugHunter,
  categorization: Categorization,
  step_ordering: StepOrdering,
  test_quiz: TestQuiz,

  // SisFlow-модули
  color_lock_module: ColorLockModule,
  affirmation_loop: AffirmationLoop,
  daily_quest_dashboard: DailyQuestDashboard,
  reflection_diary: ReflectionDiary,
  mood_tracker: MoodTracker,
  journal: JournalComponent,
  achievement_system: AchievementSystem,
  audio_trainer: AudioTrainer,
  mirror_mode: MirrorMode,
  pose_analyzer: PoseAnalyzer,
  routine_scheduler: RoutineScheduler,
  coach_channel: CoachChannel,
  hypnosis_player: HypnosisPlayer,
  regression_detector: RegressionDetector,
};

export default function Practice() {
  const [photos, setPhotos] = useState([]);
  const [topics, setTopics] = useState([]);
  const [loading, setLoading] = useState(true);
  const [activeCategory, setActiveCategory] = useState("all");
  const [selectedExercise, setSelectedExercise] = useState(null);
  const [activeTopic, setActiveTopic] = useState(null);
  const trackedExerciseTypeRef = useRef(null);
  const trackedPracticeTopicRef = useRef(null);

  useEffect(() => {
    if (!selectedExercise) {
      trackedExerciseTypeRef.current = null;
      return;
    }
    if (trackedExerciseTypeRef.current === selectedExercise.slug) return;
    trackedExerciseTypeRef.current = selectedExercise.slug;
    trackActivityEvent("practice_exercise_type_selected", {
      exercise_type: selectedExercise.slug,
      exercise_title: selectedExercise.titleRu || selectedExercise.title || null,
      context: { page: "/practice", exercise_type: selectedExercise.slug },
    });
  }, [selectedExercise]);

  useEffect(() => {
    if (!activeTopic) {
      trackedPracticeTopicRef.current = null;
      return;
    }
    const topicKey = `${selectedExercise?.slug || ""}:${activeTopic.id}`;
    if (trackedPracticeTopicRef.current === topicKey) return;
    trackedPracticeTopicRef.current = topicKey;
    trackActivityEvent("practice_topic_opened", {
      topic_id: activeTopic.id,
      topic_title: activeTopic.title || null,
      exercise_type: selectedExercise?.slug || null,
      context: { page: "/practice", topic_id: activeTopic.id },
    });
  }, [activeTopic, selectedExercise]);

  useEffect(() => {
    const controller = new AbortController();
    Promise.all([
      apiFetch("/api/v1/photos/dump", { signal: controller.signal }),
      apiFetch("/api/v1/practice", { signal: controller.signal })
    ]).then(([photosData, practiceData]) => {
      if (controller.signal.aborted) return;
      setPhotos(photosData.photos || []);
      setTopics(practiceData.topics || []);

      const requestedSlug = new URLSearchParams(
        window.location.search
      ).get("slug");

      const requestedExercise = requestedSlug
        ? EXERCISES.find((item) => item.slug === requestedSlug)
        : null;

      if (requestedExercise) {
        setSelectedExercise(requestedExercise);

        if (requestedExercise.standalone && requestedExercise.sample) {
          setActiveTopic({
            id: `${requestedExercise.slug}-standalone`,
            title: requestedExercise.titleRu,
            description: requestedExercise.description,
            slots: {},
            exercises: [{
              id: `${requestedExercise.slug}-sample`,
              format: requestedExercise.format,
              content: requestedExercise.sample,
            }],
          });
        } else {
          setActiveTopic(null);
        }
      }

      setLoading(false);
    }).catch((e) => {
      if (e?.name !== "AbortError") {
        console.error(e);
        setLoading(false);
      }
    });
    return () => controller.abort();
  }, []);

  if (loading) return <div className="practice__loading">Загрузка данных…</div>;

  if (selectedExercise && activeTopic) {
    return (
      <PracticePlayer
        exerciseType={selectedExercise.format}
        topic={activeTopic}
        photos={photos}
        onBack={() => { setActiveTopic(null); setSelectedExercise(null); }}
      />
    );
  }

  if (selectedExercise) {
    const availableTopics = topics.filter((t) =>
      t.exercises.some((ex) => ex.format === selectedExercise.format)
    );

    return (
      <div className="practice">
        <header className="practice__head">
          <button className="learning-button learning-button--secondary" onClick={() => setSelectedExercise(null)}>
            ← Назад
          </button>
          <h1 className="practice__head-title">Выберите тему</h1>
          <p className="practice__head-sub">Упражнение: <strong>{selectedExercise.titleRu}</strong></p>
        </header>

        <div className="practice__grid">
          {availableTopics.length > 0 ? (
            availableTopics.map((topic) => (
              <button key={topic.id} type="button" className="practice__card" onClick={() => setActiveTopic(topic)}>
                <span className="practice__card-pill">Тема</span>
                <h3 className="practice__card-title">{topic.title}</h3>
                <p className="practice__card-sub">{topic.description}</p>
                <div className="practice__card-foot"><span className="practice__card-cta">Тренироваться →</span></div>
              </button>
            ))
          ) : (
            <div style={{ padding: "20px", color: "var(--sub)" }}>Для этого упражнения пока нет готовых тем.</div>
          )}
        </div>
      </div>
    );
  }

  const list = activeCategory === "all" ? EXERCISES : EXERCISES.filter((e) => e.category === activeCategory);

  return (
    <div className="practice">
      <header className="practice__head">
        <h1 className="practice__head-title">Упражнения</h1>
        <p className="practice__head-sub">Все типы тренажёров. Выберите карточку, чтобы начать.</p>
      </header>

      <div className="practice__tabs">
        {CATEGORIES.map((c) => (
          <button key={c.id} type="button" className={"practice__tab" + (activeCategory === c.id ? " is-active" : "")} onClick={() => setActiveCategory(c.id)}>
            {c.label} <span className="practice__tab-count">{c.count}</span>
          </button>
        ))}
      </div>

      <div className="practice__grid">
        {list.map((ex) => (
          <button key={ex.slug} type="button" className="practice__card" onClick={() => {
            setSelectedExercise(ex);
            if (ex.standalone && ex.sample) {
              setActiveTopic({
                id: `${ex.slug}-standalone`,
                title: ex.titleRu,
                description: ex.description,
                slots: {},
                exercises: [{ id: `${ex.slug}-sample`, format: ex.format, content: ex.sample }]
              });
            } else {
              setActiveTopic(null);
            }
          }}>
<div style={{ display: "flex", gap: 8, alignItems: "center", marginBottom: 8 }}>
  <span className="practice__card-pill">{ex.tag}</span>
  {/* Бейдж сложности: показываем только когда уровень задан (1–3) */}
  {LEVELS[ex.level] && (
    <span className="practice__card-level" style={{ color: LEVELS[ex.level].color }}>
      <span aria-hidden="true" style={{ background: LEVELS[ex.level].color }} className="practice__card-level-dot" />
      {LEVELS[ex.level].label}
    </span>
  )}
</div>
<h3 className="practice__card-title">{ex.titleRu}</h3>
            <p className="practice__card-sub">{ex.description}</p>
            <div className="practice__card-foot">
              <span className="practice__card-cta">Выбрать →</span>
            </div>
          </button>
        ))}
      </div>
    </div>
  );
}
function PracticePlayer({ exerciseType, topic, photos, onBack }) {
  // 1. Берем ВСЕ упражнения этого формата для выбранной темы
  const matchingExercises = topic.exercises.filter((ex) => ex.format === exerciseType);

  const [currentIndex, setCurrentIndex] = useState(0);
  const [finished, setFinished] = useState(false);

  // Профиль пользователя из localStorage (раньше был захардкожен как mockProfile).
  // CinematicCaptionQuiz читает profile.analysis_instead_of_feeling и
  // profile.regression_flag; любой модуль может звать updateProfile.
  const { profile } = useProfile();

  if (matchingExercises.length === 0) {
    return <div className="practice__error">Для этого упражнения нет готовых заданий в теме.</div>;
  }

  // Текущее упражнение
  const currentWrapper = matchingExercises[currentIndex];
  const exercise = currentWrapper.content;

  // Резолвер для фотографий
  const baseResolver = goldenRuleResolver(photos);
  const resolver = (ref) => {
    if (!ref) return null;
    const slotName = typeof ref === "string" ? ref : ref.slot;
    const def = topic.slots ? topic.slots[slotName] : null;
    return baseResolver({ ...ref, def: def || ref });
  };

  const Component = PhotoComponents[exerciseType];

  if (!Component) {
    return <div className="practice__error">Компонент для формата "{exerciseType}" не найден.</div>;
  }

  // Переход к следующему упражнению
  const handleNext = () => {
    if (currentIndex < matchingExercises.length - 1) {
      setCurrentIndex(currentIndex + 1);
    } else {
      setFinished(true);
    }
  };

  // Экран завершения серии упражнений
  if (finished) {
    return (
      <div className="practice" style={{ padding: "24px", maxWidth: "800px", margin: "0 auto", textAlign: "center" }}>
        <div className="learning-card" style={{ padding: 40 }}>
          <h2 style={{ marginBottom: 20, fontFamily: "var(--font-serif)", fontSize: 28 }}>Тема пройдена!</h2>
          <p style={{ color: "var(--sub)", marginBottom: 30, fontSize: 16 }}>
            Вы выполнили все {matchingExercises.length} упражнений формата «{exerciseType}» в теме «{topic.title}».
          </p>
          <button className="learning-button learning-button--primary" onClick={onBack}>
            Вернуться к упражнениям
          </button>
        </div>
      </div>
    );
  }

  return (
    <SlotPhotoProvider resolver={resolver}>
      <div className="practice" style={{ padding: "24px", maxWidth: "800px", margin: "0 auto" }}>
        
        {/* Шапка плеера */}
        <div style={{ display: "flex", justifyContent: "space-between", alignItems: "center", marginBottom: "24px" }}>
          <button className="learning-button learning-button--secondary" onClick={onBack}>
            ← Закончить практику
          </button>
          <span style={{ fontSize: 14, color: "var(--sub)", fontWeight: "bold" }}>
            {topic.title} · Упражнение {currentIndex + 1} из {matchingExercises.length}
          </span>
        </div>

        {/* Карточка с упражнением */}
        <div className="learning-card">
          <ErrorBoundary
            onSkip={handleNext}
            resetKey={currentWrapper.id}
          >
            <Component
              exercise={exercise}
              telemetryExerciseType={currentWrapper.format || exerciseType}
              telemetryExercise={{
                ...exercise,
                id: exercise?.id ?? currentWrapper.id,
                course_id: exercise?.course_id ?? currentWrapper.course_id ?? topic.course_id ?? topic.courseId,
                unit_id: exercise?.unit_id ?? currentWrapper.unit_id ?? topic.unit_id ?? topic.unitId,
              }}
              onComplete={handleNext}
              profile={profile}
              key={currentWrapper.id} // Ключ нужен, чтобы React сбрасывал состояние при переходе
            />
          </ErrorBoundary>
        </div>
      </div>
    </SlotPhotoProvider>
  );
}