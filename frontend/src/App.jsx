import { BrowserRouter, Routes, Route, Navigate } from "react-router-dom";
//import CourseCatalog from "./catalog2/CourseCatalog";
import LearningScreen from "./learning/LearningScreen";
import AppShell from "./appshell/AppShell";
import { LearningProvider } from "./appshell/LearningContext";
import Practice from "./practice/Practice";
import LessonsScreen from "./lessons/LessonsScreen";
import GlossaryScreen from "./glossary/GlossaryScreen";
import KbListScreen from "./kb/KbListScreen";
import KbNoteScreen from "./kb/KbNoteScreen";
import KbEditScreen from "./kb/KbEditScreen";
import SettingsScreen from "./settings/SettingsScreen";
import ProgressScreen from "./progress/ProgressScreen";
import ProgressOverviewScreen from "./progress/ProgressOverviewScreen";
import SkillMasteryScreen from "./progress/SkillMasteryScreen";
import ActivityHistoryScreen from "./history/ActivityHistoryScreen";
import LearningListScreen from "./learning-list/LearningListScreen";
import CourseTransitionGraph from "./course-graph/CourseTransitionGraph";
import AIChatScreen from "./ai/AIChatScreen";
import AIRoleAdminScreen from "./ai/AIRoleAdminScreen";
import CourseAuthoringScreen from "./course-authoring/CourseAuthoringScreen";
import AssignmentsScreen from "./assignments/AssignmentsScreen";
import CalendarScreen from "./assignments/CalendarScreen";
import ConversationPermissionsAdmin from "./admin/ConversationPermissionsAdmin";

import LadyPhotoCoursePlayer from "./learning/LadyPhotoCoursePlayer";

import Sandbox from "./learning/Sandbox";

// ── SisFlow conditioning-модули как отдельные экраны (помимо Practice) ───
import AffirmationLoop from "./exercices/flow/AffirmationLoop";
import DailyQuestDashboard from "./exercices/flow/DailyQuestDashboard";
import ReflectionDiary from "./exercices/flow/ReflectionDiary";

// ── SisFlow Sprint 1 (P0): трекер настроения, дневник, достижения ──────────
import MoodTracker from "./exercices/flow/MoodTracker";
import JournalComponent from "./exercices/flow/JournalComponent";
import AchievementSystem from "./exercices/flow/AchievementSystem";

// ── SisFlow Sprint 2-3 (P1/P2): аудио, зеркало, поза, рутина, канал, гипноз, детектор ─
import AudioTrainer from "./exercices/flow/AudioTrainer";
import MirrorMode from "./exercices/flow/MirrorMode";
import PoseAnalyzer from "./exercices/flow/PoseAnalyzer";
import RoutineScheduler from "./exercices/flow/RoutineScheduler";
import CoachChannel from "./exercices/flow/CoachChannel";
import HypnosisPlayer from "./exercices/flow/HypnosisPlayer";
import RegressionDetector from "./exercices/flow/RegressionDetector";

