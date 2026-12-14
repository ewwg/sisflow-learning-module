import React, { useState } from "react";
import { SlotPhoto } from "../photo/photoSlotContext.jsx"; // если лежит в text, путь может отличаться

export default function SingleChoice({ exercise, onComplete }) {
  const { id, prompt, options = [], answer, explanation, wrong_explanation, photo } = exercise || {};
  const [selected, setSelected] = useState(null);
  const [submitted, setSubmitted] = useState(false);

  const handleSubmit = () => {
    if (selected === null) return;
    setSubmitted(true);
  };

  const isCorrect = selected === answer;
  const feedbackText = isCorrect ? explanation : (wrong_explanation || explanation);

  return (
    <section className="lf-describe" data-exercise-id={id}>
      <header className="lf-meta">
        <span className="lf-badge">Single Choice</span>
      </header>

      {photo && <SlotPhoto slotRef={photo} className="lf-photo--describe" />}
      <h3 className="lf-prompt">{prompt}</h3>

      <div style={{ display: "flex", flexDirection: "column", gap: "10px", marginTop: "16px" }}>
        {options.map((opt) => {
          const isSelected = selected === opt.id;
          const isAnsCorrect = submitted && opt.id === answer;
          const isWrong = submitted && isSelected && opt.id !== answer;

          let bg = "var(--lf-card)";
          let border = "1px solid var(--lf-border)";
          
          if (isSelected && !submitted) border = "1px solid var(--lf-accent)";
          if (isAnsCorrect) { bg = "var(--lf-ok-soft)"; border = "1px solid var(--lf-ok)"; }
          if (isWrong) { bg = "var(--lf-bad-soft)"; border = "1px solid var(--lf-bad)"; }

          return (
            <button
              key={opt.id}
              type="button"
              disabled={submitted}
              onClick={() => setSelected(opt.id)}
              style={{
                padding: "14px 16px", borderRadius: "10px", textAlign: "left",
                fontSize: "15px", color: "var(--lf-ink)", background: bg, border: border,
                cursor: submitted ? "default" : "pointer",
              }}
            >
              {opt.label}
            </button>
          );
        })}
      </div>

      {!submitted ? (
        <button className="lf-btn lf-btn--primary" style={{ marginTop: 16, width: "100%" }} onClick={handleSubmit} disabled={selected === null}>
          Проверить
        </button>
      ) : (
        <div className="lf-result" style={{ marginTop: 16 }}>
          <div className={`lf-banner ${isCorrect ? "lf-banner--ok" : "lf-banner--bad"}`}>
            {isCorrect ? "Верно!" : "Неверно."}
          </div>
          {feedbackText && (
            <p className="lf-explanation" style={{ marginTop: 12, borderLeftColor: isCorrect ? "var(--lf-ok)" : "var(--lf-error)" }}>
              {feedbackText}
            </p>
          )}
          <button className="lf-btn lf-btn--primary" style={{ width: "100%", marginTop: 12 }} onClick={() => onComplete({ passed: isCorrect })}>
            Дальше →
          </button>
        </div>
      )}
    </section>
  );
}