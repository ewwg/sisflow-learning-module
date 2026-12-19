/**
 * MorningCheckin.jsx
 * Формат: morning_checkin
 *
 * Утренний visual check-in:
 * - webcam snapshot
 * - self-report
 * - status: passed | soft_fail | hard_fail
 *
 * props: exercise, onComplete, profile, telemetryExerciseType, telemetryExercise
 */

import React, { useEffect, useRef, useState } from "react";
import { useStandaloneExerciseTelemetry } from "../useStandaloneExerciseTelemetry";

const DEFAULT_CHECKS = [
  { id: "smooth", label: "Кожа гладкая / без заметной щетины" },
  { id: "care", label: "Утренний уход сделан" },
  { id: "soft_face", label: "Лицо без жёсткой маски" },
  { id: "makeup", label: "Лёгкий макияж / акцент (если требуется фазой)" },
];

function scoreFromSelfReport(report, requiredIds = []) {
  const total = Object.keys(report).length || 1;
  const yesCount = Object.values(report).filter(Boolean).length;
  const ratio = yesCount / total;

  const requiredMissing = requiredIds.some((id) => !report[id]);

  if (requiredMissing) return "hard_fail";
  if (ratio >= 0.75) return "passed";
  if (ratio >= 0.5) return "soft_fail";
  return "hard_fail";
}

