/**
 * ReflectionDiary.jsx — формат FLOW-B3 «Дневник рефлексии» (reflection_diary).
 * SISFLOW Learning Module V2 — новый сисси-специфичный модуль.
 * Референс платформы: exercices/photo/FlashcardsQuiz.jsx (persistKey localStorage)
 * и exercices/photo/VisualFlashTrainer.jsx (standalone-тренажёр).
 *
 * Назначение: ежедневный самоотчёт по заданным промптам. Помогает субъекту
 * замечать реакции, нормализовать стыд, отслеживать изменения самоконцепции.
 * Это инструмент самонаблюдения, не оценочный. (Группа B3.)
 *
 * Схема упражнения (standalone, content из registry.jsx → sample):
 * {
 *   id: 'reflection-diary-demo',
 *   title: 'Дневник рефлексии',
 *   instruction: 'Ответь на вопросы сегодняшнего дня. Ответы сохраняются только у тебя.',
 *   min_words: 20,                 // мягкий минимум слов в ответе
 *   prompts: [{
 *     id: 'r01',
 *     text: 'Что сегодня было сложнее всего?',
 *     placeholder: 'Опиши момент и свои чувства...',
 *     mood_options: ['спокойствие', 'тревога', 'стыд', 'радость', 'усталость'],
 *   }, ...],
 *   persistKey: 'sisflow_reflection_<id>',  // если не задано — генерится автоматически
 * }
 *
 * Прогресс:
 *   persistKey — ключ localStorage. Хранятся последние ответы и дата последней сессии;
 *   onComplete({ id, answered, total, mood_totals, word_count_total }) — по завершении;
 *   onProgress({ prompt_id, words }) — после каждого изменения ответа (опционально).
 *
 * Телеметрия: trackActivityEvent:
 *   reflection_session_started  — старт;
 *   reflection_prompt_answered  — заполнен промпт (с количеством слов и настроением);
 *   reflection_session_completed — финал, со сводкой без текста ответов.
 *
 * Важно: сами тексты ответов НЕ уходят в телеметрию — только мета (слов, настроение).
 */

import React, { useEffect, useMemo, useRef, useState } from "react";
import { trackActivityEvent } from "../../lib/telemetry";
import "./reflectionDiary.css";

const DEFAULT_PROMPTS = [
  {
    id: "r01",
    text: "Что сегодня было сложнее всего?",
    placeholder: "Опиши момент и свои чувства...",
    mood_options: ["спокойствие", "тревога", "стыд", "радость", "усталость"],
  },
  {
    id: "r02",
    text: "Когда сегодня ты чувствовала себя наиболее естественно?",
    placeholder: "Опиши момент — что была за обстановка, что ты делала...",
    mood_options: ["спокойствие", "тревога", "стыд", "радость", "усталость"],
  },
  {
    id: "r03",
    text: "Что вызвало стыд и почему?",
    placeholder: "Не оценивай себя — просто опиши...",
    mood_options: ["спокойствие", "тревога", "стыд", "радость", "усталость"],
  },
];

function countWords(text) {
  const trimmed = (text || "").trim();
  if (!trimmed) return 0;
  return trimmed.split(/\s+/).filter(Boolean).length;
}

