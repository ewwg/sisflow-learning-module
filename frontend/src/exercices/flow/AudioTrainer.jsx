/**
 * AudioTrainer.jsx — формат FLOW-E1 «Вокальный тренажёр» (audio_trainer).
 * SISFLOW Learning Module V2 — Sprint 2 (P1).
 *
 * Назначение: тренировка голоса через Web Audio API. Запись с микрофона,
 * детекция основного тона (pitch) автокорреляцией, сравнение с целевым
 * женским диапазоном (по умолчанию 165-255 Hz — типичный женский F0),
 * оценка каденции (слов/мин по паузам в энергии) и мониторинг громкости.
 *
 * Обучающий слой (добавлен после user feedback «результаты плохие и не
 * знаю, что делать»):
 *   1. Эталонный тон — кнопка «послушать цель» проигрывает oscillator на
 *      reference_pitch Hz (по умолчанию 210 — середина диапазона), чтобы
 *      был внутренний ориентир, а не вслепую.
 *   2. Калибровка базового F0 — первые CALIBRATE_SECONDS секунд записываем
 *      естественный голос, показываем «твой базовый тон ≈ X Hz» и дельту
 *      до цели. Так пользователь понимает, насколько реально надо «подтянуть».
 *   3. Большой живой индикатор «попал / мимо / ниже / выше» — цветной блок
 *      над иглой, видимый периферическим зрением, не мелкая игла.
 *   4. Дорожка-разминка: фазы speaking-session показывают текущий шаг
 *      (помычи → теперь фразу) поверх фразы.
 *   5. После сессии — конкретные рекомендации по соотношению результат/цель,
 *      не общие фразы.
 *   6. Ссылка на внешнее руководство (exercise.help_url) — если конфиг задаёт.
 *
 * Не делает магии: pitch-детекция через autocorrelation — простой и
 * устойчивый метод. Без external-библиотек, всё на AudioContext + getUserMedia.
 *
 * Приватность: аудио НЕ записывается и НЕ покидает браузер. Анализ
 * происходит в реальном времени на кадрах Float32Array, после кадра данные
 * сразу отбрасываются. В телеметрию уходят только агрегаты.
 */

import React, { useEffect, useMemo, useRef, useState } from "react";
import { trackActivityEvent } from "../../lib/telemetry";
import "./audioTrainer.css";

const DEFAULT_TARGET_MIN = 165;
const DEFAULT_TARGET_MAX = 255;
const DEFAULT_PHRASE = "Я разрешаю себе быть мягкой.";
const DEFAULT_SESSION_SECONDS = 30;
const DEFAULT_REFERENCE_PITCH = 210; // середина целевого диапазона
const DEFAULT_WARMUP_SECONDS = 6;
const CALIBRATE_SECONDS = 3; // первые 3с — замер базового F0
const BUFFER = 2048;

