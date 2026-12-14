import React, { useEffect, useRef } from "react";
import { trackActivityEvent } from "../lib/telemetry";

export default function QuizResult({ 
  exerciseId, // <-- Добавили ID для трекера
  isCorrect, 
  explanation, 
  wrong_explanation, 
  onRetry, 
  onComplete, 
  behavior = {},
  payload 
}) {
  const showFeedback = behavior.show_feedback !== false;
  const allowRetry = behavior.allow_retry !== false;
  const allowSkip = behavior.allow_skip !== false;
  const feedbackEventKeyRef = useRef(null);

  // StrictMode replays effects in development. Deduplicate the same feedback
  // for the same exercise attempt while allowing feedback on later attempts.
  useEffect(() => {
    if (!showFeedback) return;

    const attempt = payload?.attempt_number ?? payload?.attempts ?? 1;
    const eventKey = `${exerciseId}:${attempt}:${isCorrect}`;
    if (feedbackEventKeyRef.current === eventKey) return;

    feedbackEventKeyRef.current = eventKey;
    trackActivityEvent("exercise_feedback_shown", {
      task_id: exerciseId,
      exercise_id: exerciseId,
      correct: isCorrect,
      attempt_number: attempt,
      client_attempt_id: payload?.client_attempt_id ?? null,
      task_instance_id: payload?.task_instance_id ?? null,
    });
  }, [showFeedback, exerciseId, isCorrect, payload?.attempt_number, payload?.attempts]);

  const handleRetryClick = () => {
    if (onRetry) onRetry();
  };

  const handleSkipClick = () => {
    trackActivityEvent("exercise_skipped", {
      task_id: exerciseId,
      exercise_id: exerciseId,
      client_attempt_id: payload?.client_attempt_id ?? null,
      task_instance_id: payload?.task_instance_id ?? null,
    });
    if (onComplete) onComplete(payload || { passed: false });
  };

  if (!showFeedback) {
    return (
      <div style={{ marginTop: 24 }}>
        <button 
          className="lf-btn lf-btn--primary" 
          style={{ width: "100%" }} 
          onClick={() => onComplete(payload || { passed: isCorrect })}
        >
          Следующий вопрос →
        </button>
      </div>
    );
  }

  const feedbackText = isCorrect ? explanation : (wrong_explanation || explanation);
  
  return (
    <div className="lf-result" style={{ marginTop: 24 }}>
      <div className={`lf-banner ${isCorrect ? "lf-banner--ok" : "lf-banner--bad"}`}>
        {isCorrect ? "Верно!" : "Неверно."}
      </div>
      
      {feedbackText && (
        <p className="lf-explanation" style={{ marginTop: 12, borderLeftColor: isCorrect ? "var(--lf-ok)" : "var(--lf-error)" }}>
          {feedbackText}
        </p>
      )}

      {isCorrect ? (
        <button className="lf-btn lf-btn--primary" style={{ width: "100%", marginTop: 16 }} onClick={() => onComplete(payload || { passed: true })}>
          Дальше →
        </button>
      ) : (
        <div style={{ display: "flex", flexDirection: "column", gap: 10, marginTop: 16 }}>
          {allowRetry && (
            <button className="lf-btn lf-btn--primary" onClick={handleRetryClick}>
              Попробовать снова
            </button>
          )}
          {allowSkip && (
            <button className="lf-btn lf-btn--ghost" onClick={handleSkipClick}>
              Пропустить (засчитать ошибку)
            </button>
          )}
        </div>
      )}
    </div>
  );
}