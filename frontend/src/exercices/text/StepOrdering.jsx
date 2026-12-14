import React, { useState } from "react";
import QuizResult from "../QuizResult"; // <-- ПРАВИЛЬНЫЙ ПУТЬ

export default function StepOrdering({ exercise, onComplete }) {
  const { id, prompt, items = [], answer = [], explanation, wrong_explanation } = exercise || {};
  const correctOrder = answer.length > 0 ? answer : items.map(i => i.id);
  
  const [ordered, setOrdered] = useState(() => [...items]);
  const [submitted, setSubmitted] = useState(false);

  const move = (index, dir) => {
    if (submitted) return;
    if (index + dir < 0 || index + dir >= ordered.length) return;
    const newArr = [...ordered];
    [newArr[index], newArr[index + dir]] = [newArr[index + dir], newArr[index]];
    setOrdered(newArr);
  };

  const handleRetry = () => {
    setSubmitted(false);
    const arr = [...items];
    for (let i = arr.length - 1; i > 0; i -= 1) {
      const j = Math.floor(Math.random() * (i + 1));
      [arr[i], arr[j]] = [arr[j], arr[i]];
    }
    setOrdered(arr);
  };

  const handleSubmit = () => setSubmitted(true);
  const isCorrect = ordered.map(o => o.id).join(",") === correctOrder.join(",");

  return (
    <section className="lf-describe" data-exercise-id={id}>
      <header className="lf-meta">
        <span className="lf-badge">Step Ordering</span>
      </header>

      <h3 className="lf-prompt">{prompt}</h3>

      <div style={{ display: "flex", flexDirection: "column", gap: 10, marginTop: 20 }}>
        {ordered.map((item, idx) => (
          <div key={item.id} style={{ display: "flex", alignItems: "center", gap: 16, background: "var(--lf-card)", padding: 16, borderRadius: 12, border: "1px solid var(--lf-border)" }}>
            <strong style={{ fontSize: 20, color: "var(--lf-accent)" }}>{idx + 1}</strong>
            <div style={{ flex: 1 }}>{item.label}</div>
            <div style={{ display: "flex", flexDirection: "column", gap: 4 }}>
              <button className="lf-btn" style={{ padding: "2px 8px" }} onClick={() => move(idx, -1)} disabled={submitted}>▲</button>
              <button className="lf-btn" style={{ padding: "2px 8px" }} onClick={() => move(idx, 1)} disabled={submitted}>▼</button>
            </div>
          </div>
        ))}
      </div>

      {!submitted ? (
        <button className="lf-btn lf-btn--primary" style={{ marginTop: 24, width: "100%" }} onClick={handleSubmit}>
          Проверить
        </button>
      ) : (
        <QuizResult 
          isCorrect={isCorrect} 
          explanation={explanation} 
          wrong_explanation={wrong_explanation} 
          onRetry={handleRetry} 
          onComplete={onComplete} 
        />
      )}
    </section>
  );
}