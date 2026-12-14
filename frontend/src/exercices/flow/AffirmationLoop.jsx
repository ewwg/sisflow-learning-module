/**
 * AffirmationLoop.jsx — формат FLOW-A1 «Аффирмационный цикл» (affirmation_loop).
 * SISFLOW Learning Module V2 — новый сисси-специфичный модуль.
 * Референс платформы: exercices/photo/VisualFlashTrainer.jsx (standalone-тренажёр)
 * и exercices/photo/FlashcardsQuiz.jsx (localStorage/persistKey).
 *
 * Назначение: повторение аффирмаций с таймером и подсчётом циклов.
 * Формирует связь «фраза → состояние» через ритмичное произнесение вслух
 * или про себя. Это базовый conditioning-слой сисси-тренинга (группа B1).
 *
 * Схема упражнения (standalone, content из registry.jsx → sample):
 * {
 *   id: 'affirmation-loop-demo',
 *   title: 'Аффирмационный цикл',
 *   instruction: 'Повторяй фразу вслух или про себя в заданном ритме.',
 *   repeats: 7,                 // сколько повторов в одной фразе (по умолчанию 7)
 *   interval_ms: 4000,         // пауза между появлением фразы (по умолчанию 4 c)
 *   phrases: [{
 *     id: 'a01',
 *     text: 'Я разрешаю себе быть мягкой.',
 *     hint: 'Глубокий вдох на каждый повтор.',
 *     praise: 'Хорошая девочка',
 *   }, ...],
 * }
 *
 * Прогресс:
 *   persistKey — ключ localStorage для счётчика завершённых циклов;
 *   onComplete({ id, completed_phrases, total, session_repeats }) — по окончании сессии;
 *   onProgress({ phrase_id, repeats }) — после каждого повтора (опционально).
 *
 * Телеметрия: trackActivityEvent:
 *   affirmation_session_started  — старт сессии;
 *   affirmation_phrase_started   — начало новой фразы;
 *   affirmation_repeat           — каждый повтор (с порядковым номером);
 *   affirmation_session_completed — финал, со сводкой.
 */

import React, { useEffect, useMemo, useRef, useState } from "react";
import { trackActivityEvent } from "../../lib/telemetry";
import "./affirmationLoop.css";

const DEFAULT_PHRASES = [
  {
    id: "a01",
    text: "Я разрешаю себе быть мягкой.",
    hint: "Глубокий вдох на каждый повтор.",
    praise: "Хорошая девочка",
  },
  {
    id: "a02",
    text: "Моя кожа помнит прикосновение шёлка.",
    hint: "Медленный выдох.",
    praise: "Умница",
  },
  {
    id: "a03",
    text: "Розовый — это цвет моего спокойствия.",
    hint: "Замедли плечи.",
    praise: "Хорошая девочка",
  },
];

function clamp(value, min, max) {
  return Math.max(min, Math.min(max, value));
}

