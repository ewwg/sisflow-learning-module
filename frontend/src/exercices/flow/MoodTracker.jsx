/**
 * MoodTracker.jsx — формат FLOW-C1 «Трекер настроения» (mood_tracker).
 * SISFLOW Learning Module V2 — Sprint 1 (P0).
 *
 * Назначение: быстрый ежедневный чек-ин эмоционального состояния.
 * 3 вопроса: общее настроение (шкала 1..5), ведущая эмоция дня (одна из),
 * одна строка-контекст («что на это повлияло»). Длительность сессии < 30 c.
 *
 * Цель модуля — не терапия, а самонаблюдение. Накопленные данные дают
 * пользователю тренд «я стабильнее на неделе, когда делаю аффирмации»,
 * а RegressionDetector'у (Sprint 2) — вход для анализа откатов.
 *
 * Схема упражнения (standalone, content из registry.jsx → sample):
 * {
 *   id: 'mood-tracker-demo',
 *   title: 'Трекер настроения',
 *   instruction: 'Три коротких вопроса. Это не терапия, это самонаблюдение.',
 *   mood_scale: 5,                  // 1..5, по умолчанию 5
 *   emotions: ['спокойствие','тревога','стыд','радость','усталость','нежность'],
 *   require_context: true,          // обязательно ли поле «что повлияло»
 * }
 *
 * Прогресс:
 *   persistKey — ключ localStorage для массива чек-инов {date, mood, emotion, context};
 *   onComplete({ id, entry, streak, total_entries }) — после сохранения;
 *   onProgress не используется — чек-ин атомарен.
 *
 * Телеметрия: trackActivityEvent:
 *   mood_checkin_started  — старт;
 *   mood_checkin_step     — переход между шагами;
 *   mood_checkin_saved    — финал с записью.
 *
 * Приватность: текст контекста НЕ уходит в телеметрию — только длина (chars),
 * настроение и выбранная эмоция. Это же правило действует в ReflectionDiary.
 */

import React, { useMemo, useState } from "react";
import { trackActivityEvent } from "../../lib/telemetry";
import "./moodTracker.css";

const DEFAULT_EMOTIONS = [
  "спокойствие",
  "тревога",
  "стыд",
  "радость",
  "усталость",
  "нежность",
];

const MOOD_LABELS = ["", "Тяжело", "Низкое", "Среднее", "Хорошее", "Светло"];

function todayKey(d = new Date()) {
  return d.toISOString().slice(0, 10); // YYYY-MM-DD
}

function safeReadEntries(persistKey) {
  try {
    const raw = window.localStorage.getItem(persistKey);
    if (!raw) return [];
    const parsed = JSON.parse(raw);
    return Array.isArray(parsed) ? parsed : [];
  } catch {
    return [];
  }
}

function safeWriteEntries(persistKey, entries) {
  try {
    window.localStorage.setItem(persistKey, JSON.stringify(entries));
  } catch { /* приватный режим — игнорируем */ }
}

function computeStreak(entries) {
  // считаем подряд идущие дни, заканчивающиеся сегодня или вчера
  if (!entries.length) return 0;
  const days = new Set(entries.map((e) => e.date));
  let streak = 0;
  let cursor = new Date();
  // позволяем начать «вчера», если сегодня ещё не отмечали
  if (!days.has(todayKey(cursor))) {
    cursor.setDate(cursor.getDate() - 1);
    if (!days.has(todayKey(cursor))) return 0;
  }
  while (days.has(todayKey(cursor))) {
    streak += 1;
    cursor.setDate(cursor.getDate() - 1);
  }
  return streak;
}

