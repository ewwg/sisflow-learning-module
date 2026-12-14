import React, { useState } from "react";
import { SlotPhoto } from "./photoSlotContext.jsx";

export default function CapsuleBuilderQuiz({ exercise, onComplete }) {
  const { id, prompt, options = [], answer = [], explanation, wrong_explanation } = exercise || {};
  const [selected, setSelected] = useState([]);
  const [submitted, setSubmitted] = useState(false);

  const toggle = (optId) => {
    if (submitted) return;
    setSelected(prev => 
      prev.includes(optId) ? prev.filter(i => i !== optId) : [...prev, optId]
    );
  };

  const handleSubmit = () => setSubmitted(true);
  const isCorrect = selected.length === answer.length && selected.every(id => answer.includes(id));
  const feedbackText = isCorrect ? explanation : (wrong_explanation || explanation);

  return (
    <section className="lf-describe" data-exercise-id={id}>
      <header className="lf-meta">
        <span className="lf-badge">Capsule Builder</span>
      </header>

      <h3 className="lf-prompt">{prompt}</h3>

      <div style={{ display: "grid", gridTemplateColumns: "repeat(auto-fill, minmax(160px, 1fr))", gap: 16, marginTop: 20 }}>
        {options.map(opt => {
          const isSelected = selected.includes(opt.id);
          return (
            <div 
              key={opt.id} 
              onClick={() => toggle(opt.id)}
              style={{ 
                cursor: submitted ? "default" : "pointer", 
                border: isSelected ? "3px solid var(--lf-accent)" : "1px solid var(--lf-border)",
                borderRadius: 12, overflow: "hidden",
                position: "relative"
              }}
            >
              <SlotPhoto slotRef={opt.photo?.slot} className="lf-photo" style={{ height: 200, objectFit: "cover" }} />
              {isSelected && (
                <div style={{ position: "absolute", top: 10, right: 10, background: "var(--lf-accent)", color: "#fff", borderRadius: "50%", width: 24, height: 24, display: "flex", alignItems: "center", justifyContent: "center" }}>✓</div>
              )}
              <div style={{ padding: 12, background: "var(--lf-card)", textAlign: "center", fontSize: 14 }}>
                {opt.label}
              </div>
            </div>
          );
        })}
      </div>

      {!submitted ? (
        <button className="lf-btn lf-btn--primary" style={{ marginTop: 24, width: "100%" }} onClick={handleSubmit} disabled={selected.length === 0}>
          Проверить
        </button>
      ) : (
        <div className="lf-result" style={{ marginTop: 24 }}>
          <div className={`lf-banner ${isCorrect ? "lf-banner--ok" : "lf-banner--bad"}`}>
            {isCorrect ? "Верно! Капсула собрана." : "Неверно. Набор вещей не подходит."}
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