
import React, { useEffect, useState } from "react";
import { SlotPhoto } from "./photoSlotContext.jsx";
import QuizResult from "../QuizResult";
import { useStandaloneExerciseTelemetry } from "../useStandaloneExerciseTelemetry";

export default function PhotoSingleChoice({ exercise, onComplete, telemetryExerciseType, telemetryExercise }) {
  const {
    id,
    prompt,
    options = [],
    answer,
    explanation,
    wrong_explanation,
    photo,
    behavior
  } = exercise || {};

  const [selected, setSelected] = useState(null);
  const [submitted, setSubmitted] = useState(false);

  // Трекеры телеметрии
  const {
    trackStart,
    trackChange,
    trackSubmit,
    trackRetry,
    trackEvaluation,
    trackComplete,
    getPayload
  } = useStandaloneExerciseTelemetry(telemetryExercise || exercise, telemetryExerciseType);

  useEffect(() => {
    trackStart();
  }, [trackStart]);

  const isDiagnostic = behavior?.mode === "diagnostic";

  // Выбор ответа
  const handleSelect = (idx) => {
    setSelected(idx);
    trackChange(idx);
  };

  // Завершение упражнения
  const handleComplete = (payload) => {
    trackComplete(payload);
    onComplete(payload);
  };

  // Отправка ответа
  const handleSubmit = () => {
    if (selected === null) return;

    const isCorrect = selected === answer;

    trackSubmit(selected);
    trackEvaluation(isCorrect, selected);

    if (isDiagnostic) {
      handleComplete(getPayload(isCorrect));
    } else {
      setSubmitted(true);
    }
  };

  // Повторная попытка
  const handleRetry = () => {
    trackRetry();
    setSubmitted(false);
    setSelected(null);
  };

  const isCorrect = selected === answer;

  return (
    <section className="lf-describe" data-exercise-id={id}>
      <header className="lf-meta">
        <span className="lf-badge">F2 · Выбор по фото</span>
      </header>

      <SlotPhoto
        slotRef={photo}
        className="lf-photo--describe"
      />

      <h3 className="lf-prompt">{prompt}</h3>

      <div
        style={{
          display: "flex",
          flexDirection: "column",
          gap: "10px",
          marginTop: "16px"
        }}
      >
        {options.map((opt, idx) => (
          <button
            key={idx}
            type="button"
            disabled={submitted}
            onClick={() => handleSelect(idx)}
            style={{
              padding: "14px",
              background: "var(--lf-card)",
              border: selected === idx
                ? "2px solid var(--lf-accent)"
                : "1px solid var(--lf-border)",
              borderRadius: 10,
              textAlign: "left"
            }}
          >
            {opt}
          </button>
        ))}
      </div>

      {!submitted ? (
        <button
          className="lf-btn lf-btn--primary"
          style={{
            marginTop: 16,
            width: "100%"
          }}
          onClick={handleSubmit}
          disabled={selected === null}
        >
          {isDiagnostic ? "Следующий вопрос →" : "Проверить"}
        </button>
      ) : (
        <QuizResult
          exerciseId={id}
          isCorrect={isCorrect}
          explanation={explanation}
          wrong_explanation={wrong_explanation}
          onRetry={handleRetry}
          onComplete={handleComplete}
          behavior={behavior}
          payload={getPayload(isCorrect)}
        />
      )}
    </section>
  );
}
