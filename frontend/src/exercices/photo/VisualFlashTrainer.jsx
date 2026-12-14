import React, { useEffect, useMemo, useRef, useState } from "react";
import { trackActivityEvent } from "../../lib/telemetry";
import "./visualFlashTrainer.css";

const DEFAULT_STIMULI = [
  { id: "circle", label: "Круг", glyph: "●", color: "#e8a0a0" },
  { id: "triangle", label: "Треугольник", glyph: "▲", color: "#9db9e8" },
  { id: "square", label: "Квадрат", glyph: "■", color: "#a5c9a5" },
  { id: "diamond", label: "Ромб", glyph: "◆", color: "#d2b0e8" },
];

function shuffle(items) {
  const copy = [...items];
  for (let i = copy.length - 1; i > 0; i -= 1) {
    const j = Math.floor(Math.random() * (i + 1));
    [copy[i], copy[j]] = [copy[j], copy[i]];
  }
  return copy;
}

function makeTrial(stimuli, target, count = 8) {
  const distractors = stimuli.filter((item) => item.id !== target.id);
  const sequence = [
    ...Array.from({ length: Math.ceil(count / 2) }, () => target),
    ...Array.from({ length: Math.floor(count / 2) }, () => distractors[Math.floor(Math.random() * distractors.length)]),
  ];
  return shuffle(sequence);
}