export default function MorningCheckin({
  exercise = {},
  onComplete,
  profile,
  telemetryExerciseType,
  telemetryExercise,
}) {
  const {
    id = "morning-checkin-demo",
    title = "Утренний check-in",
    instruction = "Сделай снимок и отметь состояние. Это точка входа в день.",
    checks = DEFAULT_CHECKS,
    required_check_ids: requiredCheckIds = ["smooth", "care"],
    require_snapshot: requireSnapshot = true,
  } = exercise;

  const videoRef = useRef(null);
  const canvasRef = useRef(null);
  const streamRef = useRef(null);

  const [cameraError, setCameraError] = useState("");
  const [cameraReady, setCameraReady] = useState(false);
  const [snapshot, setSnapshot] = useState(null);
  const [report, setReport] = useState(() =>
    Object.fromEntries((checks || []).map((c) => [c.id, false]))
  );
  const [note, setNote] = useState("");
  const [status, setStatus] = useState(null);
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
    telemetryExerciseType || "morning_checkin"
  );

  useEffect(() => {
    trackStart();
    startCamera();
    return () => stopCamera();
  }, [id]); // eslint-disable-line react-hooks/exhaustive-deps

  const startCamera = async () => {
    setCameraError("");
    setCameraReady(false);
    try {
      const stream = await navigator.mediaDevices.getUserMedia({
        video: { facingMode: "user" },
        audio: false,
      });
      streamRef.current = stream;
      if (videoRef.current) {
        videoRef.current.srcObject = stream;
        await videoRef.current.play();
        setCameraReady(true);
      }
    } catch (err) {
      setCameraError("Камера недоступна. Можно пройти check-in через self-report.");
      setCameraReady(false);
    }
  };

  const stopCamera = () => {
    if (streamRef.current) {
      streamRef.current.getTracks().forEach((t) => t.stop());
      streamRef.current = null;
    }
  };

  const takeSnapshot = () => {
    const video = videoRef.current;
    const canvas = canvasRef.current;
    if (!video || !canvas) return;

    const w = video.videoWidth || 640;
    const h = video.videoHeight || 480;
    canvas.width = w;
    canvas.height = h;
    const ctx = canvas.getContext("2d");
    ctx.drawImage(video, 0, 0, w, h);
    const dataUrl = canvas.toDataURL("image/jpeg", 0.85);
    setSnapshot(dataUrl);
    trackChange({ snapshot: true });
  };

  const toggleCheck = (checkId) => {
    setReport((prev) => {
      const next = { ...prev, [checkId]: !prev[checkId] };
      trackChange({ report: next });
      return next;
    });
  };

  // Заглушка под будущий CV
  const analyzeFrame = async () => {
    return {
      face_present: Boolean(snapshot) || cameraReady,
      smooth_score: null,
      makeup_score: null,
      softness_score: null,
      engine: "stub_v1",
    };
  };

  const handleSubmit = async () => {
    if (completed) return;
    if (requireSnapshot && !snapshot && !cameraError) return;

    const cv = await analyzeFrame();
    const finalStatus = scoreFromSelfReport(report, requiredCheckIds);
    const passed = finalStatus === "passed";

    const payload = {
      ...getPayload(passed),
      checkin_id: id,
      status: finalStatus,
      report,
      note: note.trim() || null,
      has_snapshot: Boolean(snapshot),
      snapshot_preview: snapshot ? true : false,
      cv,
      profile_hint: profile?.identity_metrics || null,
      completed: true,
    };

    setStatus(finalStatus);
    setCompleted(true);

    trackSubmit(payload);
    trackEvaluation(passed, payload);
    trackComplete(payload);
    stopCamera();

    if (typeof onComplete === "function") onComplete(payload);
  };

  const canSubmit =
    !completed &&
    (!requireSnapshot || Boolean(snapshot) || Boolean(cameraError));

  return (
    <section className="lf-describe" data-format="MORNING_CHECKIN" data-exercise-id={id}>
      <header className="lf-meta">
        <span className="lf-badge">SisFlow · Check-in</span>
        <span className="lf-level">Morning Gate</span>
      </header>

      <div style={{ maxWidth: 860 }}>
        <h2 style={{ margin: "0 0 6px", fontSize: 22 }}>{title}</h2>
        <p style={{ margin: "0 0 16px", color: "var(--lf-muted, #666)" }}>{instruction}</p>

        <div
          style={{
            display: "grid",
            gridTemplateColumns: "1.2fr 0.8fr",
            gap: 16,
          }}
        >
          <div
            style={{
              background: "var(--lf-card, #fff)",
              border: "1px solid var(--lf-border, #e6e0d8)",
              borderRadius: 16,
              padding: 12,
            }}
          >
            {!snapshot ? (
              <>
                <video
                  ref={videoRef}
                  playsInline
                  muted
                  style={{
                    width: "100%",
                    borderRadius: 12,
                    background: "#000",
                    minHeight: 280,
                    objectFit: "cover",
                  }}
                />
                <div style={{ display: "flex", gap: 8, marginTop: 10 }}>
                  <button
                    type="button"
                    className="lf-btn lf-btn--primary"
                    onClick={takeSnapshot}
                    disabled={!cameraReady}
                  >
                    Сделать снимок
                  </button>
                  <button type="button" className="lf-btn" onClick={startCamera}>
                    Перезапустить камеру
                  </button>
                </div>
              </>
            ) : (
              <>
                <img
                  src={snapshot}
                  alt="morning-checkin"
                  style={{ width: "100%", borderRadius: 12, display: "block" }}
                />
                <button
                  type="button"
                  className="lf-btn"
                  style={{ marginTop: 10 }}
                  onClick={() => {
                    setSnapshot(null);
                    startCamera();
                  }}
                >
                  Переснять
                </button>
              </>
            )}

            {cameraError && (
              <div style={{ marginTop: 10, color: "crimson", fontSize: 14 }}>
                {cameraError}
              </div>
            )}
            <canvas ref={canvasRef} style={{ display: "none" }} />
          </div>

          <div
            style={{
              background: "var(--lf-card, #fff)",
              border: "1px solid var(--lf-border, #e6e0d8)",
              borderRadius: 16,
              padding: 16,
            }}
          >
            <div style={{ fontWeight: 600, marginBottom: 10 }}>Самоотчёт</div>
            <div style={{ display: "flex", flexDirection: "column", gap: 8 }}>
              {checks.map((c) => (
                <label
                  key={c.id}
                  style={{
                    display: "flex",
                    gap: 8,
                    alignItems: "center",
                    fontSize: 14,
                    padding: "8px 10px",
                    borderRadius: 10,
                    border: "1px solid var(--lf-border, #eee)",
                  }}
                >
                  <input
                    type="checkbox"
                    checked={!!report[c.id]}
                    onChange={() => toggleCheck(c.id)}
                  />
                  <span>{c.label}</span>
                </label>
              ))}
            </div>

            <div style={{ marginTop: 12 }}>
              <div style={{ fontSize: 13, marginBottom: 6 }}>Короткий комментарий</div>
              <textarea
                rows={3}
                value={note}
                onChange={(e) => setNote(e.target.value)}
                placeholder="Что сейчас сильнее: собранность, сопротивление, мягкость?"
                style={{
                  width: "100%",
                  borderRadius: 10,
                  border: "1px solid var(--lf-border, #e0e0e0)",
                  padding: 10,
                }}
              />
            </div>
          </div>
        </div>

        <div style={{ marginTop: 16 }}>
          <button
            type="button"
            className="lf-btn lf-btn--primary"
            disabled={!canSubmit}
            onClick={handleSubmit}
            style={{ width: "100%" }}
          >
            {completed ? `Check-in закрыт: ${status}` : "Сдать утренний check-in →"}
          </button>
        </div>

        {status && (
          <div
            style={{
              marginTop: 12,
              padding: 12,
              borderRadius: 12,
              border: "1px solid var(--lf-border, #e6e0d8)",
              background:
                status === "passed"
                  ? "rgba(70,140,90,0.08)"
                  : status === "soft_fail"
                  ? "rgba(180,140,40,0.10)"
                  : "rgba(160,60,60,0.08)",
            }}
          >
            Статус: <b>{status}</b>
          </div>
        )}
      </div>
    </section>
  );
}