// Autocorrelation pitch detection (ACF2+). Возвращает F0 в Hz или null.
// Классическая нормировка: r(lag) = Σ x[i]·x[i+lag] / Σ x[i]² (та же сумма
// по i). Это даёт r в диапазоне ~[-1, 1], порог 0.5 реалистичен.
function detectPitch(buf, sampleRate) {
  const SIZE = buf.length;
  let rms = 0;
  for (let i = 0; i < SIZE; i += 1) rms += buf[i] * buf[i];
  rms = Math.sqrt(rms / SIZE);
  if (rms < 0.005) return null; // тишина (чувствительнее, чем было 0.01)

  // ACF2+: r(0) и r(1) обнуляем, чтобы не ловить lag=1 (высокочастотный шум)
  const r0 = (() => {
    let s = 0;
    for (let i = 2; i < SIZE; i += 1) s += buf[i] * buf[i];
    return s / (SIZE - 2);
  })();
  if (r0 <= 0) return null;

  const minLag = Math.floor(sampleRate / 400); // 400 Hz верх
  const maxLag = Math.floor(sampleRate / 70);  // 70 Hz низ

  // 1-й проход: ищем лучший лаг, нормировка Σ x[i]·x[i] (один множитель)
  let bestLag = -1;
  let bestCorr = 0;
  const corrTable = new Float32Array(maxLag + 1);
  for (let lag = minLag; lag <= maxLag; lag += 1) {
    let corr = 0;
    for (let i = 0; i < SIZE - lag; i += 1) {
      corr += buf[i] * buf[i + lag];
    }
    const r = corr / ((SIZE - lag) * r0); // корректная нормировка
    corrTable[lag] = r;
    if (r > bestCorr) { bestCorr = r; bestLag = lag; }
  }
  if (bestLag < 0 || bestCorr < 0.3) return null; // порог мягче (0.3), был 0.5

  // 2-й шаг: защита от октавной ошибки — если лучшим оказался кратный лаг
  // (2×, 3×), а реальный F0 — в половине/трети, выбираем меньший лаг с
  // сопоставимой корреляцией.
  for (const k of [2, 3]) {
    const alt = Math.round(bestLag / k);
    if (alt >= minLag && alt <= maxLag) {
      if (corrTable[alt] > bestCorr * 0.95) {
        bestLag = alt; // найден более короткий период с близкой корреляцией
      }
    }
  }

  // параболическая интерполяция вокруг пика для суб-sample точности
  const y0 = corrTable[bestLag - 1] || 0;
  const y1 = corrTable[bestLag] || 0;
  const y2 = corrTable[bestLag + 1] || 0;
  const denom = (y0 + y2 - 2 * y1);
  let refinedLag = bestLag;
  if (denom !== 0) {
    const shift = 0.5 * (y0 - y2) / denom;
    if (Math.abs(shift) < 1) refinedLag = bestLag + shift;
  }
  return sampleRate / refinedLag;
}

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

