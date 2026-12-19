import HotspotQuiz from "./photo/HotspotQuiz";
import ColorPaletteQuiz from "./photo/ColorPaletteQuiz";
import CapsuleBuilderQuiz from "./photo/CapsuleBuilderQuiz";
import LayeringBuilderQuiz from "./photo/LayeringBuilderQuiz";
import MoodboardQuiz from "./photo/MoodboardQuiz";
import SwipeReviewQuiz from "./photo/SwipeReviewQuiz";
import TextureZoomQuiz from "./photo/TextureZoomQuiz";
import TimelineQuiz from "./photo/TimelineQuiz";
import TrendCompareQuiz from "./photo/TrendCompareQuiz";
import VisualMatch from "./photo/VisualMatch";
import PhotoSingleChoice from "./photo/PhotoSingleChoice";
import PhotoFillBlank from "./photo/PhotoFillBlank";
import PhotoTrueFalse from "./photo/PhotoTrueFalse";
import PhotoMatch from "./photo/PhotoMatch";
import PhotoDescribe from "./photo/DescribeOutfitQuiz";
import PhotoFlashcards from "./photo/FlashcardsQuiz";
import VisualFlashTrainer from "./photo/VisualFlashTrainer";



import BugHunter from "./text/BugHunter";
import Categorization from "./text/Categorization";
import FillintheBlank from "./text/FillintheBlank";
import MultiSelect from "./text/MultiSelect";
import SingleChoice from "./text/SingleChoice";
import StepOrdering from "./text/StepOrdering";
import TestQuiz from "./text/TestQuiz";


import CinematicCaptionQuiz from './photo/CinematicCaptionQuiz';

// ── SISFLOW пилотный модуль «Color Lock» (обёртка над ColorPaletteQuiz) ────
import ColorLockModule from "./flow/ColorLockModule";

// ── SISFLOW conditioning-модули (аффирмации, квесты, рефлексия) ───────────
import AffirmationLoop from "./flow/AffirmationLoop";
import DailyQuestDashboard from "./flow/DailyQuestDashboard";
import ReflectionDiary from "./flow/ReflectionDiary";

// ── SISFLOW Sprint 1 (P0): трекер настроения, дневник, достижения ──────────
import MoodTracker from "./flow/MoodTracker";
import JournalComponent from "./flow/JournalComponent";
import AchievementSystem from "./flow/AchievementSystem";

// ── SISFLOW Sprint 2-3 (P1/P2): аудио, зеркало, поза, рутина, канал, гипноз, детектор ─
import AudioTrainer from "./flow/AudioTrainer";
import MirrorMode from "./flow/MirrorMode";
import PoseAnalyzer from "./flow/PoseAnalyzer";
import RoutineScheduler from "./flow/RoutineScheduler";
import CoachChannel from "./flow/CoachChannel";
import HypnosisPlayer from "./flow/HypnosisPlayer";
import RegressionDetector from "./flow/RegressionDetector";
import VoiceLibrary from "./flow/VoiceLibrary";
import { buildExerciseCategories, withFormatCapabilities } from "./formatCatalog";
import TrackedVideoSession from "./flow/TrackedVideoSession";


import MorningCheckin from "./flow/MorningCheckin";



