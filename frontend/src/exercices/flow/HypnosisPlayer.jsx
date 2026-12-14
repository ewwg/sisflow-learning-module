/**
 * HypnosisPlayer.jsx — формат FLOW-J1 «Гипно-индукция» (hypnosis_player).
 * SISFLOW Learning Module V2 — Sprint 3 (P2).
 *
 * Назначение: управляемая гипно-индукция. Вращающаяся спираль (canvas) +
 * бинауральный ритм через Web Audio (левый канал — base, правый — base+beat,
 * разница = целевой мозговой ритм). Таймер по фазам: индукция → углубление →
 * стабилизация → выход. Только для взрослых и осознанно.
 *
 * ПРЕДУПРЕЖДЕНИЕ: не использовать при эпилепсии/фоточувствительности. Спираль
 * может вызвать дискомфорт. Модуль начинается с экрана согласия, без
 * согласия не запускается.
 *
 * Схема упражнения (standalone, content из registry.jsx → sample):
 * {
 *   id: 'hypnosis-player-demo',
 *   title: 'Гипно-индукция',
 *   instruction: 'Сядь удобно, надень наушники, смотри в центр спирали.',
 *   base_freq: 200,            // Hz, несущая
 *   beat_freq: 6,              // Hz, бинауральный ритм (theta для индукции)
 *   spiral_rpm: 6,             // оборотов в минуту
 *   phases: [
 *     { id: 'induction', label: 'Индукция', seconds: 60 },
 *     { id: 'deepen', label: 'Углубление', seconds: 120 },
 *     { id: 'stable', label: 'Стабилизация', seconds: 180 },
 *     { id: 'exit', label: 'Выход', seconds: 60 },
 *   ],
 * }
 *
 * Прогресс:
 *   persistKey — { sessions, total_minutes, last_at, history: [] }
 *   onComplete({ id, summary }) — после завершения всех фаз.
 *
 * Телеметрия: trackActivityEvent:
 *   hypnosis_consent_given, hypnosis_session_started,
 *   hypnosis_phase_started, hypnosis_session_completed.
 *
 * Приватность: аудио синтезируется локально, не записывается.
 */

import React, { useEffect, useMemo, useRef, useState } from "react";
import { trackActivityEvent } from "../../lib/telemetry";
import "./hypnosisPlayer.css";

const DEFAULT_PHASES = [
  { id: "induction", label: "Индукция", seconds: 60 },
  { id: "deepen", label: "Углубление", seconds: 120 },
  { id: "stable", label: "Стабилизация", seconds: 180 },
  { id: "exit", label: "Выход", seconds: 60 },
];

function safeRead(persistKey) {
  try {
    const raw = window.localStorage.getItem(persistKey);
    if (!raw) return null;
    return JSON.parse(raw);
  } catch { return null; }
}
function safeWrite(persistKey, v) {
  try { window.localStorage.setItem(persistKey, JSON.stringify(v)); } catch { /* noop */ }
}

