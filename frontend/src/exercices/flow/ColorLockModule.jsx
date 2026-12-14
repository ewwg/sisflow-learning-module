/**
 * ColorLockModule.jsx — пилотный модуль «Color Lock» (color_lock_module).
 * SISFLOW Learning Module V2 — группа E1 (Conditioning: цветовой импринтинг).
 *
 * Это ОБОЁРТКА над движком ColorPaletteQuiz. Управляет прогрессией по 5 уровням
 * (40 раундов), хранит прогресс в localStorage, трекает события через useStandaloneExerciseTelemetry,
 * показывает финал уровня через QuizResult.
 *
 * Контракт движка ColorPaletteQuiz:
 *   props: { exercise, onComplete }
 *   exercise: { id, prompt, photo?, options:[{hex,label}], answer:[idx,...],
 *               explanation, wrong_explanation, behavior }
 *   behavior.show_labels = false (по умолчанию в этом модуле) — движок НЕ рендерит
 *   подписи цветов, чтобы не служить подсказкой. Ария-лейбл кнопки: «Цвет N».
 *   движок САМ показывает фидбек (lf-banner) и кнопку «Дальше →», по клику зовёт
 *   onComplete({ passed: isCorrect }).
 *
 * useStandaloneExerciseTelemetry(exercise) — хук из exercices/useStandaloneExerciseTelemetry.js:
 *   по exercise.id шлёт exercise_opened/rendered, возвращает
 *   { trackSubmit, trackEvaluation, trackComplete, getPayload, attempts, trackChange, trackRetry }
 *
 * QuizResult — exercices/QuizResult.jsx:
 *   props: { exerciseId, isCorrect, explanation, wrong_explanation, onRetry,
 *            onComplete, behavior, payload }
 *
 * Props самого ColorLockModule (как standalone-упражнение):
 *   { exercise = {}, onComplete }
 *   exercise.sample может переопределять контент (COLOR_LOCK_LEVELS) и прогрессию.
 *   onComplete(summary) вызывается по финалу ВСЕГО модуля.
 */

import React, { useEffect, useMemo, useRef, useState } from "react";
import ColorPaletteQuiz from "../photo/ColorPaletteQuiz";
import QuizResult from "../QuizResult";
import { useStandaloneExerciseTelemetry } from "../useStandaloneExerciseTelemetry";
import { trackActivityEvent } from "../../lib/telemetry";

import COLOR_LOCK_LEVELS, { COLOR_LOCK_TOTAL_ROUNDS } from "./colorLockContent";
import {
  COLOR_LOCK_PROGRESSION,
  getLevelStatus,
  applyLevelResult,
  loadColorLockProgress,
  saveColorLockProgress,
  computeModuleBonus,
} from "./colorLockProgression";
import "./colorLockModule.css";

const PERSIST_KEY_DEFAULT = "sisflow_color_lock_pilot";