export default function AudioTrainer({ exercise = {}, onComplete }) {
  const {
    id = "audio-trainer-demo",
    title = "Вокальный тренажёр",
    instruction = "Говори фразы вслух. Цель — удержать высоту голоса в розовом диапазоне.",
    target_pitch_min: tMin = DEFAULT_TARGET_MIN,
    target_pitch_max: tMax = DEFAULT_TARGET_MAX,
    reference_pitch: refPitchCfg = DEFAULT_REFERENCE_PITCH,
    phrase = DEFAULT_PHRASE,
    session_seconds: sessionSec = DEFAULT_SESSION_SECONDS,
    warmup_seconds: warmupSecCfg = DEFAULT_WARMUP_SECONDS,
    help_url: helpUrl = "",
  } = exercise;

  const targetMin = Math.max(50, Number(tMin) || DEFAULT_TARGET_MIN);
  const targetMax = Math.min(500, Number(tMax) || DEFAULT_TARGET_MAX);
  const refPitch = Math.max(50, Math.min(500, Number(refPitchCfg) || DEFAULT_REFERENCE_PITCH));
  const durationSec = Math.max(5, Math.min(120, Number(sessionSec) || DEFAULT_SESSION_SECONDS));
  const warmupSec = Math.max(0, Math.min(30, Number(warmupSecCfg) || 0));

  const persistKey = exercise.persistKey || `sisflow_audio_${id}`;
  const stored = useMemo(() => safeRead(persistKey) || {
    sessions: 0, best_in_target_ratio: 0, best_pitch_stability: 0,
    total_seconds: 0, history: [],
  }, [persistKey]);

  const [state, setState] = useState("idle"); // idle | running | stopped
  const stateRef = useRef("idle");
  const [subPhase, setSubPhase] = useState("calibrating"); // calibrating | warming | speaking
  const [pitch, setPitch] = useState(0);
  const [db, setDb] = useState(-60);
  const [inTargetRatio, setInTargetRatio] = useState(0);
  const [meanPitch, setMeanPitch] = useState(0);
  const [basePitch, setBasePitch] = useState(0);  // замер естественного F0
  const [pitchStability, setPitchStability] = useState(0);
  const [cadenceWpm, setCadenceWpm] = useState(0);
  const [secondsLeft, setSecondsLeft] = useState(durationSec);
  const [errorMsg, setErrorMsg] = useState("");
  const [bestRatio, setBestRatio] = useState(stored.best_in_target_ratio || 0);
  const [referencePlaying, setReferencePlaying] = useState(false);

  const audioCtxRef = useRef(null);
  const analyserRef = useRef(null);
  const streamRef = useRef(null);
  const sourceRef = useRef(null);
  const rafRef = useRef(null);
  const bufRef = useRef(null);
  const accumRef = useRef({
    frames: 0, inTarget: 0, pitches: [], energies: [], lastVoiceAt: 0, voiceBursts: 0,
  });
  const timerRef = useRef(null);
  const subTimerRef = useRef(null);
  const refOscsRef = useRef([]);     // массив гармоник эталонного тона
  const refGainRef = useRef(null);
  const refCtxRef = useRef(null);      // отдельный AudioContext для эталона
  const calibRef = useRef({ pitches: [], frames: 0 });

  const cleanup = () => {
    if (rafRef.current) cancelAnimationFrame(rafRef.current);
    rafRef.current = null;
    if (timerRef.current) clearInterval(timerRef.current);
    timerRef.current = null;
    if (subTimerRef.current) clearTimeout(subTimerRef.current);
    subTimerRef.current = null;
    if (sourceRef.current) { try { sourceRef.current.disconnect(); } catch { /* noop */ } }
    sourceRef.current = null;
    if (streamRef.current) streamRef.current.getTracks().forEach((t) => t.stop());
    streamRef.current = null;
    if (audioCtxRef.current && audioCtxRef.current.state !== "closed") {
      audioCtxRef.current.close().catch(() => {});
    }
    audioCtxRef.current = null;
    analyserRef.current = null;
    bufRef.current = null;
  };

  const stopReference = () => {
    // Останавливаем все гармоники (их может быть до 3 — для гласной «а»).
    const oscs = refOscsRef.current;
    for (const o of oscs) {
      try { o.stop(); } catch { /* noop */ }
      try { o.disconnect(); } catch { /* noop */ }
    }
    refOscsRef.current = [];
    if (refGainRef.current) refGainRef.current = null;
    if (refCtxRef.current && refCtxRef.current.state !== "closed") {
      refCtxRef.current.close().catch(() => {});
    }
    refCtxRef.current = null;
    setReferencePlaying(false);
  };

  // Эталонный тон — три точки диапазона (низ / середина / верх).
  // Каждый тон — не чистая синусоида (звучит «гулом»), а гармонический состав,
  // имитирующий гласную «а»: основной тон + 2-я и 3-я гармоники с убывающими
  // амплитудами. Так слышен именно «голос», а не электронный зуммер.
  const refTones = useMemo(() => [
    { label: "низ",    hz: targetMin,                desc: "нижняя граница" },
    { label: "средний", hz: Math.round((targetMin + targetMax) / 2), desc: "середина" },
    { label: "верха",  hz: targetMax,               desc: "верхняя граница" },
  ], [targetMin, targetMax]);

  const [refIdx, setRefIdx] = useState(1); // по умолчанию «средний»
  const [libRef, setLibRef] = useState(null); // {id, label, url} из VoiceLibrary

  const playReference = async (idxOverride) => {
    stopReference();
    if (libRef && libRef.url) {
      // живой образец из библиотеки вместо осциллятора
      try {
        const AudioCtx = window.AudioContext || window.webkitAudioContext;
        const ctx = new AudioCtx();
        refCtxRef.current = ctx;
        if (ctx.state === "suspended") { try { await ctx.resume(); } catch { /* noop */ } }
        const resp = await fetch(libRef.url);
        if (!resp.ok) throw new Error("audio " + resp.status);
        const arr = await resp.arrayBuffer();
        const buf = await ctx.decodeAudioData(arr);
        const src = ctx.createBufferSource();
        src.buffer = buf;
        src.connect(ctx.destination);
        src.start();
        setReferencePlaying(true);
        src.onended = () => {
          setReferencePlaying(false);
        };
        return;
      } catch (e) {
        setErrorMsg("Не удалось проиграть образец из библиотеки — включаю синтетический тон.");
        // fallthrough to oscillator
      }
    }
    const idx = (typeof idxOverride === "number") ? idxOverride : refIdx;
    setRefIdx(idx);
    const f0 = refTones[idx].hz;
    try {
      const AudioCtx = window.AudioContext || window.webkitAudioContext;
      const ctx = new AudioCtx();
      refCtxRef.current = ctx;
      if (ctx.state === "suspended") { try { await ctx.resume(); } catch { /* noop */ } }

      // Гармоники гласной «а»: F0 + 2×F0 + 3×F0. Амплитуды 0.20 / 0.09 / 0.05
      // — примерный спектр женской гласной, без навязчивого «электронного»
      // тембра чистой синусоиды.
      const partials = [
        { ratio: 1, gain: 0.20 },
        { ratio: 2, gain: 0.09 },
        { ratio: 3, gain: 0.05 },
      ];
      const master = ctx.createGain();
      master.gain.value = 0;
      const now = ctx.currentTime;
      master.gain.setValueAtTime(0, now);
      master.gain.linearRampToValueAtTime(1, now + 0.08);     // fade in
      master.gain.setValueAtTime(1, now + 2.85);
      master.gain.linearRampToValueAtTime(0, now + 3.0);      // fade out
      master.connect(ctx.destination);

      const oscs = [];
      for (const p of partials) {
        const o = ctx.createOscillator();
        o.type = "sine";
        o.frequency.value = f0 * p.ratio;
        const g = ctx.createGain();
        g.gain.value = p.gain;
        o.connect(g).connect(master);
        o.start(now);
        o.stop(now + 3.05);
        oscs.push(o);
      }
      refOscsRef.current = oscs;
      refGainRef.current = master;
      setReferencePlaying(true);
      oscs[0].onended = () => {
        setReferencePlaying(false);
        refOscsRef.current = [];
      };
    } catch (e) {
      setErrorMsg("Не удалось проиграть эталонный тон.");
      setReferencePlaying(false);
    }
  };

  useEffect(() => () => { cleanup(); stopReference(); }, []);

  const analyzeFrame = () => {
    const analyser = analyserRef.current;
    const buf = bufRef.current;
    if (!analyser || !buf) return;
    analyser.getFloatTimeDomainData(buf);
    const sr = audioCtxRef.current.sampleRate;
    const f0 = detectPitch(buf, sr);

    // громкость (RMS → dB)
    let sum = 0;
    for (let i = 0; i < buf.length; i += 1) sum += buf[i] * buf[i];
    const rms = Math.sqrt(sum / buf.length);
    const dbVal = rms > 0 ? 20 * Math.log10(rms) : -60;
    setDb(Math.max(-60, dbVal));

    const acc = accumRef.current;
    acc.frames += 1;
    if (f0 && f0 > 60 && f0 < 500) {
      setPitch(f0);
      acc.pitches.push(f0);
      if (f0 >= targetMin && f0 <= targetMax) acc.inTarget += 1;
      // каденция: считаем «всплески голоса» (энергия выше порога) как слова
      if (dbVal > -30) {
        const now = performance.now();
        if (now - acc.lastVoiceAt > 250) acc.voiceBursts += 1;
        acc.lastVoiceAt = now;
      }
      acc.energies.push(dbVal);

      // во время калибровки собираем естественный F0 (без попытки попасть в цель)
      if (subPhase === "calibrating") {
        const c = calibRef.current;
        c.pitches.push(f0);
        c.frames += 1;
      }
    }
    rafRef.current = requestAnimationFrame(analyzeFrame);
  };

  const start = async () => {
    setErrorMsg("");
    try {
      const stream = await navigator.mediaDevices.getUserMedia({
        audio: { echoCancellation: true, noiseSuppression: true, autoGainControl: true },
        video: false,
      });
      streamRef.current = stream;
      const AudioCtx = window.AudioContext || window.webkitAudioContext;
      const ctx = new AudioCtx();
      audioCtxRef.current = ctx;
      // autoplay-policy: новый AudioContext стартует в "suspended" —
      // без resume() analyser не получает данные, pitch всегда null.
      if (ctx.state === "suspended") {
        try { await ctx.resume(); } catch { /* noop */ }
      }
      const source = ctx.createMediaStreamSource(stream);
      sourceRef.current = source;
      const analyser = ctx.createAnalyser();
      analyser.fftSize = BUFFER;
      analyser.smoothingTimeConstant = 0.2; // меньше сглаживания для pitch
      analyserRef.current = analyser;
      bufRef.current = new Float32Array(analyser.fftSize);
      source.connect(analyser);

      accumRef.current = {
        frames: 0, inTarget: 0, pitches: [], energies: [],
        lastVoiceAt: 0, voiceBursts: 0, startedAt: performance.now(),
      };
      calibRef.current = { pitches: [], frames: 0 };
      setBasePitch(0);
      setSubPhase("calibrating");
      stateRef.current = "running";
      setState("running");
      setSecondsLeft(durationSec);
      setPitch(0); setDb(-60); setInTargetRatio(0); setMeanPitch(0);
      setPitchStability(0); setCadenceWpm(0);
      trackActivityEvent("audio_session_started", {
        exercise_id: id, target_min: targetMin, target_max: targetMax, duration: durationSec,
      });
      rafRef.current = requestAnimationFrame(analyzeFrame);

      // Дорожка подфаз:
      //   0..CALIBRATE_SECONDS          → calibrating  (замер базового F0)
      //   CALIBRATE..CALIBRATE+warmup   → warming      (разминка-мычание)
      //   далее до конца                → speaking     (говорим фразу)
      const calibEnd = CALIBRATE_SECONDS * 1000;
      const warmupEnd = calibEnd + warmupSec * 1000;

      subTimerRef.current = setTimeout(() => {
        // завершение калибровки: фиксируем базовый F0
        const c = calibRef.current;
        if (c.pitches.length >= 3) {
          const sorted = [...c.pitches].sort((a, b) => a - b);
          // медиана устойчивее среднего к выбросам
          const med = sorted[Math.floor(sorted.length / 2)];
          setBasePitch(Math.round(med));
        }
        if (warmupSec > 0) {
          setSubPhase("warming");
          subTimerRef.current = setTimeout(() => setSubPhase("speaking"), warmupEnd - calibEnd);
        } else {
          setSubPhase("speaking");
        }
      }, calibEnd);

      timerRef.current = setInterval(() => {
        setSecondsLeft((s) => {
          if (s <= 1) { stop(); return 0; }
          return s - 1;
        });
      }, 1000);
    } catch (e) {
      setErrorMsg("Не удалось получить доступ к микрофону. Разреши доступ в браузере и попробуй снова.");
      cleanup();
      stateRef.current = "idle";
      setState("idle");
    }
  };

  const stop = () => {
    if (stateRef.current !== "running") return;

    stateRef.current = "stopped";
    cleanup();
    setState("stopped");
    setSubPhase("calibrating");
    const acc = accumRef.current;
    const ratio = acc.frames > 0 ? acc.inTarget / acc.frames : 0;
    const mean = acc.pitches.length
      ? acc.pitches.reduce((a, b) => a + b, 0) / acc.pitches.length
      : 0;
    // стабильность: 1 - (std/mean), ограничено снизу нулём
    let stability = 0;
    if (acc.pitches.length > 2) {
      const variance = acc.pitches.reduce((s, p) => s + (p - mean) ** 2, 0) / acc.pitches.length;
      const std = Math.sqrt(variance);
      stability = Math.max(0, 1 - std / (mean || 1));
    }
    const elapsedMin = Math.max(0.1, (performance.now() - acc.startedAt) / 60000);
    const wpm = Math.round(acc.voiceBursts / elapsedMin);

    setInTargetRatio(ratio);
    setMeanPitch(mean);
    setPitchStability(stability);
    setCadenceWpm(wpm);

    // персист
    const next = {
      sessions: stored.sessions + 1,
      best_in_target_ratio: Math.max(stored.best_in_target_ratio || 0, ratio),
      best_pitch_stability: Math.max(stored.best_pitch_stability || 0, stability),
      total_seconds: (stored.total_seconds || 0) + durationSec,
      history: [...(stored.history || []), {
        at: new Date().toISOString(),
        in_target_ratio: ratio, mean_pitch: mean,
        pitch_stability: stability, cadence_wpm: wpm,
      }].slice(-50),
    };
    safeWrite(persistKey, next);
    setBestRatio(next.best_in_target_ratio);

    const summary = {
      in_target_ratio: Math.round(ratio * 100) / 100,
      mean_pitch: Math.round(mean),
      pitch_stability: Math.round(stability * 100) / 100,
      cadence_wpm: wpm,
      db_peak: Math.round(Math.max(...(acc.energies || [-60]))),
      total_sessions: next.sessions,
    };
    trackActivityEvent("audio_session_stopped", {
      exercise_id: id, ...summary,
    });
    if (typeof onComplete === "function") onComplete({ id, summary });
  };

  // Большой индикатор состояния тона — виден периферическим зрением.
  const pitchZone = pitch === 0 ? "silent"
    : (pitch >= targetMin && pitch <= targetMax ? "in-target"
      : (pitch < targetMin ? "below" : "above"));
  const zoneLabel = {
    "silent": "тишина",
    "in-target": "в цели ✓",
    "below": "ниже цели",
    "above": "выше цели",
  }[pitchZone];

  // Текст подсказки по подфазе.
  const subPhaseHint = {
    calibrating: "Калибровка: говори естественно, обычным голосом — замеряем твой базовый тон.",
    warming: `Разминка: помычи «ммм» на удобной высоте ${warmupSec} c. Прислушайся к телу.`,
    speaking: `Теперь произноси фразу вслух, удерживая розовый диапазон.`,
  }[subPhase];

  // Конкретные рекомендации после сессии.
  const buildRecommendation = () => {
    const ratioPct = Math.round(inTargetRatio * 100);
    const deltaToTarget = meanPitch > 0 ? Math.round(meanPitch - targetMin) : 0;
    const deltaToCenter = meanPitch > 0 ? Math.round(meanPitch - refPitch) : 0;
    const parts = [];

    if (meanPitch === 0) {
      parts.push("За сессию не удалось поймать высоту голоса. Проверь, что микрофон не заглушен, и говори чуть громче — детектор чувствителен к тихой речи.");
      return parts;
    }
    if (ratioPct >= 80) {
      parts.push(`Отлично: ${ratioPct}% кадров в целевом диапазоне. Голос уже звучит в feminine-зоне. Закрепляй — повторяй фразу 2–3 раза в день, добавляя интонацию (вопрос → утверждение).`);
    } else if (ratioPct >= 50) {
      parts.push(`Неплохо: ${ratioPct}% в диапазоне, но есть «сползания». Скорее всего теряешь высоту к концу фразы — дыши животом и добирай воздух перед каждой фразой, не договаривай на выдохе.`);
    } else if (ratioPct >= 20) {
      parts.push(`Пока ${ratioPct}% в диапазоне. Базовый тон ${basePitch || "—"} Hz, цель ${targetMin}–${targetMax} Hz. Подтяни высоту примерно на ${Math.max(0, targetMin - (basePitch || meanPitch))} Hz вверх — это ощутимо, но не форсируй, иначе сорвёшь голос.`);
    } else {
      parts.push(`Только ${ratioPct}% в диапазоне. Не расстраивайся — это нормально на старте. Сначала поработай с эталонным тоном: послушай его 3–5 раз, потом мычи вместе с ним, и только потом произноси фразу. Высота — это мышечная привычка, она нарабатывается за 2–3 недели.`);
    }

    if (basePitch > 0 && basePitch < targetMin) {
      parts.push(`Твой естественный тон ≈ ${basePitch} Hz — до цели ${targetMin} Hz ещё ${targetMin - basePitch} Hz. Поднимай не рывком, а через глиссандо: тяни звук снизу вверх и обратно, как сирену.`);
    } else if (basePitch > targetMax) {
      parts.push(`Твой естественный тон ≈ ${basePitch} Hz — выше цели. Это редкий случай; возможно, ты уже звучишь в feminine-зоне, и цель можно сместить вверх (параметр target_pitch_max).`);
    }

    if (pitchStability < 0.4 && meanPitch > 0) {
      parts.push(`Стабильность ${Math.round(pitchStability * 100)}% — высота «прыгает». Перед фразой сделай вдох и зафиксируй опору: скажи первую гласную длинно («я-а-а разрешаю...»), дальше высота удержится легче.`);
    }

    if (cadenceWpm > 0 && (cadenceWpm < 100 || cadenceWpm > 200)) {
      parts.push(`Каденция ${cadenceWpm} слов/мин. ${cadenceWpm < 100 ? "Слишком медленно — теряется интонация, добавь темп." : "Слишком быстро — голос не успевает удержать высоту, замедли до 140–180."}`);
    } else if (cadenceWpm > 0) {
      parts.push(`Каденция ${cadenceWpm} слов/мин — в комфортном диапазоне.`);
    }

    if (helpUrl) {
      parts.push(`Больше упражнений и дневник практики — в руководстве по ссылке ниже.`);
    }
    return parts;
  };

  const needleLeft = Math.min(100, Math.max(0, ((pitch - 60) / (500 - 60)) * 100));
  const deltaBaseToTarget = basePitch > 0 ? (targetMin - basePitch) : null;
  const pitchStatus = pitch === 0 ? "silent" :
    (pitch >= targetMin && pitch <= targetMax ? "in-target" : "out-of-target");

  return (
    <section className="audio-trainer" data-exercise-id={id}>
      <header className="audio-trainer__header">
        <div>
          <span className="audio-trainer__eyebrow">SISFLOW · AUDIO TRAINER</span>
          <h2>{title}</h2>
          <p>{instruction}</p>
        </div>
        <div className="audio-trainer__stats">
          <span>Лучшая точность</span>
          <strong>{Math.round(bestRatio * 100)}%</strong>
        </div>
      </header>

      <div className="audio-trainer__panel">
        <div className="audio-trainer__phrase">
          <span className="audio-trainer__kicker">Фраза для произнесения</span>
          <p className="audio-trainer__phrase-text">«{phrase}»</p>
        </div>

        {/* Большой живой индикатор «попал / мимо» — виден периферическим зрением */}
        <div className={"audio-trainer__zone audio-trainer__zone--" + pitchZone}>
          <span className="audio-trainer__zone-label">{zoneLabel}</span>
          <span className="audio-trainer__zone-pitch">
            {pitch ? `${Math.round(pitch)} Hz` : "—"}
          </span>
        </div>

        {/* Индикатор высоты голоса */}
        <div className="audio-trainer__meter">
          <div className="audio-trainer__meter-label">
            <span>F0: {pitch ? `${Math.round(pitch)} Hz` : "—"}</span>
            <span>цель {targetMin}–{targetMax} Hz</span>
          </div>
          <div className="audio-trainer__scale">
            <div
              className={"audio-trainer__needle audio-trainer__needle--" + pitchStatus}
              style={{ left: `${needleLeft}%` }}
            />
            <div
              className="audio-trainer__target-zone"
              style={{
                left: `${((targetMin - 60) / (500 - 60)) * 100}%`,
                width: `${((targetMax - targetMin) / (500 - 60)) * 100}%`,
              }}
            />
          </div>
          <div className="audio-trainer__meter-axis">
            <span>60</span><span>165</span><span>255</span><span>500 Hz</span>
          </div>
        </div>

        {/* Громкость */}
        <div className="audio-trainer__db">
          <span>Громкость</span>
          <div className="audio-trainer__db-bar">
            <div
              className="audio-trainer__db-fill"
              style={{ width: `${Math.max(0, (db + 60) / 60) * 100}%` }}
            />
          </div>
          <span>{Math.round(db)} dB</span>
        </div>

        {/* Эталонный тон */}
        <div className="audio-trainer__ref">
          <span className="audio-trainer__ref-title">♪ Послушать эталон:</span>
          <div className="audio-trainer__ref-buttons">
            {refTones.map((t, i) => (
              <button
                key={t.label}
                type="button"
                className={"audio-trainer__ref-btn" + (i === refIdx && referencePlaying ? " is-playing" : "")}
                onClick={() => playReference(i)}
                disabled={referencePlaying}
              >
                {t.label}
                <span className="audio-trainer__ref-hz">{t.hz} Hz</span>
              </button>
            ))}
          </div>
          <span className="audio-trainer__ref-hint">
            {libRef
              ? `Эталон из библиотеки: ${libRef.label}. Нажми «Послушать» — и копируй тембр.`
              : "Три точки розового диапазона. Звучат как гласная «а», не как зуммер. Послушай каждый 3–5 раз, чтобы ухо запомнило высоту."}
          </span>
          {libRef ? (
            <button type="button" className="audio-trainer__ref-btn" onClick={() => setLibRef(null)}>
              Сбросить библиотечный эталон
            </button>
          ) : (
            <button
              type="button"
              className="audio-trainer__ref-btn"
              onClick={() => {
                try {
                  const raw = localStorage.getItem("voice_library_selected");
                  if (raw) setLibRef(JSON.parse(raw));
                  else setErrorMsg("Сначала выбери звук в «Библиотеке голосов».");
                } catch { setErrorMsg("Не удалось прочитать выбор из библиотеки."); }
              }}
            >
              ♪ Из библиотеки голосов
            </button>
          )}
        </div>

        {/* Подсказка по подфазе во время записи */}
        {state === "running" ? (
          <p className="audio-trainer__subphase">
            <strong>{subPhase === "calibrating" ? "Шаг 1/3" : subPhase === "warming" ? "Шаг 2/3" : "Шаг 3/3"}:</strong>{" "}
            {subPhaseHint}
            {subPhase === "calibrating" && basePitch > 0 ? ` Замер: твой базовый тон ≈ ${basePitch} Hz.` : ""}
            {subPhase === "speaking" && basePitch > 0 && deltaBaseToTarget !== null
              ? deltaBaseToTarget > 0
                ? ` Подтяни примерно на ${deltaBaseToTarget} Hz вверх от своего базового.`
                : deltaBaseToTarget < 0
                  ? " Ты уже выше цели — наоборот, слегка опустись."
                  : " Ты уже у нижней границы цели — держи эту высоту."
              : ""}
          </p>
        ) : null}

        {errorMsg ? <p className="audio-trainer__error">{errorMsg}</p> : null}

        {state === "running" ? (
          <div className="audio-trainer__row">
            <div className="audio-trainer__countdown">
              Осталось: <strong>{secondsLeft}</strong> c
            </div>
            <button type="button" className="audio-trainer__button" onClick={stop}>
              Стоп
            </button>
          </div>
        ) : (
          <button type="button" className="audio-trainer__button" onClick={start}>
            {state === "stopped" ? "Попробовать снова" : "Начать запись"}
          </button>
        )}
      </div>

      {state === "stopped" ? (
        <div className="audio-trainer__results">
          <h3>Результат сессии</h3>
          <div className="audio-trainer__result-grid">
            <div>
              <span>В целевом диапазоне</span>
              <strong>{Math.round(inTargetRatio * 100)}%</strong>
            </div>
            <div>
              <span>Средний F0</span>
              <strong>{Math.round(meanPitch)} Hz</strong>
            </div>
            <div>
              <span>Базовый тон</span>
              <strong>{basePitch || "—"} Hz</strong>
            </div>
            <div>
              <span>Стабильность</span>
              <strong>{Math.round(pitchStability * 100)}%</strong>
            </div>
            <div>
              <span>Каденция</span>
              <strong>{cadenceWpm} слов/мин</strong>
            </div>
          </div>

          <h4>Что делать дальше</h4>
          <ul className="audio-trainer__tips">
            {buildRecommendation().map((tip, i) => (
              <li key={i}>{tip}</li>
            ))}
          </ul>

          {helpUrl ? (
            <p className="audio-trainer__help-link">
              📖 Руководство по ежедневной практике:{" "}
              <a href={helpUrl} target="_blank" rel="noopener noreferrer">
                {helpUrl}
              </a>
            </p>
          ) : null}

          <p className="audio-trainer__hint">
            Розовый диапазон — типичный женский F0 (165–255 Hz). Чем больше
            кадров попадает в него и чем стабильнее высота, тем мягче звучит
            голос. Каденция 140–180 слов/мин даёт «текучую» речь без спешки.
          </p>
        </div>
      ) : null}
    </section>
  );
}