export default function HypnosisPlayer({ exercise = {}, onComplete }) {
  const {
    id = "hypnosis-player-demo",
    title = "Гипно-индукция",
    instruction = "Сядь удобно, надень наушники, смотри в центр спирали.",
    base_freq: baseFreqCfg = 200,
    beat_freq: beatFreqCfg = 6,
    spiral_rpm: spiralRpmCfg = 6,
    phases: phasesCfg = DEFAULT_PHASES,
  } = exercise;

  const phases = useMemo(
    () => (Array.isArray(phasesCfg) && phasesCfg.length > 0 ? phasesCfg : DEFAULT_PHASES),
    [phasesCfg],
  );
  const baseFreq = Math.max(80, Math.min(600, Number(baseFreqCfg) || 200));
  const beatFreq = Math.max(0.5, Math.min(40, Number(beatFreqCfg) || 6));
  const spiralRpm = Math.max(1, Math.min(30, Number(spiralRpmCfg) || 6));

  const persistKey = exercise.persistKey || `sisflow_hypnosis_${id}`;
  const stored = useMemo(() => safeRead(persistKey) || {
    sessions: 0, total_minutes: 0, last_at: null, history: [],
  }, [persistKey]);

  const [consented, setConsented] = useState(false);
  const [phase, setPhase] = useState("consent"); // consent | ready | playing | done
  const [phaseIndex, setPhaseIndex] = useState(0);
  const [secondsLeft, setSecondsLeft] = useState(phases[0]?.seconds || 60);
  const [vol, setVol] = useState(0.5);

  const canvasRef = useRef(null);
  const audioCtxRef = useRef(null);
  const leftOscRef = useRef(null);
  const rightOscRef = useRef(null);
  const mergerRef = useRef(null);
  const gainRef = useRef(null);
  const rafRef = useRef(null);
  const timerRef = useRef(null);
  const phaseIndexRef = useRef(0);
  const startTimeRef = useRef(0);
  const sessionStartRef = useRef(0);

  const totalSeconds = phases.reduce((s, p) => s + p.seconds, 0);

  const stopAll = () => {
    if (rafRef.current) cancelAnimationFrame(rafRef.current);
    rafRef.current = null;
    if (timerRef.current) clearInterval(timerRef.current);
    timerRef.current = null;
    [leftOscRef, rightOscRef].forEach((r) => { if (r.current) { try { r.current.stop(); } catch { /* noop */ } r.current = null; } });
    if (mergerRef.current) { try { mergerRef.current.disconnect(); } catch { /* noop */ } mergerRef.current = null; }
    if (gainRef.current) { try { gainRef.current.disconnect(); } catch { /* noop */ } gainRef.current = null; }
    if (audioCtxRef.current && audioCtxRef.current.state !== "closed") {
      audioCtxRef.current.close().catch(() => {});
    }
    audioCtxRef.current = null;
  };

  useEffect(() => () => stopAll(), []);

  const drawSpiral = () => {
    const canvas = canvasRef.current;
    if (!canvas) return;
    const ctx = canvas.getContext("2d");
    const w = canvas.width;
    const h = canvas.height;
    const cx = w / 2;
    const cy = h / 2;
    const t = (performance.now() - startTimeRef.current) / 1000;
    const angle = (t * spiralRpm * 2 * Math.PI) / 60;

    // затемнение фона по фазе (плавно темнеет к углублению)
    const phaseProgress = phaseIndex / Math.max(1, phases.length - 1);
    const bgLuma = Math.round(20 - phaseProgress * 12);
    ctx.fillStyle = `rgb(${bgLuma},${bgLuma},${bgLuma + 6})`;
    ctx.fillRect(0, 0, w, h);

    // спираль Архимеда
    ctx.save();
    ctx.translate(cx, cy);
    ctx.rotate(angle);
    ctx.strokeStyle = "rgba(220, 200, 220, 0.85)";
    ctx.lineWidth = 2;
    ctx.beginPath();
    const maxR = Math.min(w, h) * 0.42;
    const turns = 6;
    const step = maxR / (turns * 2 * Math.PI);
    let first = true;
    for (let a = 0; a < turns * 2 * Math.PI; a += 0.1) {
      const r = a * step;
      const x = r * Math.cos(a);
      const y = r * Math.sin(a);
      if (first) { ctx.moveTo(x, y); first = false; } else ctx.lineTo(x, y);
    }
    ctx.stroke();

    // центр-точка фиксации
    ctx.fillStyle = "rgba(255, 240, 250, 0.9)";
    ctx.beginPath();
    ctx.arc(0, 0, 4, 0, 2 * Math.PI);
    ctx.fill();
    ctx.restore();

    rafRef.current = requestAnimationFrame(drawSpiral);
  };

  const startAudio = () => {
    const AudioCtx = window.AudioContext || window.webkitAudioContext;
    const ctx = new AudioCtx();
    audioCtxRef.current = ctx;

    const left = ctx.createOscillator();
    left.frequency.value = baseFreq;
    left.type = "sine";
    const right = ctx.createOscillator();
    right.frequency.value = baseFreq + beatFreq;
    right.type = "sine";

    const merger = ctx.createChannelMerger(2);
    const gain = ctx.createGain();
    gain.gain.value = vol;

    left.connect(gain, 0, 0);
    right.connect(gain, 0, 0);
    gain.connect(merger, 0, 0);
    left.connect(merger, 0, 1);
    right.connect(merger, 0, 1);
    merger.connect(ctx.destination);

    left.start();
    right.start();
    leftOscRef.current = left;
    rightOscRef.current = right;
    mergerRef.current = merger;
    gainRef.current = gain;

    // AudioContext стартует в suspended после getUserMedia/новой вкладке —
    // без resume() звука не будет, хотя ноты идут.
    if (ctx.state === "suspended") {
      ctx.resume().catch(() => {});
    }
  };

  const startSession = () => {
    if (!consented) return;
    phaseIndexRef.current = 0;
    setPhaseIndex(0);
    setSecondsLeft(phases[0].seconds);
    sessionStartRef.current = performance.now();
    startTimeRef.current = performance.now();
    setPhase("playing");   // canvas рендерится только в этой фазе → запуск в useEffect
  };

  // Запуск audio+canvas+rAF происходит ПОСЛЕ того, как React смонтировал <canvas>.
  useEffect(() => {
    if (phase !== "playing") return;
    if (!canvasRef.current) return;

    startAudio();
    trackActivityEvent("hypnosis_session_started", {
      exercise_id: id, base_freq: baseFreq, beat_freq: beatFreq, total_seconds: totalSeconds,
    });
    trackActivityEvent("hypnosis_phase_started", {
      exercise_id: id, phase: phases[0].id, seconds: phases[0].seconds,
    });
    rafRef.current = requestAnimationFrame(drawSpiral);
    timerRef.current = setInterval(() => {
      setSecondsLeft((s) => {
        if (s <= 1) { advancePhase(); return 0; }
        return s - 1;
      });
    }, 1000);

    return () => {
      // cleanup при размонтировании canvas-фазы (например, при stopEarly)
      if (rafRef.current) cancelAnimationFrame(rafRef.current);
      rafRef.current = null;
      if (timerRef.current) clearInterval(timerRef.current);
      timerRef.current = null;
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [phase]);

  const advancePhase = () => {
    const nextIdx = phaseIndexRef.current + 1;
    if (nextIdx < phases.length) {
      phaseIndexRef.current = nextIdx;
      setPhaseIndex(nextIdx);
      setSecondsLeft(phases[nextIdx].seconds);
      trackActivityEvent("hypnosis_phase_started", {
        exercise_id: id, phase: phases[nextIdx].id, seconds: phases[nextIdx].seconds,
      });
    } else {
      finishSession();
    }
  };

  const finishSession = () => {
    const elapsedMin = Math.round((performance.now() - sessionStartRef.current) / 60000);
    stopAll();
    setPhase("done");
    const next = {
      sessions: (stored.sessions || 0) + 1,
      total_minutes: (stored.total_minutes || 0) + elapsedMin,
      last_at: new Date().toISOString(),
      history: [...(stored.history || []), {
        at: new Date().toISOString(),
        minutes: elapsedMin, beat_freq: beatFreq,
      }].slice(-30),
    };
    safeWrite(persistKey, next);
    trackActivityEvent("hypnosis_session_completed", {
      exercise_id: id, minutes: elapsedMin, total_sessions: next.sessions,
    });
    if (typeof onComplete === "function") {
      onComplete({ id, summary: { minutes: elapsedMin, total_sessions: next.sessions } });
    }
  };

  const stopEarly = () => {
    finishSession();
  };

  const currentPhase = phases[phaseIndex];
  const elapsedTotal = phases.slice(0, phaseIndex).reduce((s, p) => s + p.seconds, 0) +
    (currentPhase ? currentPhase.seconds - secondsLeft : 0);
  const totalProgress = (elapsedTotal / totalSeconds) * 100;

  return (
    <section className="hypnosis-player" data-exercise-id={id}>
      <header className="hypnosis-player__header">
        <div>
          <span className="hypnosis-player__eyebrow">SISFLOW · HYPNOSIS</span>
          <h2>{title}</h2>
          <p>{instruction}</p>
        </div>
        <div className="hypnosis-player__stats">
          <span>Сессий</span>
          <strong>{stored.sessions || 0}</strong>
        </div>
      </header>

      {phase === "consent" ? (
        <div className="hypnosis-player__panel hypnosis-player__consent">
          <h3>Перед началом — обязательно</h3>
          <ul className="hypnosis-player__warnings">
            <li>Не использовать при эпилепсии или фоточувствительности.</li>
            <li>Спираль может вызвать головокружение. Если станет плохо — закрой глаза и останови.</li>
            <li>Только в безопасной обстановке, не за рулём, не при работе.</li>
            <li>Бинауральный ритм работает только в наушниках (разные частоты в левом/правом канале).</li>
            <li>Это саморегуляция, не медицинская гипнотерапия.</li>
          </ul>
          <label className="hypnosis-player__consent-check">
            <input
              type="checkbox"
              checked={consented}
              onChange={(e) => setConsented(e.target.checked)}
            />
            <span>Я прочитала предупреждения и согласна продолжать</span>
          </label>
          <button
            type="button"
            className="hypnosis-player__button"
            disabled={!consented}
            onClick={() => setPhase("ready")}
          >
            Продолжить
          </button>
        </div>
      ) : null}

      {phase === "ready" ? (
        <div className="hypnosis-player__panel">
          <h3>Параметры сессии</h3>
          <div className="hypnosis-player__params">
            <div>
              <span>Несущая</span>
              <strong>{baseFreq} Hz</strong>
            </div>
            <div>
              <span>Бинауральный ритм</span>
              <strong>{beatFreq} Hz</strong>
              <em>{beatFreq < 4 ? "delta (сон)" : beatFreq < 8 ? "theta (индукция)" : beatFreq < 13 ? "alpha (расслабление)" : "beta (активность)"}</em>
            </div>
            <div>
              <span>Спираль</span>
              <strong>{spiralRpm} об/мин</strong>
            </div>
            <div>
              <span>Длительность</span>
              <strong>{Math.round(totalSeconds / 60)} мин</strong>
            </div>
          </div>
          <label className="hypnosis-player__vol">
            <span>Громкость</span>
            <input
              type="range"
              min={0}
              max={1}
              step={0.05}
              value={vol}
              onChange={(e) => {
                const v = Number(e.target.value);
                setVol(v);
                if (gainRef.current && audioCtxRef.current) {
                  gainRef.current.gain.setValueAtTime(v, audioCtxRef.current.currentTime);
                }
              }}
            />
          </label>
          <p className="hypnosis-player__hint">
            Фазы: {phases.map((p) => p.label).join(" → ")}. Надень наушники,
            устройся удобно, смотри в центр спирали. По окончании — мягкий выход.
          </p>
          <button type="button" className="hypnosis-player__button" onClick={startSession}>
            Начать сессию ({Math.round(totalSeconds / 60)} мин)
          </button>
        </div>
      ) : null}

      {phase === "playing" ? (
        <div className="hypnosis-player__stage">
          <canvas ref={canvasRef} width={600} height={600} className="hypnosis-player__canvas" />
          <div className="hypnosis-player__phase-bar">
            <div className="hypnosis-player__phase-label">
              <strong>{currentPhase ? currentPhase.label : ""}</strong>
              <span>{secondsLeft} c осталось</span>
            </div>
            <div className="hypnosis-player__phase-progress">
              <div className="hypnosis-player__phase-fill" style={{ width: `${totalProgress}%` }} />
            </div>
            <button type="button" className="hypnosis-player__button hypnosis-player__button--stop" onClick={stopEarly}>
              Остановить
            </button>
          </div>
        </div>
      ) : null}

      {phase === "done" ? (
        <div className="hypnosis-player__panel">
          <p className="hypnosis-player__kicker">Сессия завершена</p>
          <h3>Спасибо, что была здесь</h3>
          <p className="hypnosis-player__hint">
            Выходи мягко: потянись, посмотри в окно, не хватайся сразу за
            телефон. Эффект индукции может держаться 10-15 минут — это
            нормально. RegressionDetector позже увидит, если сессии станут
            прерываться чаще обычного.
          </p>
          <button type="button" className="hypnosis-player__button" onClick={() => setPhase("ready")}>
            Новая сессия
          </button>
        </div>
      ) : null}
    </section>
  );
}