export default function ColorLockModule({ exercise = {}, onComplete }) {
  // ── Конфиг: позволяет переопределить контент/прогрессию через sample ──────
  const levels = useMemo(
    () => (Array.isArray(exercise.sample?.levels) && exercise.sample.levels.length > 0
      ? exercise.sample.levels
      : COLOR_LOCK_LEVELS),
    [exercise.sample],
  );
  const progression = { ...COLOR_LOCK_PROGRESSION, ...(exercise.sample?.progression || {}) };
  const persistKey = exercise.persistKey || PERSIST_KEY_DEFAULT;
  const currencyName = progression.currency_name || "лепестки";

  // ── Прогресс из localStorage ───────────────────────────────────────────────
  const [progress, setProgress] = useState(() => loadColorLockProgress(persistKey));

  // ── Фаза конечного автомата ────────────────────────────────────────────────
  // intro | level-intro | round | level-result | module-complete
  const [phase, setPhase] = useState("intro");
  const [levelIndex, setLevelIndex] = useState(0);
  const [roundIndex, setRoundIndex] = useState(0);
  const [roundResults, setRoundResults] = useState([]);   // [bool] для текущего уровня
  const [lastRoundPassed, setLastRoundPassed] = useState(null);
  const [roundEpoch, setRoundEpoch] = useState(0);
  const moduleOpenedRef = useRef(false);

  const currentLevel = levels[levelIndex] || null;
  const currentRound = currentLevel?.rounds?.[roundIndex] || null;

  // Инжектим behavior.show_labels = false по умолчанию — цвета не должны
  // подписываться словами (это подсказка, убивает суть импринтинга).
  // Переопределяется через exercise.sample.behavior.show_labels (true — вернуть подписи).
  const effectiveShowLabels =
    exercise.sample?.behavior && typeof exercise.sample.behavior.show_labels === "boolean"
      ? exercise.sample.behavior.show_labels
      : false;
  const currentRoundWithBehavior = useMemo(() => {
    if (!currentRound) return null;
    return {
      ...currentRound,
      behavior: { ...(currentRound.behavior || {}), show_labels: effectiveShowLabels },
    };
  }, [currentRound, effectiveShowLabels]);

  // useStandaloneExerciseTelemetry на текущий раунд — хук вызывается безусловно, сверху
  const metricsExercise = useMemo(
    () => currentRound
      ? {
          id: currentRound.id,
          task_instance_id: `${exercise.id || "color-lock-module"}:${levelIndex}:${roundIndex}:${roundEpoch}`,
          type: "color_lock_round",
          behavior: { track_time: true, track_attempts: true },
        }
      : { id: "color-lock-module", behavior: {} },
    [currentRound, exercise.id, levelIndex, roundIndex, roundEpoch],
  );
  const metrics = useStandaloneExerciseTelemetry(metricsExercise);

  useEffect(() => {
    if (phase === "round" && currentRound) metrics.trackStart();
  }, [phase, currentRound?.id, metrics.trackStart]);

  // ── Старт сессии модуля ───────────────────────────────────────────────────
  useEffect(() => {
    if (moduleOpenedRef.current) return;
    moduleOpenedRef.current = true;
    trackActivityEvent("color_lock_module_opened", {
      exercise_id: exercise.id || "color-lock-module",
      total_levels: levels.length,
      total_rounds: COLOR_LOCK_TOTAL_ROUNDS,
      currency_total: progress.currency_total || 0,
    });
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  // ── Обработчик завершения раунда (вызывается из ColorPaletteQuiz) ──────────
  const handleRoundComplete = (payload) => {
    if (!currentRound) return;
    const passed = !!payload?.passed;
    setLastRoundPassed(passed);

    // Трекаем через useStandaloneExerciseTelemetry: submit + evaluation
    const attempt = metrics.trackSubmit({ round_id: currentRound.id, passed });
    metrics.trackEvaluation(passed, { round_id: currentRound.id, attempt });
    trackActivityEvent("color_lock_round_answered", {
      exercise_id: exercise.id || "color-lock-module",
      level_id: currentLevel.id,
      round_id: currentRound.id,
      round_index: roundIndex + 1,
      level_total: currentLevel.rounds.length,
      passed,
      attempt,
    });

    const nextResults = [...roundResults, passed];
    setRoundResults(nextResults);

    // Финал уровня или переход к следующему раунду
    if (roundIndex + 1 >= currentLevel.rounds.length) {
      // завершаем уровень — трекаем complete и переходим к финалу
      metrics.trackComplete(metrics.getPayload(passed));
      finalizeLevel(currentLevel, nextResults);
    } else {
      // ещё есть раунды — трекаем complete и идём дальше
      metrics.trackComplete(metrics.getPayload(passed));
      setRoundIndex(roundIndex + 1);
    }
  };

  // ── Применяет результат уровня к прогрессу ────────────────────────────────
  const finalizeLevel = (level, results) => {
    const { progress: nextProgress, currency_earned, perfect, newlyPerfect } =
      applyLevelResult(progress, level, results);
    setProgress(nextProgress);
    saveColorLockProgress(persistKey, nextProgress);

    trackActivityEvent("color_lock_level_completed", {
      exercise_id: exercise.id || "color-lock-module",
      level_id: level.id,
      correct: results.filter(Boolean).length,
      total: results.length,
      perfect,
      newly_perfect: newlyPerfect,
      currency_earned,
      currency_total: nextProgress.currency_total,
    });

    setPhase("level-result");
  };

  // ── Действия на финале уровня (через QuizResult) ───────────────────────────
  const levelPassed = roundResults.filter(Boolean).length >= (currentLevel?.min_correct_to_unlock_next || 6);
  const levelPerfect = roundResults.length > 0 && roundResults.every(Boolean);

  const handleLevelRetry = () => {
    // roundEpoch creates a fresh task instance; its lifecycle emits the new start.
    metrics.trackRetry({ startAttempt: false });
    setRoundEpoch((value) => value + 1);
    setRoundResults([]);
    setRoundIndex(0);
    setLastRoundPassed(null);
    setPhase("round");
    trackActivityEvent("color_lock_level_retry", {
      exercise_id: exercise.id || "color-lock-module",
      level_id: currentLevel.id,
    });
  };

  const handleLevelComplete = (payload) => {
    // Переход: либо к следующему уровню, либо к финалу модуля
    if (levelIndex + 1 < levels.length) {
      const nextIdx = levelIndex + 1;
      setLevelIndex(nextIdx);
      setRoundIndex(0);
      setRoundResults([]);
      setLastRoundPassed(null);
      trackActivityEvent("color_lock_level_proceed", {
        exercise_id: exercise.id || "color-lock-module",
        from_level: currentLevel.id,
        to_level: levels[nextIdx].id,
        passed: !!payload?.passed,
      });
      setPhase("level-intro");
    } else {
      // Финал модуля. progress уже содержит последний уровень (см. finalizeLevel),
      // поэтому считаем perfect по свежему прогрессу, а бонус плюсуем к уже
      // накопленному currency_total.
      const perfectCount = levels.filter((l) => isLevelPerfect(l)).length;
      const moduleBonus = computeModuleBonus(perfectCount, levels.length);
      const nextProgress = {
        ...progress,
        currency_total: (progress.currency_total || 0) + moduleBonus,
        last_saved_at: new Date().toISOString(),
      };
      setProgress(nextProgress);
      saveColorLockProgress(persistKey, nextProgress);

      trackActivityEvent("color_lock_module_completed", {
        exercise_id: exercise.id || "color-lock-module",
        total_levels: levels.length,
        perfect_levels: perfectCount,
        module_bonus: moduleBonus,
        currency_total: nextProgress.currency_total,
      });
      setPhase("module-complete");
    }
  };

  // хелпер: perfect ли уровень по текущему прогрессу
  const isLevelPerfect = (level) => {
    const lp = progress.levels?.[level.id];
    return !!lp?.perfect;
  };
  // обратная совместимость — если кто-то звал по старому имени
  const nextProgressPerfect = isLevelPerfect;

  // ── Старт уровня ──────────────────────────────────────────────────────────
  const startLevel = (idx) => {
    setLevelIndex(idx);
    setRoundIndex(0);
    setRoundResults([]);
    setLastRoundPassed(null);
    setPhase("level-intro");
  };

  const beginRound = () => {
    setPhase("round");
    trackActivityEvent("color_lock_level_started", {
      exercise_id: exercise.id || "color-lock-module",
      level_id: currentLevel.id,
      level_title: currentLevel.title,
      round_index: roundIndex + 1,
    });
  };

  const restartModule = () => {
    setRoundEpoch((value) => value + 1);
    setLevelIndex(0);
    setRoundIndex(0);
    setRoundResults([]);
    setLastRoundPassed(null);
    setPhase("intro");
  };

  // ── Состояние уровней для экрана выбора ───────────────────────────────────
  const levelStates = useMemo(() => {
    return levels.map((level, idx) => {
      const prevUnlocked = idx === 0 || (levelStates_prevUnlocked(idx - 1));
      const status = getLevelStatus(level, progress.levels?.[level.id], prevUnlocked);
      return { level, idx, status };
    });
    function levelStates_prevUnlocked(prevIdx) {
      const prevLevel = levels[prevIdx];
      const prevProgress = progress.levels?.[prevLevel.id];
      if (!prevProgress) return false;
      return prevProgress.best_correct >= (prevLevel.min_correct_to_unlock_next || 6);
    }
  }, [levels, progress.levels]);

  // ── Финал модуля: сводка ──────────────────────────────────────────────────
  if (phase === "module-complete") {
    const perfectCount = levels.filter((l) => progress.levels?.[l.id]?.perfect).length;
    const moduleBonus = computeModuleBonus(perfectCount, levels.length);
    const summary = {
      id: exercise.id || "color-lock-module",
      total_levels: levels.length,
      perfect_levels: perfectCount,
      currency_total: progress.currency_total,
      module_bonus,
    };
    return (
      <section className="color-lock color-lock--complete" data-exercise-id={exercise.id || "color-lock-module"}>
        <header className="color-lock__header">
          <span className="color-lock__eyebrow">SISFLOW · COLOR LOCK · MODULE COMPLETE</span>
          <h2>Модуль пройден</h2>
        </header>
        <div className="color-lock__panel">
          <div className="color-lock__summary-grid">
            <div>
              <span>Уровней пройдено</span>
              <strong>{levels.length} / {levels.length}</strong>
            </div>
            <div>
              <span>Чистых прохождений</span>
              <strong>{perfectCount} / {levels.length}</strong>
            </div>
            <div>
              <span>Бонус модуля</span>
              <strong>+{moduleBonus} {currencyName}</strong>
            </div>
            <div>
              <span>Всего {currencyName}</span>
              <strong>{progress.currency_total}</strong>
            </div>
          </div>
          <p className="color-lock__hint">
            Розовый больше не требует оправданий. Возвращайся, когда захочешь повторить —
            чистые прохождения дают бонусные {currencyName}.
          </p>
          <button className="color-lock__button" onClick={() => { restartModule(); onComplete?.(summary); }}>
            Закрыть модуль
          </button>
        </div>
      </section>
    );
  }

  // ── Экран выбора уровня ───────────────────────────────────────────────────
  if (phase === "intro") {
    return (
      <section className="color-lock" data-exercise-id={exercise.id || "color-lock-module"} aria-label="Color Lock">
        <header className="color-lock__header">
          <div>
            <span className="color-lock__eyebrow">SISFLOW · COLOR LOCK</span>
            <h2>{exercise.title || "Color Lock"}</h2>
            <p>{exercise.instruction || "Цветовой импринтинг. Узнавай розовый, собирай палитры, формировай цветовое тело."}</p>
          </div>
          <div className="color-lock__wallet">
            <span>{currencyName}</span>
            <strong>{progress.currency_total || 0}</strong>
          </div>
        </header>

        <p className="color-lock__intro-hint">
          Пять уровней, {COLOR_LOCK_TOTAL_ROUNDS} раундов. На каждом уровне нужно не меньше
          {" "}{levels[0]?.min_correct_to_unlock_next || 6} верных из {levels[0]?.rounds.length || 8}, чтобы открыть следующий.
          {" "}Все верные — бонус {progression.bonus_perfect_level} {currencyName}.
        </p>

        <ul className="color-lock__levels">
          {levelStates.map(({ level, idx, status }) => {
            const lp = progress.levels?.[level.id];
            const bestCorrect = lp?.best_correct || 0;
            const isPerfect = !!lp?.perfect;
            return (
              <li
                key={level.id}
                className={`color-lock__level color-lock__level--${status}`}
              >
                <button
                  type="button"
                  className="color-lock__level-btn"
                  disabled={status === "locked"}
                  onClick={() => startLevel(idx)}
                >
                  <div className="color-lock__level-head">
                    <span className="color-lock__level-num">L{idx + 1}</span>
                    <h3>{level.title}</h3>
                    {isPerfect && <span className="color-lock__level-badge color-lock__level-badge--perfect">✓ perfect</span>}
                    {status === "unlocked" && !isPerfect && <span className="color-lock__level-badge color-lock__level-badge--done">пройден</span>}
                    {status === "available" && <span className="color-lock__level-badge color-lock__level-badge--new">доступен</span>}
                    {status === "locked" && <span className="color-lock__level-badge color-lock__level-badge--locked">закрыт</span>}
                  </div>
                  <p className="color-lock__level-sub">{level.subtitle}</p>
                  <div className="color-lock__level-foot">
                    <span>{level.rounds.length} раундов</span>
                    {bestCorrect > 0 && <span>лучший: {bestCorrect}/{level.rounds.length}</span>}
                    <span className="color-lock__level-cta">{status === "locked" ? "🔒" : "Открыть →"}</span>
                  </div>
                </button>
              </li>
            );
          })}
        </ul>
      </section>
    );
  }

  // ── Интро уровня ─────────────────────────────────────────────────────────
  if (phase === "level-intro" && currentLevel) {
    return (
      <section className="color-lock" data-exercise-id={exercise.id || "color-lock-module"}>
        <header className="color-lock__header">
          <div>
            <span className="color-lock__eyebrow">SISFLOW · COLOR LOCK · L{levelIndex + 1}</span>
            <h2>{currentLevel.title}</h2>
            <p>{currentLevel.subtitle}</p>
          </div>
          <div className="color-lock__wallet">
            <span>{currencyName}</span>
            <strong>{progress.currency_total || 0}</strong>
          </div>
        </header>
        <div className="color-lock__panel">
          <p className="color-lock__kicker">Уровень {levelIndex + 1} из {levels.length}</p>
          <div className="color-lock__breath">
            <strong className="color-lock__task">
              {currentLevel.rounds.length} раундов · нужно {currentLevel.min_correct_to_unlock_next || 6} верных для разблокировки
            </strong>
          </div>
          <p className="color-lock__hint">
            {currentLevel.subtitle} Каждый раунд — отдельный вопрос по цвету. После ответа показывается
            короткий фидбек от движка; по кнопке «Дальше →» переход к следующему раунду.
          </p>
          <div className="color-lock__actions">
            <button className="color-lock__button color-lock__button--ghost" onClick={() => setPhase("intro")}>← К уровням</button>
            <button className="color-lock__button" onClick={beginRound}>Начать уровень →</button>
          </div>
        </div>
      </section>
    );
  }

  // ── Финал уровня — через QuizResult ───────────────────────────────────────
  if (phase === "level-result" && currentLevel) {
    const correctCount = roundResults.filter(Boolean).length;
    const total = roundResults.length;
    const explanation = levelPerfect
      ? `Чистый проход! ${correctCount} из ${total} верных. Бонус +${progression.bonus_perfect_level} ${currencyName}. Уровень разблокирован полностью.`
      : levelPassed
        ? `Уровень пройден: ${correctCount} из ${total} верных. Этого достаточно для разблокировки следующего уровня.`
        : `Не получилось: ${correctCount} из ${total} верных. Нужно минимум ${currentLevel.min_correct_to_unlock_next || 6}. Попробуй ещё раз — это тренировка, не наказание.`;
    const wrongExplanation = `Нужно минимум ${currentLevel.min_correct_to_unlock_next || 6} верных из ${total}. Сейчас — ${correctCount}.`;

    const payload = {
      ...metrics.getPayload(levelPassed),
      level_id: currentLevel.id,
      correct: correctCount,
      total,
      perfect: levelPerfect,
      currency_earned: correctCount * progression.currency_per_correct + (levelPerfect ? progression.bonus_perfect_level : 0),
    };

    return (
      <section className="color-lock" data-exercise-id={exercise.id || "color-lock-module"}>
        <header className="color-lock__header">
          <div>
            <span className="color-lock__eyebrow">SISFLOW · COLOR LOCK · L{levelIndex + 1} · ИТОГ</span>
            <h2>{currentLevel.title} — результат</h2>
          </div>
          <div className="color-lock__wallet">
            <span>{currencyName}</span>
            <strong>{progress.currency_total || 0}</strong>
          </div>
        </header>
        <div className="color-lock__panel">
          <div className="color-lock__round-dots">
            {roundResults.map((ok, i) => (
              <span key={i} className={`color-lock__round-dot ${ok ? "is-ok" : "is-bad"}`} title={`Раунд ${i + 1}: ${ok ? "верно" : "неверно"}`} />
            ))}
          </div>
          <p className="color-lock__score-line">{correctCount} из {total} верных</p>
          <QuizResult
            exerciseId={currentLevel.id}
            isCorrect={levelPassed}
            explanation={explanation}
            wrong_explanation={wrongExplanation}
            onRetry={handleLevelRetry}
            onComplete={handleLevelComplete}
            behavior={{ show_feedback: true, allow_retry: !levelPassed, allow_skip: false }}
            payload={payload}
          />
        </div>
      </section>
    );
  }

  // ── Раунд — рендерим движок ──────────────────────────────────────────────
  if (phase === "round" && currentRound) {
    const totalRoundsInLevel = currentLevel.rounds.length;
    const progressPct = Math.round(((roundIndex) / totalRoundsInLevel) * 100);
    return (
      <section className="color-lock" data-exercise-id={exercise.id || "color-lock-module"}>
        <header className="color-lock__header">
          <div>
            <span className="color-lock__eyebrow">SISFLOW · COLOR LOCK · L{levelIndex + 1} · РАУНД {roundIndex + 1}/{totalRoundsInLevel}</span>
            <h2>{currentLevel.title}</h2>
          </div>
          <div className="color-lock__wallet">
            <span>{currencyName}</span>
            <strong>{progress.currency_total || 0}</strong>
          </div>
        </header>
        <div className="color-lock__round-progress" role="progressbar" aria-valuemin={0} aria-valuemax={totalRoundsInLevel} aria-valuenow={roundIndex + 1}>
          <div className="color-lock__round-progress-bar" style={{ width: `${progressPct}%` }} />
        </div>
        <div className="color-lock__round-dots">
          {currentLevel.rounds.map((r, i) => (
            <span
              key={r.id}
              className={`color-lock__round-dot ${i < roundResults.length ? (roundResults[i] ? "is-ok" : "is-bad") : ""} ${i === roundIndex ? "is-current" : ""}`}
              title={`Раунд ${i + 1}`}
            />
          ))}
        </div>
        <div className="color-lock__round-wrap">
          <ColorPaletteQuiz
            key={currentRound.id}
            exercise={currentRoundWithBehavior}
            onSelectionChange={(selection) => metrics.trackChange(selection)}
            onComplete={handleRoundComplete}
          />
        </div>
      </section>
    );
  }

  // ── Фолбэк ─────────────────────────────────────────────────────────────────
  return (
    <section className="color-lock">
      <div className="color-lock__panel">
        <p>Что-то пошло не так. Вернитесь к выбору уровня.</p>
        <button className="color-lock__button" onClick={() => setPhase("intro")}>← К уровням</button>
      </div>
    </section>
  );
}