export default function VisualFlashTrainer({ exercise = {}, onComplete }) {
  const stimuli = Array.isArray(exercise.stimuli) && exercise.stimuli.length >= 3
    ? exercise.stimuli
    : DEFAULT_STIMULI;
  const rounds = Math.max(3, Math.min(20, Number(exercise.rounds) || 8));
  const initialDuration = Math.max(50, Math.min(200, Number(exercise.flash_ms) || 150));
  const [duration, setDuration] = useState(initialDuration);
  const [roundIndex, setRoundIndex] = useState(0);
  const [phase, setPhase] = useState("intro");
  const [visibleStimulus, setVisibleStimulus] = useState(null);
  const [options, setOptions] = useState([]);
  const [result, setResult] = useState(null);
  const [scores, setScores] = useState([]);
  const [startedAt, setStartedAt] = useState(null);
  const timerRef = useRef([]);
  const targetRef = useRef(null);

  const currentTarget = useMemo(() => {
    const index = roundIndex % stimuli.length;
    return stimuli[index];
  }, [roundIndex, stimuli]);

  useEffect(() => () => {
    timerRef.current.forEach((timer) => window.clearTimeout(timer));
  }, []);

  const stopTimers = () => {
    timerRef.current.forEach((timer) => window.clearTimeout(timer));
    timerRef.current = [];
  };

  const startRound = () => {
    stopTimers();
    const target = currentTarget;
    const items = makeTrial(stimuli, target, 8);
    targetRef.current = target;
    setOptions(shuffle(stimuli));
    setResult(null);
    setVisibleStimulus(null);
    setPhase("flash");
    setStartedAt(performance.now());

    const gap = Math.max(30, Math.round(duration * 0.35));
    items.forEach((item, index) => {
      const showAt = index * (duration + gap);
      timerRef.current.push(window.setTimeout(() => setVisibleStimulus(item), showAt));
      timerRef.current.push(window.setTimeout(() => setVisibleStimulus(null), showAt + duration));
    });
    const endAt = items.length * (duration + gap);
    timerRef.current.push(window.setTimeout(() => {
      setVisibleStimulus(null);
      setPhase("answer");
    }, endAt));
    trackActivityEvent("visual_flash_round_started", {
      exercise_id: exercise.id || "visual-flash",
      round: roundIndex + 1,
      flash_ms: duration,
      sequence_length: items.length,
    });
  };

  const submitAnswer = (selected) => {
    if (phase !== "answer" || !targetRef.current) return;
    const correct = selected === targetRef.current.id;
    const elapsed = startedAt ? Math.round(performance.now() - startedAt) : null;
    const nextScores = [...scores, correct];
    setScores(nextScores);
    setResult({ correct, elapsed });
    setPhase("result");
    trackActivityEvent("visual_flash_answered", {
      exercise_id: exercise.id || "visual-flash",
      round: roundIndex + 1,
      selected_stimulus: selected,
      expected_stimulus: targetRef.current.id,
      correct,
      elapsed_ms: elapsed,
      flash_ms: duration,
    });
    if (correct && nextScores.slice(-3).every(Boolean)) {
      setDuration((value) => Math.max(50, value - 10));
    } else if (!correct) {
      setDuration((value) => Math.min(200, value + 20));
    }
  };

  const nextRound = () => {
    if (roundIndex + 1 >= rounds) {
      const correctCount = scores.filter(Boolean).length;
      const summary = {
        correct: correctCount,
        total: rounds,
        accuracy: Math.round((correctCount / rounds) * 100),
        final_flash_ms: duration,
      };
      trackActivityEvent("visual_flash_session_completed", {
        exercise_id: exercise.id || "visual-flash",
        ...summary,
      });
      setPhase("complete");
      onComplete?.(summary);
      return;
    }
    setRoundIndex((value) => value + 1);
    setPhase("intro-round");
  };

  const restart = () => {
    stopTimers();
    setRoundIndex(0);
    setScores([]);
    setDuration(initialDuration);
    setPhase("intro");
  };

  const accuracy = scores.length
    ? Math.round((scores.filter(Boolean).length / scores.length) * 100)
    : 0;

  return (
    <section className="visual-flash" aria-label="Тренажёр визуального внимания">
      <header className="visual-flash__header">
        <div>
          <span className="visual-flash__eyebrow">SISFLOW · VISUAL FLASH</span>
          <h2>{exercise.title || "Тренажёр визуального внимания"}</h2>
          <p>{exercise.instruction || "Запомни целевой символ. Во время серии символы появляются очень коротко; затем выбери тот, который был задан."}</p>
        </div>
        <div className="visual-flash__stats">
          <span>Раунд {Math.min(roundIndex + 1, rounds)} / {rounds}</span>
          <strong>{duration} мс</strong>
        </div>
      </header>

      {(phase === "intro" || phase === "intro-round") && (
        <div className="visual-flash__panel">
          <p className="visual-flash__kicker">{phase === "intro" ? "Правило задания" : "Следующий раунд"}</p>
          <div className="visual-flash__target">
            <span className="visual-flash__target-label">Задача раунда</span>
            <strong className="visual-flash__task">Найди символ, который появится чаще остальных</strong>
          </div>
          <p className="visual-flash__hint">Восемь коротких предъявлений с паузами. После серии выбери символ, который встречался чаще других. Состав задания открыт: это проверка зрительного внимания и кратковременного распознавания, а не скрытое воздействие.</p>
          <button className="visual-flash__button" onClick={startRound}>Начать показ</button>
        </div>
      )}

      {phase === "flash" && (
        <div className="visual-flash__stage" aria-live="off">
          <span className="visual-flash__round">Раунд {roundIndex + 1}</span>
          {visibleStimulus ? (
            <span className="visual-flash__flash-glyph" style={{ color: visibleStimulus.color }}>{visibleStimulus.glyph}</span>
          ) : <span className="visual-flash__mask">＋</span>}
          <span className="visual-flash__stage-caption">Смотри на центр экрана</span>
        </div>
      )}

      {phase === "answer" && (
        <div className="visual-flash__panel">
          <p className="visual-flash__kicker">Выбор</p>
          <h3>Какой символ появлялся чаще остальных?</h3>
          <div className="visual-flash__choices">
            {options.map((item) => (
              <button key={item.id} className="visual-flash__choice" onClick={() => submitAnswer(item.id)}>
                <span style={{ color: item.color }}>{item.glyph}</span>
                {item.label}
              </button>
            ))}
          </div>
        </div>
      )}

      {phase === "result" && result && (
        <div className="visual-flash__panel">
          <p className="visual-flash__kicker">{result.correct ? "Верно" : "Не совпало"}</p>
          <h3>{result.correct ? "Частота распознана" : `Чаще остальных появлялся символ «${targetRef.current.label}»`}</h3>
          <p>Время серии: {result.elapsed ? `${(result.elapsed / 1000).toFixed(1)} с` : "—"} · Точность: {Math.round((scores.filter(Boolean).length / scores.length) * 100)}%</p>
          <button className="visual-flash__button" onClick={nextRound}>
            {roundIndex + 1 >= rounds ? "Завершить" : "Следующий раунд"}
          </button>
        </div>
      )}

      {phase === "complete" && (
        <div className="visual-flash__panel">
          <p className="visual-flash__kicker">Сессия завершена</p>
          <h3>Результат: {scores.filter(Boolean).length} из {rounds}</h3>
          <div className="visual-flash__progress"><span style={{ width: `${accuracy}%` }} /></div>
          <p>Точность ответов — {accuracy}%. Сложность менялась по результатам: после серии верных ответов показ ускорялся, после ошибки замедлялся.</p>
          <button className="visual-flash__button" onClick={restart}>Повторить тренировку</button>
        </div>
      )}
    </section>
  );
}