export default function AffirmationLoop({ exercise = {}, onComplete, onProgress }) {
  const {
    id = "affirmation-loop-demo",
    title = "Аффирмационный цикл",
    instruction = "Повторяй фразу вслух или про себя в заданном ритме.",
    repeats: repeatsCfg = 7,
    interval_ms: intervalCfg = 4000,
    phrases: phrasesCfg = DEFAULT_PHRASES,
  } = exercise;

  const phrases = useMemo(
    () => (Array.isArray(phrasesCfg) && phrasesCfg.length > 0 ? phrasesCfg : DEFAULT_PHRASES),
    [phrasesCfg],
  );

  const totalRepeats = clamp(Number(repeatsCfg) || 7, 1, 21);
  const intervalMs = clamp(Number(intervalCfg) || 4000, 1500, 12000);

  const persistKey = exercise.persistKey || `sisflow_affirmation_${id}`;
  const persistedSessionsRef = useRef(0);

  const [phase, setPhase] = useState("intro");      // intro | running | breathing | complete
  const [phraseIndex, setPhraseIndex] = useState(0);
  const [repeatIndex, setRepeatIndex] = useState(0);
  const [sessionsDone, setSessionsDone] = useState(0);
  const [showPraise, setShowPraise] = useState(false);
  const timerRef = useRef([]);

  const currentPhrase = phrases[phraseIndex] || phrases[0];
  const sessionRepeatsTotal = phrases.length * totalRepeats;

  // ── Восстановление прогресса из localStorage ──────────────────────────────
  useEffect(() => {
    if (!persistKey) return undefined;
    try {
      const raw = window.localStorage.getItem(persistKey);
      if (raw) {
        const parsed = JSON.parse(raw);
        if (parsed && typeof parsed.sessions === "number") {
          persistedSessionsRef.current = parsed.sessions;
          setSessionsDone(parsed.sessions);
        }
      }
    } catch (err) { /* приватный режим — тихо игнорируем */ }
    return undefined;
  }, [persistKey]);

  // ── Очистка таймеров при размонтировании ─────────────────────────────────
  useEffect(() => () => {
    timerRef.current.forEach((t) => window.clearTimeout(t));
    timerRef.current = [];
  }, []);

  const stopTimers = () => {
    timerRef.current.forEach((t) => window.clearTimeout(t));
    timerRef.current = [];
  };

  // ── Запуск одной фразы: totalRepeats циклов с интервалом ─────────────────
  const runPhrase = (pIdx, basePhrase) => {
    stopTimers();
    setRepeatIndex(0);
    setShowPraise(false);

    trackActivityEvent("affirmation_phrase_started", {
      exercise_id: id,
      phrase_id: basePhrase.id,
      phrase_index: pIdx + 1,
      total_phrases: phrases.length,
      repeats_planned: totalRepeats,
      interval_ms: intervalMs,
    });

    for (let r = 0; r < totalRepeats; r += 1) {
      const showAt = r * intervalMs;
      timerRef.current.push(window.setTimeout(() => {
        setRepeatIndex(r + 1);
        setShowPraise(false);
        trackActivityEvent("affirmation_repeat", {
          exercise_id: id,
          phrase_id: basePhrase.id,
          repeat_number: r + 1,
          repeats_total: totalRepeats,
        });
        if (typeof onProgress === "function") {
          onProgress({ phrase_id: basePhrase.id, repeats: r + 1 });
        }
        // praise появляется на полпути интервала и гаснет к концу
        timerRef.current.push(window.setTimeout(() => setShowPraise(true), Math.round(intervalMs * 0.5)));
      }, showAt));
    }

    const phraseEndsAt = totalRepeats * intervalMs;
    timerRef.current.push(window.setTimeout(() => {
      // переход: либо к дыхательной паузе перед следующей фразой, либо к финалу
      if (pIdx + 1 < phrases.length) {
        setPhase("breathing");
      } else {
        finishSession();
      }
    }, phraseEndsAt));
  };

  const startSession = () => {
    stopTimers();
    setPhraseIndex(0);
    setRepeatIndex(0);
    setPhase("running");
    trackActivityEvent("affirmation_session_started", {
      exercise_id: id,
      total_phrases: phrases.length,
      repeats_per_phrase: totalRepeats,
      interval_ms: intervalMs,
      sessions_before: sessionsDone,
    });
    runPhrase(0, phrases[0]);
  };

  const proceedAfterBreathing = () => {
    const nextIdx = phraseIndex + 1;
    setPhraseIndex(nextIdx);
    setPhase("running");
    runPhrase(nextIdx, phrases[nextIdx]);
  };

  const finishSession = () => {
    stopTimers();
    const nextSessions = sessionsDone + 1;
    setSessionsDone(nextSessions);
    setPhase("complete");

    // персист прогресса
    if (persistKey) {
      try {
        window.localStorage.setItem(
          persistKey,
          JSON.stringify({ sessions: nextSessions, last_at: new Date().toISOString() }),
        );
      } catch (err) { /* ignore */ }
    }

    const summary = {
      id,
      completed_phrases: phrases.length,
      total: phrases.length,
      session_repeats: sessionRepeatsTotal,
      sessions_total: nextSessions,
    };
    trackActivityEvent("affirmation_session_completed", {
      exercise_id: id,
      ...summary,
    });
    if (typeof onComplete === "function") onComplete(summary);
  };

  const restart = () => {
    stopTimers();
    setPhraseIndex(0);
    setRepeatIndex(0);
    setShowPraise(false);
    setPhase("intro");
  };

  const sessionProgress = phrases.length > 0
    ? Math.round(((phraseIndex * totalRepeats + repeatIndex) / sessionRepeatsTotal) * 100)
    : 0;

  return (
    <section className="affirmation-loop" aria-label="Аффирмационный цикл" data-exercise-id={id}>
      <header className="affirmation-loop__header">
        <div>
          <span className="affirmation-loop__eyebrow">SISFLOW · AFFIRMATION LOOP</span>
          <h2>{title}</h2>
          <p>{instruction}</p>
        </div>
        <div className="affirmation-loop__stats">
          <span>Сессий выполнено</span>
          <strong>{sessionsDone}</strong>
        </div>
      </header>

      {phase === "intro" && (
        <div className="affirmation-loop__panel">
          <p className="affirmation-loop__kicker">Подготовка</p>
          <div className="affirmation-loop__breath">
            <span className="affirmation-loop__breath-label">Что будет</span>
            <strong className="affirmation-loop__task">
              {phrases.length} фраз · по {totalRepeats} повторов · пауза {(intervalMs / 1000).toFixed(1)} с
            </strong>
          </div>
          <p className="affirmation-loop__hint">
            Сядь ровно, опуши плечи. Каждая фраза появится на {(intervalMs / 1000).toFixed(1)} секунд.
            Повторяй её вслух или про себя в естественном темпе дыхания. Между фразами — короткая пауза,
            чтобы восстановить ритм. Состав задания открыт: это тренировка связи «фраза → состояние»,
            а не скрытое воздействие.
          </p>
          <button className="affirmation-loop__button" onClick={startSession}>
            Начать цикл
          </button>
        </div>
      )}

      {phase === "running" && currentPhrase && (
        <div className="affirmation-loop__stage" aria-live="polite">
          <span className="affirmation-loop__round">
            Фраза {phraseIndex + 1} из {phrases.length}
          </span>
          <div className="affirmation-loop__phrase">
            <p className="affirmation-loop__phrase-text">{currentPhrase.text}</p>
            {currentPhrase.hint ? (
              <p className="affirmation-loop__phrase-hint">{currentPhrase.hint}</p>
            ) : null}
          </div>
          <div className="affirmation-loop__repeats">
            {Array.from({ length: totalRepeats }).map((_, i) => (
              <span
                key={i}
                className={`affirmation-loop__dot ${i < repeatIndex ? "is-done" : ""} ${i === repeatIndex - 1 ? "is-current" : ""}`}
              />
            ))}
          </div>
          <span className="affirmation-loop__stage-caption">
            Повтор {Math.min(repeatIndex, totalRepeats)} из {totalRepeats}
          </span>
          {showPraise && currentPhrase.praise ? (
            <span className="affirmation-loop__praise">{currentPhrase.praise}</span>
          ) : null}
        </div>
      )}

      {phase === "breathing" && (
        <div className="affirmation-loop__panel">
          <p className="affirmation-loop__kicker">Пауза</p>
          <h3>Сделай три медленных вдоха</h3>
          <p className="affirmation-loop__hint">
            Плечи вниз, челюсть расслаблена. Следующая фраза появится, когда будешь готова.
          </p>
          <button className="affirmation-loop__button" onClick={proceedAfterBreathing}>
            Продолжить →
          </button>
        </div>
      )}

      {phase === "complete" && (
        <div className="affirmation-loop__panel">
          <p className="affirmation-loop__kicker">Цикл завершён</p>
          <h3>Пройдено: {phrases.length} фраз · {sessionRepeatsTotal} повторов</h3>
          <div className="affirmation-loop__progress">
            <span style={{ width: "100%" }} />
          </div>
          <p>Всего сессий выполнено: {sessionsDone}. Регулярная практика укрепляет связь фразы с состоянием.</p>
          <button className="affirmation-loop__button" onClick={restart}>
            Повторить цикл
          </button>
        </div>
      )}

      <div className="affirmation-loop__bar">
        <div className="affirmation-loop__bar-fill" style={{ width: `${sessionProgress}%` }} />
      </div>
    </section>
  );
}
