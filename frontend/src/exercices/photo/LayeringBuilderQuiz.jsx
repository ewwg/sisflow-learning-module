import React, { useState } from "react";
import { SlotPhoto } from "./photoSlotContext.jsx";

export default function LayeringBuilderQuiz({ exercise, onComplete }) {
  const { id, prompt, base, layers = [], answer = [], explanation, wrong_explanation } = exercise || {};
  const [ordered, setOrdered] = useState([...layers]);
  const [submitted, setSubmitted] = useState(false);

  const move = (index, dir) => {
    if (submitted) return;
    if (index + dir < 0 || index + dir >= ordered.length) return;
    const newArr = [...ordered];
    [newArr[index], newArr[index + dir]] = [newArr[index + dir], newArr[index]];
    setOrdered(newArr);
  };

  const handleSubmit = () => setSubmitted(true);
  const isCorrect = ordered.map(o => o.id).join(",") === answer.join(",");
  const feedbackText = isCorrect ? explanation : (wrong_explanation || explanation);

  return (
    <section className="lf-describe" data-exercise-id={id}>
      <header className="lf-meta">
        <span className="lf-badge">Layering</span>
      </header>

      <h3 className="lf-prompt">{prompt}</h3>

      {base && (
        <div style={{ marginBottom: 20 }}>
          <p style={{ fontSize: 13, color: "var(--sub)", marginBottom: 8 }}>Базовый слой:</p>
          <div style={{ width: 200 }}>
            <SlotPhoto slotRef={base.photo?.slot} className="lf-photo" style={{ height: 150, objectFit: "cover", borderRadius: 8 }} />
            <div style={{ textAlign: "center", fontSize: 12, marginTop: 4 }}>{base.label}</div>
          </div>
        </div>
      )}

      <p style={{ fontSize: 13, color: "var(--sub)", marginBottom: 8 }}>Расположите слои по порядку (от короткого к длинному):</p>
      
      <div style={{ display: "flex", flexDirection: "column", gap: 10 }}>
        {ordered.map((layer, idx) => (
          <div key={layer.id} style={{ display: "flex", alignItems: "center", gap: 16, background: "var(--lf-card)", padding: 12, borderRadius: 12, border: "1px solid var(--lf-border)" }}>
            <strong style={{ fontSize: 20, color: "var(--lf-accent)" }}>{idx + 1}</strong>
            <div style={{ width: 60, height: 60, borderRadius: 8, overflow: "hidden" }}>
               <SlotPhoto slotRef={layer.photo?.slot} className="lf-photo" style={{ height: "100%", objectFit: "cover" }} />
            </div>
            <div style={{ flex: 1, fontSize: 14 }}>{layer.label}</div>
            <div style={{ display: "flex", flexDirection: "column", gap: 4 }}>
              <button className="lf-btn" style={{ padding: "2px 8px" }} onClick={() => move(idx, -1)} disabled={submitted}>▲</button>
              <button className="lf-btn" style={{ padding: "2px 8px" }} onClick={() => move(idx, 1)} disabled={submitted}>▼</button>
            </div>
          </div>
        ))}
      </div>

      {!submitted ? (
        <button className="lf-btn lf-btn--primary" style={{ marginTop: 24, width: "100%" }} onClick={handleSubmit}>
          Проверить порядок
        </button>
      ) : (
        <div className="lf-result" style={{ marginTop: 24 }}>
          <div className={`lf-banner ${isCorrect ? "lf-banner--ok" : "lf-banner--bad"}`}>
            {isCorrect ? "Верно! Иерархия длин соблюдена." : "Неверно. Слои расположены неправильно."}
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