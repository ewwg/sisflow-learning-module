import React, { useState } from "react";

export default function MultiSelect({ exercise, onComplete }) {
  const { id, prompt, options = [], answers = [], explanation, wrong_explanation } = exercise || {};
  const [selected, setSelected] = useState([]);
  const [submitted, setSubmitted] = useState(false);

  const toggle = (optId) => {
    if (submitted) return;
    setSelected(prev => 
      prev.includes(optId) ? prev.filter(i => i !== optId) : [...prev, optId]
    );
  };

  const handleSubmit = () => setSubmitted(true);
  
  // Проверяем, что выбраны все правильные и нет лишних
  const isCorrect = selected.length === answers.length && selected.every(id => answers.includes(id));
  const feedbackText = isCorrect ? explanation : (wrong_explanation || explanation);

  return (
    <section className="lf-describe" data-exercise-id={id}>
      <header className="lf-meta">
        <span className="lf-badge">Multi Select</span>
      </header>

      <h3 className="lf-prompt">{prompt}</h3>

      <div style={{ display: "flex", flexDirection: "column", gap: "10px", marginTop: "16px" }}>
        {options.map((opt) => {
          const isSelected = selected.includes(opt.id);
          const isAnsCorrect = submitted && answers.includes(opt.id);
          const isWrong = submitted && isSelected && !answers.includes(opt.id);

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
              onClick={() => toggle(opt.id)}
              style={{
                padding: "14px 16px", borderRadius: "10px", textAlign: "left",
                fontSize: "15px", color: "var(--lf-ink)", background: bg, border: border,
                cursor: submitted ? "default" : "pointer",
                display: "flex", alignItems: "center", gap: 10
              }}
            >
              <div style={{ 
                width: 18, height: 18, borderRadius: 4, border: "2px solid", 
                borderColor: isSelected ? "var(--lf-accent)" : "var(--lf-muted)",
                background: isSelected ? "var(--lf-accent)" : "transparent",
                display: "flex", alignItems: "center", justifyContent: "center"
              }}>
                {isSelected && <span style={{ color: "#fff", fontSize: 12 }}>✓</span>}
              </div>
              {opt.label}
            </button>
          );
        })}
      </div>

      {!submitted ? (
        <button className="lf-btn lf-btn--primary" style={{ marginTop: 16, width: "100%" }} onClick={handleSubmit} disabled={selected.length === 0}>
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