/**
 * PoseAnalyzer.jsx — формат FLOW-G1 «Анализатор позы» (pose_analyzer).
 * SISFLOW Learning Module V2 — Sprint 2 (P1).
 *
 * Назначение: анализ позы тела через веб-камеру. Без ML-моделей (MediaPipe
 * требует ~10 MB WASM и онлайн-загрузки, что не всегда доступно в этом
 * окружении). Вместо этого — лёгкий компьютер-зрения на canvas:
 *
 *   1. Centroid яркости верхней трети кадра → оценка положения головы (X, Y).
 *      Лицо в типичной сцене ярче фона, поэтому его центроид сдвигается
 *      вместе с головой. Это прокси, не точная поза.
 *   2. Наклон головы: сравнение центроида левой и правой половин верхней трети.
 *      Если одна половина ярче — голова наклонена.
 *   3. Стабильность (jitter): стандартное отклонение позиции головы за окно.
 *   4. Motion-энергия: сумма модулей разницы кадров (текущий vs предыдущий),
 *      нормированная на площадь — мера движения.
 *
 * Это даёт 4 реальные метрики из реальных пикселей, без загрузки моделей.
 * Точность ниже, чем у MediaPipe, но работает офлайн и без зависимостей.
 *
 * Схема упражнения (standalone, content из registry.jsx → sample):
 *
 * Прогресс:
 *   persistKey — ключ localStorage: { sessions, best_stability, history: [] }
 *   onComplete({ id, summary }) — после остановки.
 *
 * Телеметрия: trackActivityEvent:
 *   pose_session_started, pose_session_stopped (с meta: head_x, head_y,
 *   tilt_deg, stability, motion_energy, in_frame_ratio).
 *
 * Приватность: кадры НЕ записываются, НЕ покидает браузер. Анализ на canvas
 * в реальном времени, после кадра данные отбрасываются.
 */

import React, { useEffect, useMemo, useRef, useState } from "react";
import { trackActivityEvent } from "../../lib/telemetry";
import "./poseAnalyzer.css";

const CANVAS_W = 160;  // даунсэмплинг для скорости (16×9 = ~1.4k пикселей)
const CANVAS_H = 90;
const FRAME_INTERVAL_MS = 200;   // 5 fps анализа — достаточно для позы
const WINDOW_SIZE = 10;          // окно для расчёта стабильности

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