function todayKey() {
  const d = new Date();
  return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, "0")}-${String(d.getDate()).padStart(2, "0")}`;
}

export default function ReflectionDiary({ exercise = {}, onComplete, onProgress }) {
  const {
    id = "reflection-diary-demo",
    title = "Дневник рефлексии",
    instruction = "Ответь на вопросы сегодняшнего дня. Ответы сохраняются только у тебя.",
    min_words: minWordsCfg = 20,
    prompts: promptsCfg = DEFAULT_PROMPTS,
  } = exercise;

  const prompts = useMemo(
    () => (Array.isArray(promptsCfg) && promptsCfg.length > 0 ? promptsCfg : DEFAULT_PROMPTS),
    [promptsCfg],
  );
  const minWords = Math.max(0, Number(minWordsCfg) || 0);

  const persistKey = exercise.persistKey || `sisflow_reflection_${id}`;
  const [answers, setAnswers] = useState(() => ({}));    // { prompt_id: { text, mood } }
  const [moodTotals, setMoodTotals] = useState(() => ({}));
  const [dayKey, setDayKey] = useState(() => todayKey());
  const [lastSavedAt, setLastSavedAt] = useState(null);
  const [historyCount, setHistoryCount] = useState(0);
  const [phase, setPhase] = useState("intro");           // intro | writing | complete
  const autosaveTimerRef = useRef(null);

  // ── Восстановление сохранённого состояния ─────────────────────────────────
  useEffect(() => {
    if (!persistKey) return undefined;
    try {
      const raw = window.localStorage.getItem(persistKey);
      if (!raw) return undefined;
      const parsed = JSON.parse(raw);
      if (!parsed || typeof parsed !== "object") return undefined;

      // История — отдельные записи по дням
      const history = Array.isArray(parsed.history) ? parsed.history : [];
      setHistoryCount(history.length);

      // Если на сегодня уже есть сохранённая запись — восстанавливаем её как черновик
      const today = parsed.history?.find((h) => h.day === dayKey);
      if (today && today.answers) {
        const restored = {};
        today.answers.forEach((a) => { restored[a.prompt_id] = { text: a.text || "", mood: a.mood || null }; });
        setAnswers(restored);
        setMoodTotals(today.mood_totals || {});
      }
      if (parsed.last_saved_at) setLastSavedAt(parsed.last_saved_at);
    } catch (err) { /* приватный режим — тихо игнорируем */ }
    return undefined;
  }, [persistKey, dayKey]);

  const persist = (nextAnswers, nextMoodTotals) => {
    if (!persistKey) return;
    try {
      const raw = window.localStorage.getItem(persistKey);
      const parsed = raw ? JSON.parse(raw) : { history: [] };
      const history = Array.isArray(parsed.history) ? parsed.history : [];
      const withoutToday = history.filter((h) => h.day !== dayKey);
      const now = new Date().toISOString();
      const entry = {
        day: dayKey,
        saved_at: now,
        answers: Object.entries(nextAnswers).map(([pid, a]) => ({
          prompt_id: pid,
          text: a.text || "",
          mood: a.mood || null,
          words: countWords(a.text),
        })),
        mood_totals: nextMoodTotals,
      };
      withoutToday.push(entry);
      const next = {
        history: withoutToday.slice(-90),   // последние 90 дней
        last_saved_at: now,
      };
      window.localStorage.setItem(persistKey, JSON.stringify(next));
      setLastSavedAt(now);
    } catch (err) { /* ignore */ }
  };

  const scheduleAutosave = (nextAnswers, nextMoodTotals) => {
    if (autosaveTimerRef.current) window.clearTimeout(autosaveTimerRef.current);
    autosaveTimerRef.current = window.setTimeout(() => {
      persist(nextAnswers, nextMoodTotals);
    }, 800);
  };

  useEffect(() => () => {
    if (autosaveTimerRef.current) window.clearTimeout(autosaveTimerRef.current);
  }, []);

  const recomputeMoodTotals = (nextAnswers) => {
    const totals = {};
    Object.values(nextAnswers).forEach((a) => {
      if (a && a.mood) totals[a.mood] = (totals[a.mood] || 0) + 1;
    });
    return totals;
  };

  const updateAnswer = (promptId, patch) => {
    setAnswers((prev) => {
      const current = prev[promptId] || { text: "", mood: null };
      const next = { ...current, ...patch };
      const nextAnswers = { ...prev, [promptId]: next };
      const nextMood = recomputeMoodTotals(nextAnswers);
      setMoodTotals(nextMood);

      if (typeof onProgress === "function") {
        onProgress({ prompt_id: promptId, words: countWords(next.text) });
      }
      scheduleAutosave(nextAnswers, nextMood);
      return nextAnswers;
    });
  };

  const startSession = () => {
    setPhase("writing");
    trackActivityEvent("reflection_session_started", {
      exercise_id: id,
      prompts_count: prompts.length,
      min_words: minWords,
      day: dayKey,
      history_entries: historyCount,
    });
  };

  const markPromptAnswered = (promptId) => {
    const a = answers[promptId];
    if (!a || countWords(a.text) < Math.max(1, minWords)) return;
    trackActivityEvent("reflection_prompt_answered", {
      exercise_id: id,
      prompt_id: promptId,
      words: countWords(a.text),
      mood: a.mood || null,
      day: dayKey,
    });
  };

  const answeredCount = prompts.filter((p) => {
    const a = answers[p.id];
    return a && countWords(a.text) >= Math.max(1, minWords);
  }).length;

  const allAnswered = answeredCount === prompts.length;
  const wordCountTotal = Object.values(answers).reduce((s, a) => s + countWords(a?.text), 0);

  const finishSession = () => {
    // финальный персист (синхронно, без задержки autosave)
    if (autosaveTimerRef.current) window.clearTimeout(autosaveTimerRef.current);
    persist(answers, moodTotals);

    const summary = {
      id,
      answered: answeredCount,
      total: prompts.length,
      mood_totals: moodTotals,
      word_count_total: wordCountTotal,
      day: dayKey,
    };
    trackActivityEvent("reflection_session_completed", {
      exercise_id: id,
      answered: answeredCount,
      total: prompts.length,
      mood_totals: moodTotals,
      word_count_total: wordCountTotal,
      day: dayKey,
    });
    setPhase("complete");
    if (typeof onComplete === "function") onComplete(summary);
  };

  const startNewDay = () => {
    setAnswers({});
    setMoodTotals({});
    setDayKey(todayKey());
    setPhase("intro");
  };

  const sessionProgress = prompts.length > 0
    ? Math.round((answeredCount / prompts.length) * 100)
    : 0;

  return (
    <section className="reflection-diary" aria-label="Дневник рефлексии" data-exercise-id={id}>
      <header className="reflection-diary__header">
        <div>
          <span className="reflection-diary__eyebrow">SISFLOW · REFLECTION DIARY</span>
          <h2>{title}</h2>
          <p>{instruction}</p>
        </div>
        <div className="reflection-diary__stats">
          <span>Записей в архиве</span>
          <strong>{historyCount}</strong>
        </div>
      </header>

      {phase === "intro" && (
        <div className="reflection-diary__panel">
          <p className="reflection-diary__kicker">Подготовка</p>
          <div className="reflection-diary__breath">
            <span className="reflection-diary__breath-label">Сегодня</span>
            <strong className="reflection-diary__task">
              {prompts.length} вопросов · минимум {minWords} слов в каждом
            </strong>
            {lastSavedAt ? (
              <span className="reflection-diary__saved">Последняя запись: {new Date(lastSavedAt).toLocaleString("ru-RU")}</span>
            ) : null}
          </div>
          <p className="reflection-diary__hint">
            Это инструмент самонаблюдения, не оценочный тест. Отвечай честно — тексты хранятся только
            в этом браузере и не уходят на сервер. Настроение помогает видеть паттерн: что усиливает
            тревогу, что — спокойствие. Если уже отвечала сегодня — ответы подгрузятся как черновик.
          </p>
          <button className="reflection-diary__button" onClick={startSession}>Открыть дневник</button>
        </div>
      )}

      {phase === "writing" && (
        <div className="reflection-diary__writing">
          <div className="reflection-diary__progress" role="progressbar" aria-valuemin={0} aria-valuemax={prompts.length} aria-valuenow={answeredCount}>
            <div className="reflection-diary__progress-bar" style={{ width: `${sessionProgress}%` }} />
          </div>
          <span className="reflection-diary__progress-label">
            Отвечено {answeredCount} из {prompts.length}
          </span>

          {prompts.map((p, idx) => {
            const a = answers[p.id] || { text: "", mood: null };
            const words = countWords(a.text);
            const isAnswered = words >= Math.max(1, minWords);
            const moodOptions = Array.isArray(p.mood_options) ? p.mood_options : [];

            return (
              <div key={p.id} className={`reflection-diary__entry ${isAnswered ? "is-answered" : ""}`}>
                <div className="reflection-diary__entry-head">
                  <span className="reflection-diary__entry-num">{idx + 1}</span>
                  <h3>{p.text}</h3>
                </div>
                <textarea
                  className="reflection-diary__textarea"
                  placeholder={p.placeholder || "Напиши свой ответ..."}
                  value={a.text}
                  onChange={(e) => updateAnswer(p.id, { text: e.target.value })}
                  onBlur={() => markPromptAnswered(p.id)}
                  rows={4}
                />
                <div className="reflection-diary__entry-foot">
                  <span className={`reflection-diary__wordcount ${words >= Math.max(1, minWords) ? "is-ok" : ""}`}>
                    {words} / {minWords} слов
                  </span>
                  {moodOptions.length > 0 && (
                    <div className="reflection-diary__mood" role="radiogroup" aria-label="Настроение">
                      {moodOptions.map((m) => (
                        <button
                          key={m}
                          type="button"
                          role="radio"
                          aria-checked={a.mood === m}
                          className={`reflection-diary__mood-chip ${a.mood === m ? "is-active" : ""}`}
                          onClick={() => updateAnswer(p.id, { mood: a.mood === m ? null : m })}
                        >
                          {m}
                        </button>
                      ))}
                    </div>
                  )}
                </div>
              </div>
            );
          })}

          <button
            className="reflection-diary__button"
            onClick={finishSession}
            disabled={!allAnswered}
          >
            {allAnswered ? "Завершить и сохранить запись" : `Осталось: ${prompts.length - answeredCount}`}
          </button>
          {lastSavedAt ? (
            <span className="reflection-diary__autosave">Черновик сохраняется автоматически</span>
          ) : null}
        </div>
      )}

      {phase === "complete" && (
        <div className="reflection-diary__panel">
          <p className="reflection-diary__kicker">Запись сохранена</p>
          <h3>Запись за {dayKey}</h3>
          <p>Ответов: {answeredCount} из {prompts.length}. Всего слов: {wordCountTotal}.</p>
          {Object.keys(moodTotals).length > 0 && (
            <div className="reflection-diary__mood-summary">
              {Object.entries(moodTotals).map(([m, c]) => (
                <span key={m} className="reflection-diary__mood-chip is-active">{m} × {c}</span>
              ))}
            </div>
          )}
          <p className="reflection-diary__hint">
            Архив за последние 90 дней лежит в этом браузере. Регулярная рефлексия помогает видеть,
            как меняется твоя реакция на одни и те же ситуации.
          </p>
          <button className="reflection-diary__button" onClick={startNewDay}>Закрыть</button>
        </div>
      )}
    </section>
  );
}
