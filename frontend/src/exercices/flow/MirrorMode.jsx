/**
 * MirrorMode.jsx — формат FLOW-F1 «Зеркальный режим» (mirror_mode).
 * SISFLOW Learning Module V2 — Sprint 2 (P1).
 *
 * Назначение: визуальное самонаблюдение через веб-камеру. Серия коротких
 * заданий-промптов накладывается поверх живого видео. Пользователь видит
 * себя и выполняет задание (улыбнуться, наклонить голову, расслабить плечи,
 * встретить собственный взгляд). Это базовый conditioning-слой для
 * принятия тела и мягкого контакта с собой.
 *
 * Без ML: задача НЕ анализирует изображение автоматически (для этого есть
 * PoseAnalyzer). Здесь срабатывает само зеркало: пользователь видит себя
 * и замечает реакцию. Прогресс идёт по таймеру, не по распознаванию.
 *
 * Схема упражнения (standalone, content из registry.jsx → sample):
 * {
 *   id: 'mirror-mode-demo',
 *   title: 'Зеркальный режим',
 *   instruction: 'Включи камеру и пройди серию заданий-взглядов.',
 *   task_seconds: 12,                // длительность одного задания
 *   tasks: [
 *     { id: 'm01', text: 'Посмотри себе в глаза. Не отводи взгляд 12 секунд.', hint: 'Если страшно — это нормально. Просто смотри.' },
 *     { id: 'm02', text: 'Медленно улыбнись себе.', hint: 'Не натянуто. Как будто встретила подругу.' },
 *     { id: 'm03', text: 'Опусти плечи вниз и назад.', hint: 'Почувствуй, как уходит напряжение.' },
 *     { id: 'm04', text: 'Скажи вслух: «Я рада тебя видеть».', hint: 'Глядя в свои глаза.' },
 *   ],
 * }
 *
 * Прогресс:
 *   persistKey — ключ localStorage: { sessions, completed_tasks, history: [] }
 *   onComplete({ id, summary }) — после последнего задания.
 *
 * Телеметрия: trackActivityEvent:
 *   mirror_session_started, mirror_task_started, mirror_task_completed,
 *   mirror_session_completed.
 *
 * Приватность: видео НЕ записывается, НЕ покидает браузер. stream прямо
 * в <video>, без canvas-захвата. В телеметрии — только ID задач и тайминги.
 */

import React, { useEffect, useMemo, useRef, useState } from "react";
import { trackActivityEvent } from "../../lib/telemetry";
import "./mirrorMode.css";