export const EXERCISES = withFormatCapabilities([
  {
    slug: "morning-checkin",
    format: "morning_checkin",
    category: "flow",
    title: "MorningCheckin",
    titleRu: "Утренний check-in",
    tag: "SisFlow",
    level: 1,
    description: "Утренний visual check-in: снимок + самоотчёт + статус допуска.",
    component: MorningCheckin,
    standalone: true,
    sample: {
      id: "morning-checkin-demo",
      title: "Утренний check-in",
      instruction: "Сделай снимок и отметь состояние. Это точка входа в день.",
      require_snapshot: true,
      required_check_ids: ["smooth", "care"]
    }
  },
  // ── photo ─────────────────────────────────────
  {
    slug: "visual-flash",
    format: "visual_flash",
    category: "photo",
    title: "VisualFlashTrainer",
    titleRu: "Визуальный Flash-тренажёр",
    tag: "SisFlow",
    level: 2,
    description: "Короткие визуальные предъявления, распознавание символа, адаптивная скорость и статистика.",
    component: VisualFlashTrainer,
    standalone: true,
    sample: {
      id: "visual-flash-demo",
      title: "Тренажёр визуального внимания",
      instruction: "Запомни целевой символ. Затем распознай его среди коротких визуальных предъявлений.",
      flash_ms: 150,
      rounds: 8
    }
  },
  {
    slug: "hotspot",
    format: "hotspot",
    category: "photo",
    title: "HotspotQuiz",
    titleRu: "Hotspot — точка на фото",
    tag: "Фото",
    description: "Кликните на нужный элемент одежды на фотографии.",
    component: HotspotQuiz,
  },
  {
    slug: "color-palette-quiz",
    format: "color_palette_quiz",
    category: "photo",
    title: "ColorPaletteQuiz",
    titleRu: "Цветовая палитра",
    tag: "Фото",
    description: "Соберите палитру, соответствующую заданному образу.",
    component: ColorPaletteQuiz,
  },
  {
    slug: "capsule-builder",
    format: "capsule_builder",
    category: "photo",
    title: "CapsuleBuilderQuiz",
    titleRu: "Сборка капсулы",
    tag: "Фото",
    description: "Соберите капсульный гардероб из предложенных вещей.",
    component: CapsuleBuilderQuiz,
  },
  {
    slug: "layering-builder",
    format: "layering_builder",
    category: "photo",
    title: "LayeringBuilderQuiz",
    titleRu: "Многослойность",
    tag: "Фото",
    description: "Постройте правильный многослойный образ.",
    component: LayeringBuilderQuiz,
  },
  {
    slug: "moodboard",
    format: "moodboard",
    category: "photo",
    title: "MoodboardQuiz",
    titleRu: "Мудборд",
    tag: "Фото",
    description: "Подберите изображения под заданное настроение.",
    component: MoodboardQuiz,
  },
  {
    slug: "swipe-review",
    format: "swipe_review",
    category: "photo",
    title: "SwipeReviewQuiz",
    titleRu: "Свайп-обзор",
    tag: "Фото",
    description: "Оцените образы свайпом: нравится / не нравится.",
    component: SwipeReviewQuiz,
  },
  {
    slug: "texture-zoom",
    format: "texture_zoom",
    category: "photo",
    title: "TextureZoomQuiz",
    titleRu: "Фактура ткани",
    tag: "Фото",
    description: "Определите ткань по увеличенному фрагменту.",
    component: TextureZoomQuiz,
  },
  {
    slug: "timeline",
    format: "timeline",
    category: "photo",
    title: "TimelineQuiz",
    titleRu: "Таймлайн моды",
    tag: "Фото",
    description: "Расставьте образы в хронологическом порядке.",
    component: TimelineQuiz,
  },
  {
    slug: "trend-compare",
    format: "trend_compare",
    category: "photo",
    title: "TrendCompareQuiz",
    titleRu: "Сравнение трендов",
    tag: "Фото",
    description: "Сравните два образа и выберите актуальный.",
    component: TrendCompareQuiz,
  },
  {
    slug: "visual-match",
    format: "visual_match",
    category: "photo",
    title: "VisualMatch",
    titleRu: "Визуальное соответствие",
    tag: "Фото",
    description: "Соедините пары: деталь одежды и её название.",
    component: VisualMatch,
  },
  // ── text ──────────────────────────────────────
  {
    slug: "bug-hunter",
    format: "bug_hunter",
    category: "text",
    title: "BugHunter",
    titleRu: "Охота за ошибками",
    tag: "Текст",
    description: "Найдите ошибки в описании образа.",
    component: BugHunter,
  },
  {
    slug: "categorization",
    format: "categorization",
    category: "text",
    title: "Categorization",
    titleRu: "Категоризация",
    tag: "Текст",
    description: "Разложите элементы по смысловым категориям.",
    component: Categorization,
  },
  {
    slug: "fill-blank",
    format: "fill_blank",
    category: "text",
    title: "FillintheBlank",
    titleRu: "Заполните пропуск",
    tag: "Текст",
    description: "Вставьте пропущенное слово в определение.",
    component: FillintheBlank,
  },
  {
    slug: "multi-select",
    format: "multi_select",
    category: "text",
    title: "MultiSelect",
    titleRu: "Множественный выбор",
    tag: "Текст",
    description: "Выберите все правильные варианты из списка.",
    component: MultiSelect,
  },
  {
    slug: "single-choice",
    format: "single_choice",
    category: "text",
    title: "SingleChoice",
    titleRu: "Одиночный выбор",
    tag: "Текст",
    description: "Выберите один правильный ответ.",
    component: SingleChoice,
  },
  {
    slug: "step-ordering",
    format: "step_ordering",
    category: "text",
    title: "StepOrdering",
    titleRu: "Порядок шагов",
    tag: "Текст",
    description: "Расположите шаги процесса в правильном порядке.",
    component: StepOrdering,
  },
  {
    slug: "test-quiz",
    format: "test_quiz",
    category: "text",
    title: "TestQuiz",
    titleRu: "Тест",
    tag: "Текст",
    description: "Пройдите короткий тест по теории стиля.",
    component: TestQuiz,
  },
  // --- НОВЫЕ ФОТО-ФОРМАТЫ ---
  // --- НОВЫЕ ФОТО-ФОРМАТЫ (с демо-данными для страницы Практики) ---
  {
    slug: "photo-single-choice",
    format: "photo_single_choice", // <--- добавить
    category: "photo",
    title: "PhotoSingleChoice",
    titleRu: "Выбор по фото",
    tag: "Фото",
    description: "Выберите правильный ответ, глядя на фотографию.",
    component: PhotoSingleChoice,
    sample: {
      prompt: "Что это за вещь на фото?",
      options: ["Свитшот", "Худи", "Кардиган"],
      answer: 0,
      explanation: "Это свитшот, так как у него круглая горловина и нет капюшона.",
      photo: { slot: "p-l1-sweatshirt" }
    }
  },
  {
    slug: "photo-fill-blank",
    format: "photo_fill_blank", // <--- добавить
    category: "text",
    title: "PhotoFillBlank",
    titleRu: "Заполни пропуск по фото",
    tag: "Текст",
    description: "Впишите правильный термин, глядя на изображение.",
    component: PhotoFillBlank,
    sample: {
      prompt: "Джинсы облегают ногу по всей длине. Это ___.",
      answers: ["скинни", "skinny"],
      explanation: "Скинни — это облегающий фасон джинсов.",
      photo: { slot: "auto-006jpg" } // слот из базы
    }
  },
  {
    slug: "photo-true-false",
    format: "photo_true_false", // <--- добавить
    category: "photo",
    title: "PhotoTrueFalse",
    titleRu: "Верно / Неверно",
    tag: "Фото",
    description: "Оцените, соответствует ли утверждение изображению.",
    component: PhotoTrueFalse,
    sample: {
      prompt: "Этот топ имеет вырез-лодочку?",
      answer: true,
      explanation: "Да, это широкий горизонтальный вырез.",
      photo: { slot: "p-l1-boat" }
    }
  },
  {
    slug: "photo-match",
    format: "photo_match", // <--- добавить
    category: "photo",
    title: "PhotoMatch",
    titleRu: "Сопоставление фото",
    tag: "Фото",
    description: "Соедините фотографии с их названиями.",
    component: PhotoMatch,
    sample: {
      prompt: "Соедините фото и фасон джинсов.",
      pairs: [
        { photo: { slot: "p-l1-mom" }, label: "Mom-джинсы" },
        { photo: { slot: "p-l1-bootcut" }, label: "Буткат" }
      ],
      explanation: "Mom-джинсы свободны от бедра, а буткат расширяется от колена."
    }
  },
  {
    slug: "photo-describe",
    format: "photo_describe", // <--- добавить
    category: "photo",
    title: "PhotoDescribe",
    titleRu: "Опиши образ",
    tag: "Фото",
    description: "Опишите образ своими словами.",
    component: PhotoDescribe,
    sample: {
      prompt: "Опишите образ: вещь, фактура, обувь.",
      keywords: [{ re: "ажур", label: "ажур", weight: 1 }],
      explanation: "Белый вязаный топ ажурной вязки...",
      photo: { slot: "p-l1-crochet" }
    }
  },
  {
    slug: "photo-flashcards",
    format: "photo_flashcards", // <--- добавить
    category: "photo",
    title: "PhotoFlashcards",
    titleRu: "Флешкарты",
    tag: "Фото",
    description: "Режим изучения: фото спереди, разбор на обороте.",
    component: PhotoFlashcards,
    sample: {
      cards: [
        {
          photo: { slot: "p-l1-overalls" },
          title: "Джинсовый комбинезон",
          composition: "Голубой wide-leg, лямки.",
          where: "Прогулки, фестивали",
          tip: "Комбинезон диктует пропорции, остальное должно быть минимальным."
        }
      ]
    }
  },

  {
    slug: "cinematic-caption",
    format: "cinematic_caption",
    category: "photo",
    title: "CinematicCaptionQuiz",
    titleRu: "Кинематографический капшен (SisFlow)",
    tag: "SisFlow",
    description: "Раздельное впитывание образа и текста с глубинным тестом на ловушки Евгения.",
    component: CinematicCaptionQuiz,
    sample: {
      caption: {
        text: "Шёлк не прощает суеты. Он скользит только по расслабленным плечам.",
        timing: { image_first_ms: 2500, text_fade_ms: 1200 }
      },
      quiz: {
        prompt: "Евгения, вчитайся. О чем на самом деле этот капшен?",
        options: [
          {
            text: "Нужно купить дорогое шелковое платье, чтобы выглядеть хорошо",
            trap_type: "envy_appearance",
            trap_feedback: "Евгений услышал призыв к потреблению и зависти. Выдохни. Ингрид не про покупки."
          },
          {
            text: "Ткань диктует твое физическое состояние: чтобы она смотрелась, ты должна замедлиться и расслабить тело",
            correct: true,
            feedback: "Верно, умница. Ты увидела связь между фактурой и твоей соматикой. Расслабь плечи."
          },
          {
            text: "Шёлк — это сложная ткань, требующая особого ухода и химчистки",
            trap_type: "male_logic",
            trap_feedback: "Евгений включил бытовую логику и уход за вещами. Останови его. Мы говорим об ощущениях."
          }
        ],
        answer: 1
      },
      photo: { slot: "p-silk-mirror" } // Убедись, что этот слот есть в твоем photoSlotContext, или замени на любой существующий (например, 'p-l1-dress')
    }
  },
  {
    // ── Пилотный модуль «Color Lock» (обёртка над ColorPaletteQuiz) ────────
    // 5 уровней × 8 раундов = 40 раундов. Прогрессия и контент — внутри
    // flow/colorLockContent.js и flow/colorLockProgression.js.
    // standalone: true — Practice.jsx запустит его напрямую через sample.
    slug: "color-lock-module",
    format: "color_lock_module",
    category: "flow",
    title: "ColorLockModule",
    titleRu: "Color Lock — цветовой импринтинг",
    tag: "SisFlow",
    level: 2,
    description: "5 уровней, 40 раундов. Прогрессия, розовая валюта, единая телеметрия попыток + QuizResult.",
    component: ColorLockModule,
    standalone: true,
    sample: {
      id: "color-lock-module",
      title: "Color Lock",
      instruction: "Цветовой импринтинг. Узнавай розовый, собирай палитры, формировай цветовое тело.",
      // persistKey по умолчанию: "sisflow_color_lock_pilot"
      // progression переопределяется через sample.progression (см. colorLockProgression.js)
    }
  },

  {
    // ── Аффирмационный цикл (FLOW-A1) ─────────────────────────────────────
    // Ритмичное повторение аффирмаций с таймером. Базовый conditioning-слой.
    // standalone: true — Practice.jsx запустит его напрямую через sample.
    slug: "affirmation-loop",
    format: "affirmation_loop",
    category: "flow",
    title: "AffirmationLoop",
    titleRu: "Аффирмационный цикл",
    tag: "SisFlow",
    level: 1,
    description: "Ритмичное повторение аффирмаций: фраза → состояние. 7 повторов × интервал.",
    component: AffirmationLoop,
    standalone: true,
    sample: {
      id: "affirmation-loop-demo",
      title: "Аффирмационный цикл",
      instruction: "Повторяй фразу вслух или про себя в заданном ритме.",
      repeats: 7,
      interval_ms: 4000,
      phrases: [
        { id: "a01", text: "Я разрешаю себе быть мягкой.", hint: "Глубокий вдох на каждый повтор.", praise: "Хорошая девочка" },
        { id: "a02", text: "Мне нравится быть девочкой.", hint: "Произноси медленно, без спешки.", praise: "Хорошая девочка" },
        { id: "a03", text: "Я привлекаю мужчин.", hint: "Представь взгляд, направленный на тебя.", praise: "Хорошая девочка" }
      ]
    }
  },


  {
    slug: "video-session",
    format: "video_session",
    category: "flow",
    title: "TrackedVideoSession",
    titleRu: "Видео-сессия",
    tag: "SisFlow",
    level: 2,
    description: "Видео с контролем просмотра, анти-skip и пост-подтверждением.",
    component: TrackedVideoSession,
    standalone: true,
    sample: {
      id: "video-session-demo",
      title: "Видео-сессия",
      instruction: "Досмотри материал. Просто открыть ссылку недостаточно.",
      src: "/media/demo.mp4",
      min_watch_ratio: 0.8,
      min_max_position_ratio: 0.9,
      max_focus_lost: 3,
      forbid_forward_seek: true,
      require_post_action: true,
      post_prompt: "Что закрепилось сильнее всего?"
    }
  },



  {
    // ── Дневные квесты (FLOW-E3) ──────────────────────────────────────────
    // Сводка 3-5 микро-задач на день + розовая валюта. Дашборд агрегирует
    // прогресс, реальный запуск конкретного упражнения делает платформа.
    slug: "daily-quest-dashboard",
    format: "daily_quest_dashboard",
    category: "flow",
    title: "DailyQuestDashboard",
    titleRu: "Дневные квесты",
    tag: "SisFlow",
    level: 2,
    description: "Микро-задачи на день, связывающие все движки в единую практику + валюта.",
    component: DailyQuestDashboard,
    standalone: true,
    sample: {
      id: "daily-quest-demo",
      title: "Дневные квесты",
      instruction: "Микро-задачи на сегодня. Отметь то, что выполнила.",
      currency_name: "лепестки",
      currency_per_quest: 5,
      bonus_for_all: 10,
      quests: [
        { id: "q01", title: "Цветовая палитра", group: "conditioning", description: "1 сессия Color Lock: выбрать розовый среди 8 цветов.", open_url: "/practice?slug=color-lock-module", check_in: false, reward: 5 },
        { id: "q02", title: "Аффирмация дня", group: "conditioning", description: "1 цикл аффирмаций (7 повторов).", open_url: "/practice?slug=affirmation-loop", check_in: false, reward: 5 },
        { id: "q03", title: "Дневник рефлексии", group: "psychology", description: "Ответить на 3 промпта сегодняшнего дня.", open_url: "/practice?slug=reflection-diary", check_in: false, reward: 5 },
        { id: "q04", title: "Женский час", group: "ritual", description: "30 минут в женском образе (одежда, голос, жесты).", check_in: true, reward: 5 }
      ]
    }
  },

  {
    // ── Дневник рефлексии (FLOW-B3) ───────────────────────────────────────
    // Ежедневный самоотчёт по промптам. Самонаблюдение, не оценочный.
    // Тексты ответов НЕ уходят в телеметрию — только мета (слов, настроение).
    slug: "reflection-diary",
    format: "reflection_diary",
    category: "flow",
    title: "ReflectionDiary",
    titleRu: "Дневник рефлексии",
    tag: "SisFlow",
    level: 2,
    description: "Ежедневный самоотчёт по промптам. Самонаблюдение + нормализация стыда.",
    component: ReflectionDiary,
    standalone: true,
    sample: {
      id: "reflection-diary-demo",
      title: "Дневник рефлексии",
      instruction: "Ответь на вопросы сегодняшнего дня. Ответы сохраняются только у тебя.",
      min_words: 20,
      prompts: [
        { id: "r01", text: "Что сегодня было сложнее всего?", placeholder: "Опиши момент и свои чувства...", mood_options: ["спокойствие", "тревога", "стыд", "радость", "усталость"] },
        { id: "r02", text: "В какой момент я почувствовала себя женственной?", placeholder: "Конкретная ситуация, тело, реакция...", mood_options: ["спокойствие", "тревога", "стыд", "радость", "усталость"] },
        { id: "r03", text: "Какой мужской паттерн я поймала сегодня?", placeholder: "Слово, жест, реакция...", mood_options: ["спокойствие", "тревога", "стыд", "радость", "усталость"] }
      ]
    }
  },

  {
    // ── Трекер настроения (FLOW-C1, Sprint 1 P0) ──────────────────────────
    // Быстрый ежедневный чек-ин: шкала + эмоция + контекст.
    // standalone: true — Practice.jsx запустит его напрямую через sample.
    slug: "mood-tracker",
    format: "mood_tracker",
    category: "flow",
    title: "MoodTracker",
    titleRu: "Трекер настроения",
    tag: "SisFlow",
    level: 1,
    description: "3 вопроса в день: шкала, ведущая эмоция, контекст. Строит тренд для RegressionDetector.",
    component: MoodTracker,
    standalone: true,
    sample: {
      id: "mood-tracker-demo",
      title: "Трекер настроения",
      instruction: "Три коротких вопроса. Это не терапия, это самонаблюдение.",
      mood_scale: 5,
      emotions: ["спокойствие", "тревога", "стыд", "радость", "усталость", "нежность"],
      require_context: true
    }
  },

  {
    // ── Структурированный дневник (FLOW-B1, Sprint 1 P0) ─────────────────
    // Длинная рефлексия с промптами, шкалой важности и тегами. Хранит историю.
    // standalone: true — Practice.jsx запустит его напрямую через sample.
    slug: "journal",
    format: "journal",
    category: "flow",
    title: "JournalComponent",
    titleRu: "Структурированный дневник",
    tag: "SisFlow",
    level: 2,
    description: "Разбор события: промпты → шкала важности → теги. История записей у пользователя.",
    component: JournalComponent,
    standalone: true,
    sample: {
      id: "journal-demo",
      title: "Структурированный дневник",
      instruction: "Запиши событие и разбери его. Записи остаются у тебя.",
      min_words: 30,
      importance_scale: 5,
      suggested_tags: ["тело", "голос", "общение", "одежда", "стыд", "радость"],
      prompts: [
        { id: "j01", text: "Опиши событие, которое сегодня тебя зацепило.", placeholder: "Что произошло, где, с кем, что ты сделала?" },
        { id: "j02", text: "Что ты почувствовала в теле?", placeholder: "Плечи, челюсть, дыхание, живот..." }
      ]
    }
  },

  {
    // ── Система достижений (FLOW-D1, Sprint 1 P0) ────────────────────────
    // Бейджи, уровни, XP. Читает прогресс из localStorage других модулей.
    // standalone: true — Practice.jsx запустит его напрямую через sample.
    slug: "achievements",
    format: "achievement_system",
    category: "flow",
    title: "AchievementSystem",
    titleRu: "Достижения",
    tag: "SisFlow",
    level: 1,
    description: "Бейджи за регулярную практику. Открываются автоматически из твоих локальных записей.",
    component: AchievementSystem,
    standalone: true,
    sample: {
      id: "achievements-demo",
      title: "Достижения",
      instruction: "Бейджи за регулярную практику. Открываются автоматически.",
      xp_per_badge: 50,
      level_step: 100
    }
  },

  {
    // ── Вокальный тренажёр (FLOW-E1, Sprint 2 P1) ─────────────────────────
    // Pitch-детекция через Web Audio API, целевой женский F0 165-255 Hz.
    slug: "audio-trainer",
    format: "audio_trainer",
    category: "flow",
    title: "AudioTrainer",
    titleRu: "Вокальный тренажёр",
    tag: "SisFlow",
    level: 2,
    description: "Запись с микрофона, детекция F0 автокорреляцией, оценка каденции и громкости. Цель — розовый диапазон.",
    component: AudioTrainer,
    standalone: true,
    sample: {
      id: "audio-trainer-demo",
      title: "Вокальный тренажёр",
      instruction: "Говори фразы вслух. Цель — удержать высоту голоса в розовом диапазоне.",
      target_pitch_min: 165,
      target_pitch_max: 255,
      reference_pitch: 210,       // эталон для кнопки «послушать цель» (Hz)
      phrase: "Я разрешаю себе быть мягкой.",
      warmup_seconds: 6,           // пауза-разминка перед основной фразой
      help_url: "https://www.reneeyoxon.com/blog/trans-voice-training-every-day-what-daily-practice-actually-looks-like",
      session_seconds: 30
    }
  },

  {
    // ── Зеркальный режим (FLOW-F1, Sprint 2 P1) ──────────────────────────
    // Webcam + серия заданий-взглядов. Без ML — самонаблюдение через зеркало.
    slug: "mirror-mode",
    format: "mirror_mode",
    category: "flow",
    title: "MirrorMode",
    titleRu: "Зеркальный режим",
    tag: "SisFlow",
    level: 1,
    description: "Камера + серия заданий (взгляд в глаза, улыбка, плечи). Учит замечать реакцию на своё отражение.",
    component: MirrorMode,
    standalone: true,
    sample: {
      id: "mirror-mode-demo",
      title: "Зеркальный режим",
      instruction: "Включи камеру и пройди серию заданий-взглядов.",
      task_seconds: 12,
      tasks: [
        { id: "m01", text: "Посмотри себе в глаза. Не отводи взгляд.", hint: "Если страшно — это нормально. Просто смотри." },
        { id: "m02", text: "Медленно улыбнись себе.", hint: "Не натянуто. Как будто встретила подругу." },
        { id: "m03", text: "Опусти плечи вниз и назад.", hint: "Почувствуй, как уходит напряжение." },
        { id: "m04", text: "Скажи вслух: «Я рада тебя видеть».", hint: "Глядя в свои глаза." }
      ]
    }
  },

  {
    // ── Анализатор позы (FLOW-G1, Sprint 2 P1) ───────────────────────────
    // Computer vision без ML: центроид яркости верхней трети → положение головы,
    // наклон по разнице половин, стабильность, motion-энергия.
    slug: "pose-analyzer",
    format: "pose_analyzer",
    category: "flow",
    title: "PoseAnalyzer",
    titleRu: "Анализатор позы",
    tag: "SisFlow",
    level: 2,
    description: "Анализ позы через webcam без ML-моделей: положение головы, наклон, стабильность, движение.",
    component: PoseAnalyzer,
    standalone: true,
    sample: {
      id: "pose-analyzer-demo",
      title: "Анализатор позы",
      instruction: "Встань перед камерой. Анализатор оценит положение головы, наклон и стабильность.",
      session_seconds: 30,
      tilt_warn_deg: 8
    }
  },

  {
    // ── Планировщик рутины (FLOW-H1, Sprint 2 P1) ────────────────────────
    // Cron-like расписание практик + отметка выполнения + уведомления.
    slug: "routine-scheduler",
    format: "routine_scheduler",
    category: "flow",
    title: "RoutineScheduler",
    titleRu: "Планировщик рутины",
    tag: "SisFlow",
    level: 1,
    description: "Составь расписание практик по дням и времени. Уведомления, streak, контроль пропусков.",
    component: RoutineScheduler,
    standalone: true,
    sample: {
      id: "routine-scheduler-demo",
      title: "Планировщик рутины",
      instruction: "Составь расписание практик и отмечай выполнения.",
      default_routines: [
        { id: "r1", label: "Аффирмации", module: "/flow/affirmations", days: [1, 2, 3, 4, 5], time: "08:30" },
        { id: "r2", label: "Трекер настроения", module: "/flow/mood", days: [0, 1, 2, 3, 4, 5, 6], time: "21:00" }
      ]
    }
  },

  {
    // ── Coach-канал (FLOW-I1, Sprint 3 P2) ───────────────────────────────
    // Guided-плейлисты: аудио-файлы или TTS из текста. Прогресс прослушивания.
    slug: "coach-channel",
    format: "coach_channel",
    category: "flow",
    title: "CoachChannel",
    titleRu: "Coach-канал",
    tag: "SisFlow",
    level: 1,
    description: "Guided-аудио: плейлисты сессий. Каждый трек — реальный mp3 или синтез речи из текста.",
    component: CoachChannel,
    standalone: true,
    sample: {
      id: "coach-channel-demo",
      title: "Coach-канал",
      instruction: "Ведущая проговаривает практики. Слушай в наушниках."
    }
  },

  {
    // ── Гипно-индукция (FLOW-J1, Sprint 3 P2) ───────────────────────────
    // Спираль + бинауральный ритм (Web Audio) + таймер по фазам. С экраном согласия.
    slug: "hypnosis-player",
    format: "hypnosis_player",
    category: "flow",
    title: "HypnosisPlayer",
    titleRu: "Гипно-индукция",
    tag: "SisFlow",
    level: 3,
    description: "Гипно-индукция: вращающаяся спираль + бинауральный ритм + фазы. Только осознанно, с согласием.",
    component: HypnosisPlayer,
    standalone: true,
    sample: {
      id: "hypnosis-player-demo",
      title: "Гипно-индукция",
      instruction: "Сядь удобно, надень наушники, смотри в центр спирали.",
      base_freq: 200,
      beat_freq: 6,
      spiral_rpm: 6,
      phases: [
        { id: "induction", label: "Индукция", seconds: 60 },
        { id: "deepen", label: "Углубление", seconds: 120 },
        { id: "stable", label: "Стабилизация", seconds: 180 },
        { id: "exit", label: "Выход", seconds: 60 }
      ]
    }
  },

  {
    // ── Библиотека голосов (FLOW-L1, Sprint 4) ────────────────────────────
    // Каталог женских звуков: слушай и копируй. Связка с AudioTrainer как эталон.
    slug: "voice-library",
    format: "voice_library",
    category: "flow",
    title: "VoiceLibrary",
    titleRu: "Библиотека голосов",
    tag: "SisFlow",
    level: 1,
    description: "Женские образцы: гласные, фразы, вокализации, интонации. Слушай, копируй, ставь как эталон для вокального тренажёра.",
    component: VoiceLibrary,
    standalone: true,
    sample: {
      id: "voice-library-demo",
      title: "Библиотека голосов",
      instruction: "Слушай женские образцы и копируй их. Выбранный звук можно поставить как эталон в вокальном тренажёре.",
      categories: [
        {
          id: "vowels",
          label: "Гласные и слоги",
          tag: "base",
          sounds: [
            { id: "v01", label: "«а» — мягкое", src_type: "tts", tts: "а-а-а", f0_target: 210, duration_s: 3 },
            { id: "v02", label: "«ми-мя» — ласково", src_type: "tts", tts: "ми-мя-мя", f0_target: 220, duration_s: 4 },
            { id: "v03", label: "«м-м-м» — тёплое", src_type: "tts", tts: "м-м-м", f0_target: 200, duration_s: 3 }
          ]
        },
        {
          id: "phrases",
          label: "Слова и фразы",
          tag: "speech",
          sounds: [
            { id: "p01", label: "Привет", src_type: "tts", tts: "Привет", f0_target: 200, speaker: "девушка", emotion: "нейтрально" },
            { id: "p02", label: "Правда?", src_type: "tts", tts: "Правда?", f0_target: 220, speaker: "девушка", emotion: "удивление" },
            { id: "p03", label: "Я разрешаю себе быть мягкой", src_type: "tts", tts: "Я разрешаю себе быть мягкой", f0_target: 210, speaker: "девушка", emotion: "спокойствие" }
          ]
        },
        {
          id: "vocs",
          label: "Эмоциональные вокализации",
          tag: "emotion",
          sounds: [
            { id: "e01", label: "Стоны — короткая дорожка", src_type: "recorded", audio_url: "/voices/female/moan_15s.mp3", f0_target: 230, emotion: "удовольствие", adult: true },
            { id: "e02", label: "Удовольствие — длинная", src_type: "recorded", audio_url: "/voices/female/moan_long.mp3", f0_target: 220, emotion: "удовольствие", adult: true },
            { id: "e03", label: "Короткий cue-стон", src_type: "recorded", audio_url: "/voices/female/moan_cue_1s.mp3", f0_target: 240, emotion: "удовольствие", adult: true }
          ]
        },
        {
          id: "oral",
          label: "Оральные звуки (18+)",
          tag: "oral",
          sounds: [
            { id: "o01", label: "Минет — 32 секунды", src_type: "recorded", audio_url: "/voices/female/suck_32s.mp3", f0_target: 0, emotion: "орально", adult: true },
            { id: "o02", label: "Сосание — длинная дорожка", src_type: "recorded", audio_url: "/voices/female/suck_long.mp3", f0_target: 0, emotion: "орально", adult: true }
          ]
        },
        {
          id: "foley",
          label: "Фоли: ремень, замок, ширинка",
          tag: "foley",
          sounds: [
            { id: "f01", label: "Ремень-пряжка — полный", src_type: "recorded", audio_url: "/voices/foley/belt_buckle.wav", f0_target: 0, emotion: "триггер" },
            { id: "f02", label: "Ремень — удар 1.2 с", src_type: "recorded", audio_url: "/voices/foley/belt_buckle_hit.wav", f0_target: 0, emotion: "триггер" },
            { id: "f03", label: "Щелчок пряжки", src_type: "recorded", audio_url: "/voices/foley/buckle_click.mp3", f0_target: 0, emotion: "триггер" }
          ]
        },
        {
          id: "scenes",
          label: "Контекстные сцены (18+)",
          tag: "scene",
          sounds: [
            { id: "s01", label: "Акцент (18+)", src_type: "recorded", audio_url: "/voices/female/accent_18plus.mp3", f0_target: 0, context: "интим", adult: true }
          ]
        }
      ],
      allow_upload: true,
      upload_categories: ["user"]
    }
  },

  {
    // ── Детектор откатов (FLOW-K1, Sprint 3 P2) ──────────────────────────
    // Агрегирует данные всех модулей из localStorage, ищет 6 паттернов регрессии.
    slug: "regression-detector",
    format: "regression_detector",
    category: "flow",
    title: "RegressionDetector",
    titleRu: "Детектор откатов",
    tag: "SisFlow",
    level: 2,
    description: "Анализирует локальные данные практики и подсвечивает паттерны регрессии с рекомендациями.",
    component: RegressionDetector,
    standalone: true,
    sample: {
      id: "regression-detector-demo",
      title: "Детектор откатов",
      instruction: "Анализирует твои локальные данные и подсвечивает паттерны регрессии."
    }
  }
]);

export const CATEGORIES = buildExerciseCategories(EXERCISES);
