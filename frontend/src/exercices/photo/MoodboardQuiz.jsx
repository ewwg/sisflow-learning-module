import React, { useState } from "react";
import { SlotPhoto } from "./photoSlotContext.jsx";

export default function MoodboardQuiz({ exercise, onComplete }) {
  const { id, prompt, cards = [], explanation, wrong_explanation } = exercise || {};
  const [selected, setSelected] = useState([]);
  const [submitted, setSubmitted] = useState(false);

  const toggle = (cardId) => {
    if (submitted) return;
    setSelected(prev => 
      prev.includes(cardId) ? prev.filter(i => i !== cardId) : [...prev, cardId]
    );
  };

  const handleSubmit = () => setSubmitted(true);
  
  const correctIds = cards.filter(c => c.correct).map(c => c.id);
  const isCorrect = selected.length === correctIds.length && selected.every(id => correctIds.includes(id));
  const feedbackText = isCorrect ? explanation : (wrong_explanation || explanation);

  return (
    <section className="lf-describe" data-exercise-id={id}>
      <header className="lf-meta">
        <span className="lf-badge">Moodboard</span>
      </header>

      <h3 className="lf-prompt">{prompt}</h3>

      <div style={{ display: "grid", gridTemplateColumns: "repeat(auto-fill, minmax(200px, 1fr))", gap: 16, marginTop: 20 }}>
        {cards.map(card => {
          const isSelected = selected.includes(card.id);
          const slotRef = card.photo?.slot || card.slot;

          return (
            <div 
              key={card.id} 
              onClick={() => toggle(card.id)}
              style={{ 
                cursor: submitted ? "default" : "pointer", 
                border: isSelected ? "3px solid var(--lf-accent)" : "1px solid var(--lf-border)",
                borderRadius: 12, overflow: "hidden",
                position: "relative",
                opacity: submitted && !isSelected && card.correct ? 0.5 : 1
              }}
            >
              {slotRef ? (
                <SlotPhoto slotRef={slotRef} className="lf-photo" style={{ height: 200, objectFit: "cover" }} />
              ) : (
                <div style={{ height: 200, background: "var(--lf-soft)", display: "flex", alignItems: "center", justifyContent: "center" }}>Нет фото</div>
              )}
              
              {isSelected && (
                <div style={{ position: "absolute", top: 10, right: 10, background: "var(--lf-accent)", color: "#fff", borderRadius: "50%", width: 24, height: 24, display: "flex", alignItems: "center", justifyContent: "center" }}>✓</div>
              )}
              <div style={{ padding: 12, background: "var(--lf-card)", fontSize: 14 }}>
                <div style={{ fontWeight: 600 }}>{card.label}</div>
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
            {isCorrect ? "Верно! Мудборд собран." : "Неверно. Выбраны не все нужные или лишние элементы."}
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