const DEFAULT_TASKS = [
  { id: "m01", text: "Посмотри себе в глаза. Не отводи взгляд.", hint: "Если страшно — это нормально. Просто смотри." },
  { id: "m02", text: "Медленно улыбнись себе.", hint: "Не натянуто. Как будто встретила подругу." },
  { id: "m03", text: "Опусти плечи вниз и назад.", hint: "Почувствуй, как уходит напряжение." },
  { id: "m04", text: "Скажи вслух: «Я рада тебя видеть».", hint: "Глядя в свои глаза." },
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

export default function MirrorMode({ exercise = {}, onComplete }) {
  const {
    id = "mirror-mode-demo",
    title = "Зеркальный режим",
    instruction = "Включи камеру и пройди серию заданий-взглядов.",
    task_seconds: taskSecCfg = 12,
    tasks: tasksCfg = DEFAULT_TASKS,
  } = exercise;

  const tasks = useMemo(
    () => (Array.isArray(tasksCfg) && tasksCfg.length > 0 ? tasksCfg : DEFAULT_TASKS),
    [tasksCfg],
  );
  const taskSec = Math.max(5, Math.min(60, Number(taskSecCfg) || 12));

  const persistKey = exercise.persistKey || `sisflow_mirror_${id}`;
  const stored = useMemo(() => safeRead(persistKey) || {
    sessions: 0, completed_tasks: 0, history: [],
  }, [persistKey]);

  const [phase, setPhase] = useState("intro"); // intro | running | done
  const [taskIndex, setTaskIndex] = useState(0);
  const [secondsLeft, setSecondsLeft] = useState(taskSec);
  const [error, setError] = useState("");
  const [camReady, setCamReady] = useState(false);
  const [completedTasks, setCompletedTasks] = useState(0);

  const videoRef = useRef(null);
  const streamRef = useRef(null);
  const timerRef = useRef(null);
  const taskIndexRef = useRef(0);
  const completedTasksRef = useRef(0);

  const stopCamera = () => {
    if (timerRef.current) clearInterval(timerRef.current);
    timerRef.current = null;
    if (streamRef.current) streamRef.current.getTracks().forEach((t) => t.stop());
    streamRef.current = null;
    if (videoRef.current) videoRef.current.srcObject = null;
    setCamReady(false);
  };

  useEffect(() => () => stopCamera(), []);

  const startCamera = async () => {
    setError("");
    try {
      const stream = await navigator.mediaDevices.getUserMedia({
        video: { facingMode: "user", width: { ideal: 1280 }, height: { ideal: 720 } },
        audio: false,
      });
      streamRef.current = stream;
      if (videoRef.current) {
        videoRef.current.srcObject = stream;
        await videoRef.current.play().catch(() => {});
      }
      setCamReady(true);
      return true;
    } catch (e) {
      setError("Не удалось включить камеру. Разреши доступ в браузере.");
      return false;
    }
  };

  const startSession = () => {
    setError("");
    taskIndexRef.current = 0;
    completedTasksRef.current = 0;
    setTaskIndex(0);
    setSecondsLeft(taskSec);
    setCompletedTasks(0);
    setPhase("running");   // сначала рендерим <video>, потом камера в useEffect
  };

  // Камера стартует, когда phase==="running" и <video> смонтирован.
  useEffect(() => {
    if (phase !== "running") return;
    let cancelled = false;

    (async () => {
      try {
        const stream = await navigator.mediaDevices.getUserMedia({
          video: { facingMode: "user", width: { ideal: 1280 }, height: { ideal: 720 } },
          audio: false,
        });
        if (cancelled) { stream.getTracks().forEach((t) => t.stop()); return; }
        streamRef.current = stream;
        const video = videoRef.current;
        if (!video) { stream.getTracks().forEach((t) => t.stop()); return; }
        video.srcObject = stream;
        await new Promise((resolve) => {
          if (video.readyState >= 2) { resolve(); return; }
          video.addEventListener("loadeddata", resolve, { once: true });
          setTimeout(resolve, 1500);
        });
        await video.play().catch(() => {});
        setCamReady(true);
        trackActivityEvent("mirror_session_started", {
          exercise_id: id, tasks_count: tasks.length, task_seconds: taskSec,
        });
        startTaskTimer(0);
      } catch (e) {
        if (cancelled) return;
        setError("Не удалось включить камеру. Разреши доступ в браузере.");
        setPhase("intro");
      }
    })();

    return () => { cancelled = true; };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [phase]);



  const startTaskTimer = (idx) => {
    if (timerRef.current) clearInterval(timerRef.current);
    trackActivityEvent("mirror_task_started", {
      exercise_id: id, task_id: tasks[idx].id, task_index: idx,
    });
    setSecondsLeft(taskSec);
    timerRef.current = setInterval(() => {
      setSecondsLeft((s) => {
        if (s <= 1) {
          advanceTask();
          return 0;
        }
        return s - 1;
      });
    }, 1000);
  };

  const advanceTask = () => {
    const currentIndex = taskIndexRef.current;
    const nextCompleted = completedTasksRef.current + 1;

    completedTasksRef.current = nextCompleted;
    setCompletedTasks(nextCompleted);

    trackActivityEvent("mirror_task_completed", {
      exercise_id: id,
      task_id: tasks[currentIndex].id,
      task_index: currentIndex,
    });

    if (currentIndex + 1 < tasks.length) {
      const nextIdx = currentIndex + 1;

      taskIndexRef.current = nextIdx;
      setTaskIndex(nextIdx);
      startTaskTimer(nextIdx);
    } else {
      finishSession(nextCompleted);
    }
  };

  const finishSession = (totalCompleted) => {
    if (timerRef.current) clearInterval(timerRef.current);
    timerRef.current = null;
    stopCamera();
    setPhase("done");
    const next = {
      sessions: stored.sessions + 1,
      completed_tasks: (stored.completed_tasks || 0) + totalCompleted,
      history: [...(stored.history || []), {
        at: new Date().toISOString(),
        completed: totalCompleted,
        total: tasks.length,
      }].slice(-50),
    };
    safeWrite(persistKey, next);
    trackActivityEvent("mirror_session_completed", {
      exercise_id: id,
      completed: totalCompleted,
      total: tasks.length,
      total_sessions: next.sessions,
    });
    if (typeof onComplete === "function") {
      onComplete({ id, summary: { completed: totalCompleted, total: tasks.length } });
    }
  };

  const skipTask = () => {
    if (taskIndex + 1 < tasks.length) {
      const nextIdx = taskIndex + 1;
      setTaskIndex(nextIdx);
      startTaskTimer(nextIdx);
    } else {
      finishSession(completedTasks);
    }
  };

  const cancelSession = () => {
    stopCamera();
    setPhase("intro");
    setTaskIndex(0);
    setCompletedTasks(0);
  };

  const currentTask = tasks[taskIndex];
  const progress = ((taskIndex + (secondsLeft === 0 ? 1 : 0)) / tasks.length) * 100;

  return (
    <section className="mirror-mode" data-exercise-id={id}>
      <header className="mirror-mode__header">
        <div>
          <span className="mirror-mode__eyebrow">SISFLOW · MIRROR MODE</span>
          <h2>{title}</h2>
          <p>{instruction}</p>
        </div>
        <div className="mirror-mode__stats">
          <span>Сессий пройдено</span>
          <strong>{stored.sessions || 0}</strong>
        </div>
      </header>

      {error ? <p className="mirror-mode__error">{error}</p> : null}

      {phase === "intro" ? (
        <div className="mirror-mode__panel">
          <h3>Перед стартом</h3>
          <p className="mirror-mode__hint">
            Найди место, где ты одна и где никто не помешает 2-3 минуты.
            Камера покажет твоё лицо — никто, кроме тебя, это не увидит.
            Видео не записывается и не покидает браузер.
          </p>
          <ul className="mirror-mode__task-preview">
            {tasks.map((t, i) => (
              <li key={t.id}>
                <span>{i + 1}.</span> {t.text}
              </li>
            ))}
          </ul>
          <button type="button" className="mirror-mode__button" onClick={startSession}>
            Включить камеру и начать
          </button>
        </div>
      ) : null}

      {phase === "running" ? (
        <div className="mirror-mode__stage">
          <div className="mirror-mode__video-wrap">
            <video
              ref={videoRef}
              className="mirror-mode__video"
              autoPlay
              playsInline
              muted
              style={{ transform: "scaleX(-1)" }}
            />
            <div className="mirror-mode__overlay">
              <div className="mirror-mode__overlay-top">
                <span className="mirror-mode__task-counter">
                  Задание {taskIndex + 1} / {tasks.length}
                </span>
                <span className="mirror-mode__timer">{secondsLeft} c</span>
              </div>
              <div className="mirror-mode__overlay-center">
                <p className="mirror-mode__task-text">{currentTask.text}</p>
                <p className="mirror-mode__task-hint">{currentTask.hint}</p>
              </div>
              <div className="mirror-mode__overlay-bottom">
                <div className="mirror-mode__progress-bar">
                  <div className="mirror-mode__progress-fill" style={{ width: `${progress}%` }} />
                </div>
                <div className="mirror-mode__overlay-actions">
                  <button type="button" className="mirror-mode__button mirror-mode__button--ghost" onClick={cancelSession}>
                    Отмена
                  </button>
                  <button type="button" className="mirror-mode__button" onClick={skipTask}>
                    Дальше →
                  </button>
                </div>
              </div>
            </div>
          </div>
        </div>
      ) : null}

      {phase === "done" ? (
        <div className="mirror-mode__panel">
          <p className="mirror-mode__kicker">Сессия завершена</p>
          <h3>Пройдено заданий: {completedTasks} из {tasks.length}</h3>
          <p className="mirror-mode__hint">
            Зеркальный режим учит замечать свою реакцию на собственное отражение.
            Регулярная практика снижает избегание зеркала и помогает мягче
            относиться к себе. RegressionDetector позже увидит, если Sessions
            начнут прерываться чаще обычного.
          </p>
          <button type="button" className="mirror-mode__button" onClick={() => setPhase("intro")}>
            Начать заново
          </button>
        </div>
      ) : null}
    </section>
  );
}
