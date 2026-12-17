/**
 * TrackedVideoSession.jsx
 * Формат: video_session
 *
 * Свой video-player с телеметрией просмотра.
 * Паттерн как у flow/standalone exercises:
 * - props: exercise, onComplete, profile, telemetryExerciseType, telemetryExercise
 * - useStandaloneExerciseTelemetry
 *
 * Схема exercise:
 * {
 *   id: "video-session-demo",
 *   title: "Видео-сессия",
 *   instruction: "Досмотри материал. Перемотка вперёд ограничена.",
 *   src: "/media/demo.mp4",
 *   poster: "/media/demo-poster.jpg",
 *   min_watch_ratio: 0.8,
 *   min_max_position_ratio: 0.9,
 *   max_focus_lost: 3,
 *   forbid_forward_seek: true,
 *   post_prompt: "Что закрепилось сильнее всего?",
 *   require_post_action: true
 * }
 */

import React, { useEffect, useMemo, useRef, useState } from "react";
import { useStandaloneExerciseTelemetry } from "../useStandaloneExerciseTelemetry";

function clamp01(v) {
  const n = Number(v) || 0;
  return Math.max(0, Math.min(1, n));
}

export default function TrackedVideoSession({
  exercise = {},
  onComplete,
  profile,
  telemetryExerciseType,
  telemetryExercise,
}) {
  const {
    id = "video-session-demo",
    title = "Видео-сессия",
    instruction = "Досмотри материал до конца. Просто открыть недостаточно.",
    src = "",
    poster = "",
    min_watch_ratio: minWatchRatio = 0.8,
    min_max_position_ratio: minMaxPositionRatio = 0.9,
    max_focus_lost: maxFocusLost = 3,
    forbid_forward_seek: forbidForwardSeek = true,
    post_prompt: postPrompt = "Коротко зафиксируй, что откликнулось.",
    require_post_action: requirePostAction = true,
  } = exercise;

  const videoRef = useRef(null);
  const lastTickRef = useRef(0);
  const maxPositionRef = useRef(0);

  const [watchedSeconds, setWatchedSeconds] = useState(0);
  const [maxPosition, setMaxPosition] = useState(0);
  const [duration, setDuration] = useState(0);
  const [focusLost, setFocusLost] = useState(0);
  const [seekViolations, setSeekViolations] = useState(0);
  const [ended, setEnded] = useState(false);
  const [postText, setPostText] = useState("");
  const [completed, setCompleted] = useState(false);

  const {
    trackStart,
    trackChange,
    trackSubmit,
    trackEvaluation,
    trackComplete,
    getPayload,
  } = useStandaloneExerciseTelemetry(
    telemetryExercise || exercise,
    telemetryExerciseType || "video_session"
  );

  useEffect(() => {
    trackStart();
  }, [id]); // eslint-disable-line react-hooks/exhaustive-deps

  useEffect(() => {
    const onVisibility = () => {
      if (document.hidden) {
        setFocusLost((v) => v + 1);
        const video = videoRef.current;
        if (video && !video.paused) video.pause();
      }
    };
    document.addEventListener("visibilitychange", onVisibility);
    return () => document.removeEventListener("visibilitychange", onVisibility);
  }, []);

  const watchRatio = useMemo(() => {
    if (!duration) return 0;
    return clamp01(watchedSeconds / duration);
  }, [watchedSeconds, duration]);

  const maxPosRatio = useMemo(() => {
    if (!duration) return 0;
    return clamp01(maxPosition / duration);
  }, [maxPosition, duration]);

  const meetsWatchRule =
    duration > 0 &&
    watchRatio >= minWatchRatio &&
    maxPosRatio >= minMaxPositionRatio &&
    focusLost <= maxFocusLost;

  const canFinish = meetsWatchRule && (!requirePostAction || postText.trim().length >= 3);

  const emitProgress = (extra = {}) => {
    trackChange({
      watched_seconds: Number(watchedSeconds.toFixed(1)),
      max_position: Number(maxPosition.toFixed(1)),
      duration: Number(duration.toFixed(1)),
      focus_lost: focusLost,
      seek_violations: seekViolations,
      ...extra,
    });
  };

  const handleLoadedMetadata = () => {
    const video = videoRef.current;
    if (!video) return;
    setDuration(video.duration || 0);
    lastTickRef.current = video.currentTime || 0;
  };

  const handleTimeUpdate = () => {
    const video = videoRef.current;
    if (!video) return;

    const current = video.currentTime || 0;
    const delta = current - lastTickRef.current;

    // засчитываем только плавное воспроизведение, не скачки
    if (delta > 0 && delta < 1.5 && !document.hidden) {
      setWatchedSeconds((v) => v + delta);
    }

    lastTickRef.current = current;

    if (current > maxPositionRef.current) {
      maxPositionRef.current = current;
      setMaxPosition(current);
    }
  };

  const handleSeeked = () => {
    const video = videoRef.current;
    if (!video) return;

    const current = video.currentTime || 0;
    const allowed = maxPositionRef.current + 10;

    if (forbidForwardSeek && current > allowed) {
      video.currentTime = maxPositionRef.current;
      setSeekViolations((v) => v + 1);
      lastTickRef.current = maxPositionRef.current;
      return;
    }

    lastTickRef.current = video.currentTime || 0;
  };

  const handleEnded = () => {
    setEnded(true);
    emitProgress({ ended: true });
  };

  const handleFinish = () => {
    if (!canFinish || completed) return;

    const payloadBase = {
      ...getPayload(true),
      video_session_id: id,
      watched_seconds: Number(watchedSeconds.toFixed(1)),
      max_position: Number(maxPosition.toFixed(1)),
      duration: Number(duration.toFixed(1)),
      watch_ratio: Number(watchRatio.toFixed(3)),
      max_position_ratio: Number(maxPosRatio.toFixed(3)),
      focus_lost: focusLost,
      seek_violations: seekViolations,
      ended,
      post_text: requirePostAction ? postText.trim() : null,
      profile_hint: profile?.identity_metrics || null,
      completed: true,
    };

    trackSubmit(payloadBase);
    trackEvaluation(true, payloadBase);
    trackComplete(payloadBase);
    setCompleted(true);

    if (typeof onComplete === "function") onComplete(payloadBase);
  };

  return (
    <section
      className="lf-describe"
      data-format="VIDEO_SESSION"
      data-exercise-id={id}
    >
      <header className="lf-meta">
        <span className="lf-badge">SisFlow · Video</span>
        <span className="lf-level">Tracked Session</span>
      </header>

      <div style={{ maxWidth: 820 }}>
        <h2 style={{ margin: "0 0 6px", fontSize: 22 }}>{title}</h2>
        <p style={{ margin: "0 0 16px", color: "var(--lf-muted, #666)" }}>
          {instruction}
        </p>

        {!src ? (
          <div
            style={{
              padding: 16,
              borderRadius: 12,
              border: "1px solid var(--lf-border, #e6e0d8)",
              background: "var(--lf-card, #fff)",
            }}
          >
            Не задан <code>exercise.src</code> для видео.
          </div>
        ) : (
          <div
            style={{
              background: "var(--lf-card, #fff)",
              border: "1px solid var(--lf-border, #e6e0d8)",
              borderRadius: 16,
              padding: 12,
              marginBottom: 16,
            }}
          >
            <video
              ref={videoRef}
              src={src}
              poster={poster || undefined}
              controls
              playsInline
              onLoadedMetadata={handleLoadedMetadata}
              onTimeUpdate={handleTimeUpdate}
              onSeeked={handleSeeked}
              onEnded={handleEnded}
              style={{ width: "100%", borderRadius: 12, display: "block" }}
            />
          </div>
        )}

        <div
          style={{
            display: "grid",
            gridTemplateColumns: "1fr 1fr",
            gap: 12,
            marginBottom: 16,
          }}
        >
          <Metric
            label="Просмотрено"
            value={`${Math.floor(watchedSeconds)}с / ${Math.floor(duration || 0)}с`}
          />
          <Metric
            label="Покрытие"
            value={`${Math.round(maxPosRatio * 100)}%`}
          />
          <Metric label="Потеря фокуса" value={String(focusLost)} />
          <Metric label="Нарушения перемотки" value={String(seekViolations)} />
        </div>

        <div
          style={{
            padding: 12,
            borderRadius: 12,
            background: meetsWatchRule ? "rgba(70, 140, 90, 0.08)" : "rgba(0,0,0,0.03)",
            border: "1px solid var(--lf-border, #e6e0d8)",
            marginBottom: 16,
            fontSize: 14,
          }}
        >
          {meetsWatchRule
            ? "Минимум просмотра выполнен."
            : "Недостаточно просмотра. Досмотрите материал без ухода с вкладки и без перескока в конец."}
        </div>

        {requirePostAction && (
          <div style={{ marginBottom: 16 }}>
            <label style={{ display: "block", marginBottom: 8, fontSize: 14 }}>
              {postPrompt}
            </label>
            <textarea
              value={postText}
              onChange={(e) => setPostText(e.target.value)}
              rows={3}
              placeholder="1–2 фразы"
              style={{
                width: "100%",
                borderRadius: 12,
                border: "1px solid var(--lf-border, #e0e0e0)",
                padding: 12,
                resize: "vertical",
              }}
            />
          </div>
        )}

        <button
          type="button"
          className="lf-btn lf-btn--primary"
          disabled={!canFinish || completed}
          onClick={handleFinish}
          style={{ width: "100%" }}
        >
          {completed ? "Сессия закрыта" : "Завершить видео-сессию →"}
        </button>
      </div>
    </section>
  );
}

function Metric({ label, value }) {
  return (
    <div
      style={{
        padding: 12,
        borderRadius: 12,
        border: "1px solid var(--lf-border, #e6e0d8)",
        background: "var(--lf-card, #fff)",
      }}
    >
      <div style={{ fontSize: 12, color: "var(--lf-muted, #777)", marginBottom: 4 }}>
        {label}
      </div>
      <div style={{ fontSize: 16, fontWeight: 600 }}>{value}</div>
    </div>
  );
}