export default function MoodTracker({ exercise = {}, onComplete }) {
  const {
    id = "mood-tracker-demo",
    title = "Трекер настроения",
    instruction = "Три коротких вопроса. Это не терапия, это самонаблюдение.",
    mood_scale: moodScaleCfg = 5,
    emotions: emotionsCfg = DEFAULT_EMOTIONS,
    require_context: requireContext = true,
  } = exercise;

  const moodScale = Math.max(2, Math.min(7, Number(moodScaleCfg) || 5));
  const emotions = useMemo(
    () => (Array.isArray(emotionsCfg) && emotionsCfg.length > 0 ? emotionsCfg : DEFAULT_EMOTIONS),
    [emotionsCfg],
  );

  const persistKey = exercise.persistKey || `sisflow_mood_${id}`;
  const [entries, setEntries] = useState(() => safeReadEntries(persistKey));
  const [step, setStep] = useState(0); // 0=mood, 1=emotion, 2=context, 3=done
  const [mood, setMood] = useState(0);
  const [emotion, setEmotion] = useState(null);
  const [context, setContext] = useState("");

  const todayEntry = useMemo(
    () => entries.find((e) => e.date === todayKey()),
    [entries],
  );
  const streak = useMemo(() => computeStreak(entries), [entries]);

  // Если сегодня уже отмечали — показываем сводку + кнопку «обновить».
  const alreadyToday = Boolean(todayEntry);

  const startCheckIn = () => {
    setStep(0);
    setMood(todayEntry?.mood || 0);
    setEmotion(todayEntry?.emotion || null);
    setContext(todayEntry?.context || "");
    trackActivityEvent("mood_checkin_started", {
      exercise_id: id,
      streak_before: streak,
      already_today: alreadyToday,
    });
  };

  const goNext = (nextStep, payload = {}) => {
    setStep(nextStep);
    trackActivityEvent("mood_checkin_step", {
      exercise_id: id,
      step: nextStep,
      ...payload,
    });
  };

  const pickMood = (v) => {
    setMood(v);
    goNext(1, { mood: v });
  };

  const pickEmotion = (e) => {
    setEmotion(e);
    goNext(2, { emotion: e });
  };

  const save = () => {
    if (requireContext && context.trim().length < 1) return;
    const entry = {
      date: todayKey(),
      mood,
      emotion,
      context: context.trim(),
      saved_at: new Date().toISOString(),
    };
    // перезаписываем сегодняшнюю запись, если была
    const next = entries.filter((e) => e.date !== entry.date);
    next.push(entry);
    next.sort((a, b) => (a.date < b.date ? -1 : 1));
    setEntries(next);
    safeWriteEntries(persistKey, next);
    const newStreak = computeStreak(next);
    setStep(3);
    trackActivityEvent("mood_checkin_saved", {
      exercise_id: id,
      mood,
      emotion,
      context_chars: entry.context.length,
      streak_after: newStreak,
      total_entries: next.length,
    });
    if (typeof onComplete === "function") {
      onComplete({ id, entry, streak: newStreak, total_entries: next.length });
    }
  };

  const restart = () => {
    setStep(0);
    setMood(0);
    setEmotion(null);
    setContext("");
  };

  // ── Фаза: уже отмечали сегодня ─────────────────────────────────────────
  if (alreadyToday && step === 0) {
    return (
      <section className="mood-tracker" data-exercise-id={id}>
        <header className="mood-tracker__header">
          <div>
            <span className="mood-tracker__eyebrow">SISFLOW · MOOD TRACKER</span>
            <h2>{title}</h2>
            <p>{instruction}</p>
          </div>
          <div className="mood-tracker__stats">
            <span>Подряд дней</span>
            <strong>{streak}</strong>
          </div>
        </header>
        <div className="mood-tracker__panel">
          <p className="mood-tracker__kicker">Сегодня уже отмечено</p>
          <div className="mood-tracker__today">
            <div>
              <span>Настроение</span>
              <strong>
                {MOOD_LABELS[todayEntry.mood] || todayEntry.mood} · {todayEntry.mood}/{moodScale}
              </strong>
            </div>
            <div>
              <span>Эмоция</span>
              <strong>{todayEntry.emotion || "—"}</strong>
            </div>
            {todayEntry.context ? (
              <div>
                <span>Контекст</span>
                <strong>{todayEntry.context}</strong>
              </div>
            ) : null}
          </div>
          <button className="mood-tracker__button" onClick={startCheckIn}>
            Обновить запись
          </button>
        </div>
      </section>
    );
  }

  // ── Фаза: выбор настроения ─────────────────────────────────────────────
  if (step === 0) {
    return (
      <section className="mood-tracker" data-exercise-id={id}>
        <header className="mood-tracker__header">
          <div>
            <span className="mood-tracker__eyebrow">SISFLOW · MOOD TRACKER</span>
            <h2>{title}</h2>
            <p>{instruction}</p>
          </div>
        </header>
        <div className="mood-tracker__panel">
          <p className="mood-tracker__kicker">Шаг 1 из 3 · Общее настроение</p>
          <h3>Как ты сейчас?</h3>
          <p className="mood-tracker__hint">
            Оцени общее состояние за день. 1 — тяжело, {moodScale} — светло. Не
            вдумывайся долго: первая реакция обычно точнее.
          </p>
          <div className="mood-tracker__scale">
            {Array.from({ length: moodScale }, (_, i) => i + 1).map((v) => (
              <button
                key={v}
                type="button"
                className={"mood-tracker__scale-btn" + (mood === v ? " is-active" : "")}
                onClick={() => pickMood(v)}
              >
                <span className="mood-tracker__scale-num">{v}</span>
                <span className="mood-tracker__scale-label">{MOOD_LABELS[v] || ""}</span>
              </button>
            ))}
          </div>
        </div>
      </section>
    );
  }

  // ── Фаза: выбор ведущей эмоции ─────────────────────────────────────────
  if (step === 1) {
    return (
      <section className="mood-tracker" data-exercise-id={id}>
        <header className="mood-tracker__header">
          <div>
            <span className="mood-tracker__eyebrow">SISFLOW · MOOD TRACKER</span>
            <h2>{title}</h2>
          </div>
          <div className="mood-tracker__stats">
            <span>Настроение</span>
            <strong>{mood}/{moodScale}</strong>
          </div>
        </header>
        <div className="mood-tracker__panel">
          <p className="mood-tracker__kicker">Шаг 2 из 3 · Ведущая эмоция</p>
          <h3>Что чувствуется сильнее всего?</h3>
          <p className="mood-tracker__hint">
            Выбери одну. Если смесью — бери ту, что давит громче. Это не
            диагноз, а заметка для тебя.
          </p>
          <div className="mood-tracker__emotions">
            {emotions.map((e) => (
              <button
                key={e}
                type="button"
                className={"mood-tracker__emotion" + (emotion === e ? " is-active" : "")}
                onClick={() => pickEmotion(e)}
              >
                {e}
              </button>
            ))}
          </div>
        </div>
      </section>
    );
  }

  // ── Фаза: контекст ─────────────────────────────────────────────────────
  if (step === 2) {
    const canSave = !requireContext || context.trim().length >= 1;
    return (
      <section className="mood-tracker" data-exercise-id={id}>
        <header className="mood-tracker__header">
          <div>
            <span className="mood-tracker__eyebrow">SISFLOW · MOOD TRACKER</span>
            <h2>{title}</h2>
          </div>
          <div className="mood-tracker__stats">
            <span>Запись</span>
            <strong>{mood}/{moodScale} · {emotion || "—"}</strong>
          </div>
        </header>
        <div className="mood-tracker__panel">
          <p className="mood-tracker__kicker">Шаг 3 из 3 · Контекст</p>
          <h3>Что на это повлияло?</h3>
          <p className="mood-tracker__hint">
            Одно предложение. Сон, общение, одежда, ссора, успех — что угодно.
            Текст остаётся только у тебя, в телеметрию уходит только длина.
          </p>
          <textarea
            className="mood-tracker__textarea"
            placeholder="Например: мало спала, но утром сделала аффирмации — стало легче."
            value={context}
            onChange={(e) => setContext(e.target.value)}
            rows={3}
            maxLength={400}
          />
          <div className="mood-tracker__row">
            <button
              type="button"
              className="mood-tracker__button mood-tracker__button--ghost"
              onClick={() => setStep(1)}
            >
              ← Назад
            </button>
            <button
              type="button"
              className="mood-tracker__button"
              disabled={!canSave}
              onClick={save}
            >
              Сохранить
            </button>
          </div>
        </div>
      </section>
    );
  }

  // ── Фаза: завершение ───────────────────────────────────────────────────
  const newStreak = computeStreak(entries);
  return (
    <section className="mood-tracker" data-exercise-id={id}>
      <header className="mood-tracker__header">
        <div>
          <span className="mood-tracker__eyebrow">SISFLOW · MOOD TRACKER</span>
          <h2>{title}</h2>
        </div>
        <div className="mood-tracker__stats">
          <span>Подряд дней</span>
          <strong>{newStreak}</strong>
        </div>
      </header>
      <div className="mood-tracker__panel">
        <p className="mood-tracker__kicker">Записано</p>
        <h3>{MOOD_LABELS[mood] || mood} · {emotion}</h3>
        {context ? <p className="mood-tracker__saved-context">«{context}»</p> : null}
        <p className="mood-tracker__hint">
          Всего записей: {entries.length}. Серия подряд: {newStreak} дн. Ежедневный
          чек-ин строит тренд, который позже увидит RegressionDetector.
        </p>
        <button className="mood-tracker__button" onClick={restart}>
          Записать заново
        </button>
      </div>
    </section>
  );
}