export default function PoseAnalyzer({ exercise = {}, onComplete }) {
  const {
    id = "pose-analyzer-demo",
    title = "Анализатор позы",
    instruction = "Встань перед камерой. Анализатор оценит положение головы, наклон и стабильность.",
    session_seconds: sessionSecCfg = 30,
    tilt_warn_deg: tiltWarnDeg = 8,
  } = exercise;

  const sessionSec = Math.max(10, Math.min(180, Number(sessionSecCfg) || 30));
  const tiltWarn = Math.max(2, Number(tiltWarnDeg) || 8);

  const persistKey = exercise.persistKey || `sisflow_pose_${id}`;
  const stored = useMemo(() => safeRead(persistKey) || {
    sessions: 0, best_stability: 0, history: [],
  }, [persistKey]);

  const [phase, setPhase] = useState("intro"); // intro | running | done
  const [error, setError] = useState("");
  const [secondsLeft, setSecondsLeft] = useState(sessionSec);
  const [metrics, setMetrics] = useState({
    headX: 0.5, headY: 0.2, tiltDeg: 0, stability: 0, motion: 0, inFrameRatio: 0,
  });
  const [summary, setSummary] = useState(null);

  const videoRef = useRef(null);
  const canvasRef = useRef(null);
  const streamRef = useRef(null);
  const rafRef = useRef(null);
  const lastFrameRef = useRef(null);
  const windowRef = useRef([]); // последние позиции головы для стабильности
  const accumRef = useRef({
    frames: 0, inFrame: 0, headXs: [], headYs: [], tilts: [], motions: [],
  });
  const timerRef = useRef(null);

  const cleanup = () => {
    if (rafRef.current) cancelAnimationFrame(rafRef.current);
    rafRef.current = null;
    if (timerRef.current) clearInterval(timerRef.current);
    timerRef.current = null;
    if (streamRef.current) streamRef.current.getTracks().forEach((t) => t.stop());
    streamRef.current = null;
    if (videoRef.current) videoRef.current.srcObject = null;
  };

  useEffect(() => () => cleanup(), []);

  const analyzeFrame = () => {
    const video = videoRef.current;
    const canvas = canvasRef.current;
    if (!video || !canvas || video.videoWidth === 0) {
      rafRef.current = requestAnimationFrame(analyzeFrame);
      return;
    }
    const ctx = canvas.getContext("2d", { willReadFrequently: true });
    ctx.drawImage(video, 0, 0, CANVAS_W, CANVAS_H);
    const img = ctx.getImageData(0, 0, CANVAS_W, CANVAS_H);
    const data = img.data;

    // верхняя треть кадра → там обычно лицо
    const topThird = Math.floor(CANVAS_H / 3);
    let sumX = 0, sumY = 0, sumW = 0;
    let leftW = 0, rightW = 0;
    let frameMotion = 0;
    const prev = lastFrameRef.current;

    for (let y = 0; y < topThird; y += 1) {
      for (let x = 0; x < CANVAS_W; x += 1) {
        const i = (y * CANVAS_W + x) * 4;
        const lum = 0.299 * data[i] + 0.587 * data[i + 1] + 0.114 * data[i + 2];
        if (lum > 60) { // отсекаем тёмный фон
          sumX += x * lum;
          sumY += y * lum;
          sumW += lum;
          if (x < CANVAS_W / 2) leftW += lum; else rightW += lum;
        }
      }
    }

    // motion: по всей площади, разница с предыдущим кадром
    if (prev && prev.length === data.length) {
      let diff = 0;
      for (let i = 0; i < data.length; i += 16) { // каждый 4-й пиксель
        diff += Math.abs(data[i] - prev[i]);
      }
      frameMotion = diff / (data.length / 16) / 255;
    }
    lastFrameRef.current = new Uint8ClampedArray(data);

    if (sumW < 100) {
      // ничего яркого в верхней трети — возможно, вышел из кадра
      rafRef.current = requestAnimationFrame(analyzeFrame);
      return;
    }

    const headX = sumX / sumW / CANVAS_W;       // 0..1
    const headY = sumY / sumW / CANVAS_H;        // 0..1 (в верхней трети)
    // наклон: если одна половина ярче, голова наклонена в её сторону
    const tiltRaw = (rightW - leftW) / (rightW + leftW || 1);
    const tiltDeg = tiltRaw * 30; // эмпирический масштаб ~30° на полный контраст

    // стабильность: std девиации headX, headY за окно
    const win = windowRef.current;
    win.push({ x: headX, y: headY });
    if (win.length > WINDOW_SIZE) win.shift();
    let stability = 0;
    if (win.length >= 3) {
      const mx = win.reduce((s, p) => s + p.x, 0) / win.length;
      const my = win.reduce((s, p) => s + p.y, 0) / win.length;
      let varX = 0, varY = 0;
      for (const p of win) {
        varX += (p.x - mx) ** 2;
        varY += (p.y - my) ** 2;
      }
      const stdX = Math.sqrt(varX / win.length);
      const stdY = Math.sqrt(varY / win.length);
      stability = Math.max(0, 1 - (stdX + stdY) * 20); // 0..1
    }

    setMetrics({
      headX, headY, tiltDeg, stability,
      motion: frameMotion,
      inFrameRatio: accumRef.current.frames > 0
        ? accumRef.current.inFrame / accumRef.current.frames : 0,
    });

    const acc = accumRef.current;
    acc.frames += 1;
    acc.inFrame += 1; // раз дошли сюда — в кадре
    acc.headXs.push(headX);
    acc.headYs.push(headY);
    acc.tilts.push(tiltDeg);
    acc.motions.push(frameMotion);

    rafRef.current = requestAnimationFrame(analyzeFrame);
  };

  const startSession = () => {
    setError("");
    accumRef.current = { frames: 0, inFrame: 0, headXs: [], headYs: [], tilts: [], motions: [] };
    windowRef.current = [];
    lastFrameRef.current = null;
    setSummary(null);
    setPhase("running");   // сначала рендерим <video>, потом стартуем камеру в useEffect
    setSecondsLeft(sessionSec);
  };

  // Камера запускается только когда phase==="running" и <video> уже смонтирован.
  useEffect(() => {
    if (phase !== "running") return;
    let cancelled = false;

    (async () => {
      try {
        const stream = await navigator.mediaDevices.getUserMedia({
          video: { facingMode: "user", width: { ideal: 640 }, height: { ideal: 480 } },
          audio: false,
        });
        if (cancelled) { stream.getTracks().forEach((t) => t.stop()); return; }
        streamRef.current = stream;
        const video = videoRef.current;
        if (!video) { stream.getTracks().forEach((t) => t.stop()); return; }
        video.srcObject = stream;
        // ждём metadata (videoWidth станет > 0) — иначе analyzeFrame сразу выходит
        await new Promise((resolve) => {
          if (video.readyState >= 2) { resolve(); return; }
          video.addEventListener("loadeddata", resolve, { once: true });
          setTimeout(resolve, 1500); // фолбэк, чтобы не зависать
        });
        await video.play().catch(() => {});
        trackActivityEvent("pose_session_started", { exercise_id: id, duration: sessionSec });
        lastFrameRef.current = null;
        windowRef.current = [];
        rafRef.current = requestAnimationFrame(analyzeFrame);
        timerRef.current = setInterval(() => {
          setSecondsLeft((s) => { if (s <= 1) { stop(); return 0; } return s - 1; });
        }, 1000);
      } catch (e) {
        if (cancelled) return;
        // остановим stream, который мог успеть стартовать до ошибки
        if (streamRef.current) {
          streamRef.current.getTracks().forEach((t) => t.stop());
          streamRef.current = null;
        }
        setError("Не удалось включить камеру. Разреши доступ в браузере.");
        setPhase("intro");
      }
    })();

    return () => { cancelled = true; };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [phase]);

  const stop = () => {
    cleanup();
    setPhase("done");
    const acc = accumRef.current;
    const mean = (arr) => arr.length ? arr.reduce((a, b) => a + b, 0) / arr.length : 0;
    const std = (arr) => {
      if (arr.length < 2) return 0;
      const m = mean(arr);
      return Math.sqrt(arr.reduce((s, v) => s + (v - m) ** 2, 0) / arr.length);
    };
    const meanTilt = mean(acc.tilts);
    const tiltStd = std(acc.tilts);
    const meanMotion = mean(acc.motions);
    const stabilityFinal = Math.max(0, 1 - (std(acc.headXs) + std(acc.headYs)) * 20);

    const s = {
      head_x: Math.round(mean(acc.headXs) * 100) / 100,
      head_y: Math.round(mean(acc.headYs) * 100) / 100,
      tilt_deg: Math.round(meanTilt * 10) / 10,
      tilt_std: Math.round(tiltStd * 10) / 10,
      stability: Math.round(stabilityFinal * 100) / 100,
      motion_energy: Math.round(meanMotion * 1000) / 1000,
      in_frame_ratio: acc.frames > 0 ? Math.round((acc.inFrame / acc.frames) * 100) / 100 : 0,
      frames: acc.frames,
      total_sessions: (stored.sessions || 0) + 1,
    };
    setSummary(s);

    const next = {
      sessions: stored.sessions + 1,
      best_stability: Math.max(stored.best_stability || 0, stabilityFinal),
      history: [...(stored.history || []), { at: new Date().toISOString(), ...s }].slice(-50),
    };
    safeWrite(persistKey, next);

    trackActivityEvent("pose_session_stopped", { exercise_id: id, ...s });
    if (typeof onComplete === "function") onComplete({ id, summary: s });
  };

  const tiltWarnActive = Math.abs(metrics.tiltDeg) > tiltWarn;
  const headXPercent = metrics.headX * 100;
  const headYPercent = metrics.headY * 100;

  return (
    <section className="pose-analyzer" data-exercise-id={id}>
      <header className="pose-analyzer__header">
        <div>
          <span className="pose-analyzer__eyebrow">SISFLOW · POSE ANALYZER</span>
          <h2>{title}</h2>
          <p>{instruction}</p>
        </div>
        <div className="pose-analyzer__stats">
          <span>Лучшая стабильность</span>
          <strong>{Math.round((stored.best_stability || 0) * 100)}%</strong>
        </div>
      </header>

      {error ? <p className="pose-analyzer__error">{error}</p> : null}

      {phase === "intro" ? (
        <div className="pose-analyzer__panel">
          <h3>Как это работает</h3>
          <p className="pose-analyzer__hint">
            Анализатор без ML-моделей: оценивает положение и яркость верхней
            трети кадра как прокси для головы. Не ставит медицинский диагноз —
            это самонаблюдение. Встань так, чтобы лицо занимало верхнюю часть
            кадра, а фон был темнее лица.
          </p>
          <ul className="pose-analyzer__metrics-preview">
            <li><strong>Положение головы</strong> — центроид яркости</li>
            <li><strong>Наклон</strong> — разница левой/правой половины</li>
            <li><strong>Стабильность</strong> — дрожание за окно</li>
            <li><strong>Движение</strong> — разница соседних кадров</li>
          </ul>
          <button type="button" className="pose-analyzer__button" onClick={startSession}>
            Включить камеру и начать ({sessionSec} c)
          </button>
        </div>
      ) : null}

      {phase === "running" || phase === "done" ? (
        <div className="pose-analyzer__stage">
          <div className="pose-analyzer__video-wrap">
            <video
              ref={videoRef}
              className="pose-analyzer__video"
              autoPlay
              playsInline
              muted
              style={{ transform: "scaleX(-1)" }}
            />
            {/* Overlay: рамка-цель + индикатор положения головы */}
            {phase === "running" ? (
              <div className="pose-analyzer__overlay">
                <div className="pose-analyzer__guide" />
                <div
                  className={"pose-analyzer__head-marker" + (tiltWarnActive ? " is-warn" : "")}
                  style={{
                    left: `${100 - headXPercent}%`, // зеркало: разворачиваем X
                    top: `${Math.min(33, headYPercent)}%`,
                  }}
                />
                <div className="pose-analyzer__live-meta">
                  <span>Наклон: <strong>{Math.round(metrics.tiltDeg)}°</strong></span>
                  <span>Стабильность: <strong>{Math.round(metrics.stability * 100)}%</strong></span>
                  <span>Движение: <strong>{Math.round(metrics.motion * 1000)}</strong></span>
                  <span className="pose-analyzer__timer">⏱ {secondsLeft} c</span>
                </div>
              </div>
            ) : null}
          </div>
          <canvas ref={canvasRef} width={CANVAS_W} height={CANVAS_H} style={{ display: "none" }} />
        </div>
      ) : null}

      {phase === "running" ? (
        <button type="button" className="pose-analyzer__button" onClick={stop}>
          Остановить анализ
        </button>
      ) : null}

      {phase === "done" && summary ? (
        <div className="pose-analyzer__results">
          <h3>Результат анализа</h3>
          <div className="pose-analyzer__result-grid">
            <div>
              <span>Положение головы X</span>
              <strong>{Math.round(summary.head_x * 100)}%</strong>
            </div>
            <div>
              <span>Положение головы Y</span>
              <strong>{Math.round(summary.head_y * 100)}%</strong>
            </div>
            <div>
              <span>Средний наклон</span>
              <strong>{summary.tilt_deg}°</strong>
            </div>
            <div>
              <span>Разброс наклона</span>
              <strong>±{summary.tilt_std}°</strong>
            </div>
            <div>
              <span>Стабильность</span>
              <strong>{Math.round(summary.stability * 100)}%</strong>
            </div>
            <div>
              <span>Движение</span>
              <strong>{Math.round(summary.motion_energy * 1000)}</strong>
            </div>
          </div>
          <p className="pose-analyzer__hint">
            Наклон {Math.abs(summary.tilt_deg) > tiltWarn ? "превышает" : "в пределах"} порог {tiltWarn}°.
            Стабильность {Math.round(summary.stability * 100)}% —
            {summary.stability > 0.7 ? " отлично." : summary.stability > 0.4 ? " неплохо." : " много дрожания."}
            Кадров обработано: {summary.frames}.
          </p>
          <button type="button" className="pose-analyzer__button" onClick={() => setPhase("intro")}>
            Начать заново
          </button>
        </div>
      ) : null}
    </section>
  );
}
