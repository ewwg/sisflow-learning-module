import React, { useState } from "react";
import { SlotPhoto } from "./photoSlotContext.jsx";

export default function TrendCompareQuiz({ exercise, onComplete }) {
  const { id, prompt, pairs = [], explanation, wrong_explanation } = exercise || {};
  const [answers, setAnswers] = useState({});
  const [submitted, setSubmitted] = useState(false);

  const handleSelect = (pairIndex, side) => {
    if (submitted) return;
    setAnswers(prev => ({ ...prev, [pairIndex]: side }));
  };

  const handleSubmit = () => setSubmitted(true);
  const isAllAnswered = Object.keys(answers).length === pairs.length;
  const isCorrect = pairs.every((p, i) => answers[i] === p.answer);
  const feedbackText = isCorrect ? explanation : (wrong_explanation || explanation);

  return (
    <section className="lf-describe" data-exercise-id={id}>
      <header className="lf-meta">
        <span className="lf-badge">Trend Compare</span>
      </header>

      <h3 className="lf-prompt">{prompt}</h3>

      <div style={{ display: "flex", flexDirection: "column", gap: 24, marginTop: 20 }}>
        {pairs.map((pair, idx) => {
          const currentAnswer = answers[idx];
          return (
            <div key={idx} style={{ background: "var(--lf-card)", padding: 16, borderRadius: 12, border: "1px solid var(--lf-border)" }}>
              <div style={{ display: "flex", gap: 16 }}>
                <div 
                  onClick={() => handleSelect(idx, "left")}
                  style={{ flex: 1, cursor: submitted ? "default" : "pointer", border: currentAnswer === "left" ? "3px solid var(--lf-accent)" : "3px solid transparent", borderRadius: 8, overflow: "hidden" }}
                >
                  <SlotPhoto slotRef={pair.left?.photo?.slot} className="lf-photo" style={{ height: 180, objectFit: "cover" }} />
                  <div style={{ padding: 8, textAlign: "center", background: "var(--lf-card-2)", fontSize: 14 }}>{pair.left?.label}</div>
                </div>

                <div 
                  onClick={() => handleSelect(idx, "right")}
                  style={{ flex: 1, cursor: submitted ? "default" : "pointer", border: currentAnswer === "right" ? "3px solid var(--lf-accent)" : "3px solid transparent", borderRadius: 8, overflow: "hidden" }}
                >
                  <SlotPhoto slotRef={pair.right?.photo?.slot} className="lf-photo" style={{ height: 180, objectFit: "cover" }} />
                  <div style={{ padding: 8, textAlign: "center", background: "var(--lf-card-2)", fontSize: 14 }}>{pair.right?.label}</div>
                </div>
              </div>

              {submitted && (
                <div style={{ marginTop: 12, fontSize: 13, color: currentAnswer === pair.answer ? "var(--lf-ok)" : "var(--lf-error)" }}>
                  {currentAnswer === pair.answer ? "✓ Верно." : `✕ Ошибка. Правильный ответ: ${pair.answer === "left" ? pair.left.label : pair.right.label}.`}
                  <span style={{ color: "var(--lf-muted)", marginLeft: 6 }}>{pair.note}</span>
                </div>
              )}
            </div>
          );
        })}
      </div>

      {!submitted ? (
        <button className="lf-btn lf-btn--primary" style={{ marginTop: 24, width: "100%" }} onClick={handleSubmit} disabled={!isAllAnswered}>
          Проверить
        </button>
      ) : (
        <div className="lf-result" style={{ marginTop: 24 }}>
          <div className={`lf-banner ${isCorrect ? "lf-banner--ok" : "lf-banner--bad"}`}>
            {isCorrect ? "Верно!" : "Есть ошибки."}
          </div>
          {feedbackText && (
            <p className="lf-explanation" style={{ marginTop: 12, borderLeftColor: isCorrect ? "var(--lf-ok)" : "var(--lf-error)" }}>
              {feedbackText}
            </p>
          )}
          <button className="lf-btn lf-btn--primary" style={{ width: "100%", marginTop: 16 }} onClick={() => onComplete({ passed: isCorrect })}>
            Дальше →
          </button>
        </div>
      )}
    </section>
  );
}