function App() {
    return (
        <BrowserRouter>
            <LearningProvider>
                <AppShell>
                    <Routes>
                        <Route path="/" element={<Navigate to="/learning" replace />} />
                        {/* <Route path="/" element={<CourseCatalog />} /> */}
                        <Route path="/learning/:id" element={<LearningScreen />} />
                        <Route path="/learning" element={<LearningListScreen />} />
                        <Route path="/assignments" element={<AssignmentsScreen />} />
                        <Route path="/calendar" element={<CalendarScreen />} />
                        <Route path="/ai" element={<AIChatScreen />} />
                        <Route path="/ai/roles" element={<AIRoleAdminScreen />} />
                        <Route path="/trainer" element={<Navigate to="/ai?role=trainer" replace />} />
                        <Route path="/psychologist" element={<Navigate to="/ai?role=psychologist" replace />} />
                        <Route path="/owner" element={<Navigate to="/ai?role=owner" replace />} />
                        <Route path="/course-graph" element={<CourseTransitionGraph />} />
                        <Route path="/course-authoring" element={<CourseAuthoringScreen />} />
                        <Route path="/lessons" element={<LessonsScreen />} />
                        <Route path="/progress" element={<ProgressScreen />} />
                        <Route path="/dashboards/skill-mastery" element={<SkillMasteryScreen />} />
                        <Route path="/dashboards/activity" element={<ProgressOverviewScreen />} />
                        <Route path="/history" element={<ActivityHistoryScreen />} />
                        <Route path="/practice" element={<Practice />} />
                        <Route path="/settings" element={<SettingsScreen />} />
                        <Route path="/settings/authorization" element={<ConversationPermissionsAdmin />} />
                        <Route path="/glossary" element={<GlossaryScreen />} />
                        <Route path="/kb" element={<KbListScreen />} />
                        <Route path="/kb/new" element={<KbEditScreen />} />
                        <Route path="/kb/:code" element={<KbNoteScreen />} />
                        <Route path="/kb/:code/edit" element={<KbEditScreen />} />
                        <Route path="/lady" element={<LadyPhotoCoursePlayer />} />
                        <Route path="/sandbox" element={<Sandbox />} />

                        {/* SisFlow conditioning-экраны (standalone) */}
                        <Route path="/flow/affirmations" element={
                            <AffirmationLoop exercise={{
                                id: "affirmation-screen",
                                title: "Аффирмационный цикл",
                                instruction: "Повторяй фразу вслух или про себя в заданном ритме.",
                                repeats: 7,
                                interval_ms: 4000,
                                phrases: [
                                    { id: "a01", text: "Я разрешаю себе быть мягкой.", hint: "Глубокий вдох на каждый повтор.", praise: "Хорошая девочка" },
                                    { id: "a02", text: "Мне нравится быть девочкой.", hint: "Произноси медленно, без спешки.", praise: "Хорошая девочка" },
                                    { id: "a03", text: "Я привлекаю мужчин.", hint: "Представь взгляд, направленный на тебя.", praise: "Хорошая девочка" }
                                ]
                            }} />
                        } />
                        <Route path="/flow/quests" element={
                            <DailyQuestDashboard exercise={{
                                id: "daily-quest-screen",
                                title: "Дневные квесты",
                                instruction: "Микро-задачи на сегодня. Отметь то, что выполнила.",
                                currency_name: "лепестки",
                                currency_per_quest: 5,
                                bonus_for_all: 10,
                                quests: [
                                    { id: "q01", title: "Цветовая палитра", group: "conditioning", description: "1 сессия Color Lock: выбрать розовый среди 8 цветов.", open_url: "/practice?slug=color-lock-module", check_in: false, reward: 5 },
                                    { id: "q02", title: "Аффирмация дня", group: "conditioning", description: "1 цикл аффирмаций (7 повторов).", open_url: "/flow/affirmations", check_in: false, reward: 5 },
                                    { id: "q03", title: "Дневник рефлексии", group: "psychology", description: "Ответить на 3 промпта сегодняшнего дня.", open_url: "/flow/diary", check_in: false, reward: 5 },
                                    { id: "q04", title: "Женский час", group: "ritual", description: "30 минут в женском образе (одежда, голос, жесты).", check_in: true, reward: 5 }
                                ]
                            }} />
                        } />
                        <Route path="/flow/diary" element={
                            <ReflectionDiary exercise={{
                                id: "reflection-diary-screen",
                                title: "Дневник рефлексии",
                                instruction: "Ответь на вопросы сегодняшнего дня. Ответы сохраняются только у тебя.",
                                min_words: 20,
                                prompts: [
                                    { id: "r01", text: "Что сегодня было сложнее всего?", placeholder: "Опиши момент и свои чувства...", mood_options: ["спокойствие", "тревога", "стыд", "радость", "усталость"] },
                                    { id: "r02", text: "В какой момент я почувствовала себя женственной?", placeholder: "Конкретная ситуация, тело, реакция...", mood_options: ["спокойствие", "тревога", "стыд", "радость", "усталость"] },
                                    { id: "r03", text: "Какой мужской паттерн я поймала сегодня?", placeholder: "Слово, жест, реакция...", mood_options: ["спокойствие", "тревога", "стыд", "радость", "усталость"] }
                                ]
                            }} />
                        } />

                        {/* SisFlow Sprint 1 (P0) — standalone-экраны */}
                        <Route path="/flow/mood" element={
                            <MoodTracker exercise={{
                                id: "mood-tracker-screen",
                                title: "Трекер настроения",
                                instruction: "Три коротких вопроса. Это не терапия, это самонаблюдение.",
                                mood_scale: 5,
                                emotions: ["спокойствие", "тревога", "стыд", "радость", "усталость", "нежность"],
                                require_context: true
                            }} />
                        } />
                        <Route path="/flow/journal" element={
                            <JournalComponent exercise={{
                                id: "journal-screen",
                                title: "Структурированный дневник",
                                instruction: "Запиши событие и разбери его. Записи остаются у тебя.",
                                min_words: 30,
                                importance_scale: 5,
                                suggested_tags: ["тело", "голос", "общение", "одежда", "стыд", "радость"],
                                prompts: [
                                    { id: "j01", text: "Опиши событие, которое сегодня тебя зацепило.", placeholder: "Что произошло, где, с кем, что ты сделала?" },
                                    { id: "j02", text: "Что ты почувствовала в теле?", placeholder: "Плечи, челюсть, дыхание, живот..." }
                                ]
                            }} />
                        } />
                        <Route path="/flow/achievements" element={
                            <AchievementSystem exercise={{
                                id: "achievements-screen",
                                title: "Достижения",
                                instruction: "Бейджи за регулярную практику. Открываются автоматически.",
                                xp_per_badge: 50,
                                level_step: 100
                            }} />
                        } />

                        {/* SisFlow Sprint 2-3 (P1/P2) — standalone-экраны */}
                        <Route path="/flow/audio" element={
                            <AudioTrainer exercise={{
                                id: "audio-trainer-screen",
                                title: "Вокальный тренажёр",
                                instruction: "Говори фразы вслух. Цель — удержать высоту голоса в розовом диапазоне.",
                                target_pitch_min: 165,
                                target_pitch_max: 255,
                                phrase: "Я разрешаю себе быть мягкой.",
                                session_seconds: 30
                            }} />
                        } />
                        <Route path="/flow/mirror" element={
                            <MirrorMode exercise={{
                                id: "mirror-mode-screen",
                                title: "Зеркальный режим",
                                instruction: "Включи камеру и пройди серию заданий-взглядов.",
                                task_seconds: 12,
                                tasks: [
                                    { id: "m01", text: "Посмотри себе в глаза. Не отводи взгляд.", hint: "Если страшно — это нормально. Просто смотри." },
                                    { id: "m02", text: "Медленно улыбнись себе.", hint: "Не натянуто. Как будто встретила подругу." },
                                    { id: "m03", text: "Опусти плечи вниз и назад.", hint: "Почувствуй, как уходит напряжение." },
                                    { id: "m04", text: "Скажи вслух: «Я рада тебя видеть».", hint: "Глядя в свои глаза." }
                                ]
                            }} />
                        } />
                        <Route path="/flow/pose" element={
                            <PoseAnalyzer exercise={{
                                id: "pose-analyzer-screen",
                                title: "Анализатор позы",
                                instruction: "Встань перед камерой. Анализатор оценит положение головы, наклон и стабильность.",
                                session_seconds: 30,
                                tilt_warn_deg: 8
                            }} />
                        } />
                        <Route path="/flow/routine" element={
                            <RoutineScheduler exercise={{
                                id: "routine-scheduler-screen",
                                title: "Планировщик рутины",
                                instruction: "Составь расписание практик и отмечай выполнения."
                            }} />
                        } />
                        <Route path="/flow/coach" element={
                            <CoachChannel exercise={{
                                id: "coach-channel-screen",
                                title: "Coach-канал",
                                instruction: "Ведущая проговаривает практики. Слушай в наушниках."
                            }} />
                        } />
                        <Route path="/flow/hypnosis" element={
                            <HypnosisPlayer exercise={{
                                id: "hypnosis-player-screen",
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
                            }} />
                        } />
                        <Route path="/flow/regression" element={
                            <RegressionDetector exercise={{
                                id: "regression-detector-screen",
                                title: "Детектор откатов",
                                instruction: "Анализирует твои локальные данные и подсвечивает паттерны регрессии."
                            }} />
                        } />

                    </Routes>
                </AppShell>
            </LearningProvider>
        </BrowserRouter>
    );
}

export default App;
