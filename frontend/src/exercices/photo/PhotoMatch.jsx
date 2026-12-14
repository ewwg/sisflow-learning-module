import React, { useState } from "react";
import { SlotPhoto } from "./photoSlotContext.jsx";
import QuizResult from "../QuizResult.jsx";

export default function PhotoMatch({ exercise, onComplete }) {
  const { id, prompt, pairs = [], explanation, wrong_explanation } = exercise || {};
  
  const [selectedLeft, setSelectedLeft] = useState(null);
  const [matches, setMatches] = useState({});
  const [submitted, setSubmitted] = useState(false);

  const [rightOrder, setRightOrder] = useState(() => {
    const arr = pairs.map((_, i) => i);
    for (let i = arr.length - 1; i > 0; i -= 1) {
      const j = Math.floor(Math.random() * (i + 1));
      [arr[i], arr[j]] = [arr[j], arr[i]];
    }
    return arr;
  });

  const handleLeftClick = (idx) => {
    if (submitted) return;
    setSelectedLeft(idx);
  };

  const handleRightClick = (rightOrigIdx) => {
    if (submitted || selectedLeft === null) return;
    setMatches(prev => ({ ...prev, [selectedLeft]: rightOrigIdx }));
    setSelectedLeft(null);
  };

  const handleRetry = () => {
    setSubmitted(false);
    setMatches({});
    setSelectedLeft(null);
    // Перемешиваем заново
    const arr = pairs.map((_, i) => i);
    for (let i = arr.length - 1; i > 0; i -= 1) {
      const j = Math.floor(Math.random() * (i + 1));
      [arr[i], arr[j]] = [arr[j], arr[i]];
    }
    setRightOrder(arr);
  };

  const handleSubmit = () => setSubmitted(true);

  const isAllMatched = Object.keys(matches).length === pairs.length;
  const isCorrect = isAllMatched && pairs.every((_, idx) => matches[idx] === idx);

  return (
    <section className="lf-describe" data-exercise-id={id}>
      <header className="lf-meta">
        <span className="lf-badge">F5 · Сопоставление</span>
      </header>

      <h3 className="lf-prompt">{prompt}</h3>

      <div style={{ display: "flex", gap: "16px", marginTop: "16px" }}>
        <div style={{ flex: 1, display: "flex", flexDirection: "column", gap: "10px" }}>
          {pairs.map((p, idx) => {
            const matchedRight = matches[idx];
            return (
              <div
                key={`l-${idx}`}
                onClick={() => handleLeftClick(idx)}
                style={{
                  border: selectedLeft === idx ? "2px solid var(--lf-accent)" : "2px solid transparent",
                  borderRadius: "10px", cursor: submitted ? "default" : "pointer",
                  opacity: matchedRight !== undefined || submitted ? 0.6 : 1,
                }}
              >
                <SlotPhoto slotRef={p.photo} className="lf-photo" style={{ maxHeight: "140px", objectFit: "cover" }} />
              </div>
            );
          })}
        </div>

        <div style={{ flex: 1, display: "flex", flexDirection: "column", gap: "10px" }}>
          {rightOrder.map((originalIdx) => {
            const isUsed = Object.values(matches).includes(originalIdx);
            return (
              <button
                key={`r-${originalIdx}`}
                type="button"
                onClick={() => handleRightClick(originalIdx)}
                disabled={submitted || isUsed}
                className="lf-btn"
                style={{ height: "100%", minHeight: "60px", opacity: isUsed ? 0.3 : 1, textAlign: "left", padding: "12px" }}
              >
                {pairs[originalIdx].label}
              </button>
            );
          })}
        </div>
      </div>

      {!submitted ? (
        <button className="lf-btn lf-btn--primary" style={{ marginTop: "24px", width: "100%" }} onClick={handleSubmit} disabled={!isAllMatched}>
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