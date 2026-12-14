import React, { useState } from "react";
import { SlotPhoto } from "../photo/photoSlotContext.jsx";

export default function VisualMatch({ exercise, onComplete }) {
  const { id, prompt, pairs = [], explanation, wrong_explanation } = exercise || {};
  const [matches, setMatches] = useState({});
  const [selectedLeft, setSelectedLeft] = useState(null);
  const [submitted, setSubmitted] = useState(false);

  // Перемешиваем правую колонку один раз
  const [rightOrder] = useState(() => {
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

  const handleSubmit = () => setSubmitted(true);

  // Проверка: все ли пары соединены правильно (leftIdx должен совпадать с rightOrigIdx)
  const isAllMatched = Object.keys(matches).length === pairs.length;
  const isCorrect = isAllMatched && pairs.every((_, idx) => matches[idx] === idx);
  const feedbackText = isCorrect ? explanation : (wrong_explanation || explanation);

  return (
    <section className="lf-describe" data-exercise-id={id}>
      <header className="lf-meta">
        <span className="lf-badge">Visual Match</span>
      </header>

      <h3 className="lf-prompt">{prompt}</h3>

      <div style={{ display: "flex", gap: "16px", marginTop: "16px" }}>
        {/* Левая колонка (фото) */}
        <div style={{ flex: 1, display: "flex", flexDirection: "column", gap: "10px" }}>
          {pairs.map((p, idx) => {
            const isSelected = selectedLeft === idx;
            const matchedRight = matches[idx];
            
            return (
              <div
                key={`l-${idx}`}
                onClick={() => handleLeftClick(idx)}
                style={{
                  border: isSelected ? "2px solid var(--lf-accent)" : "2px solid transparent",
                  borderRadius: "10px",
                  cursor: submitted ? "default" : "pointer",
                  opacity: matchedRight !== undefined || submitted ? 0.6 : 1,
                  position: "relative"
                }}
              >
                <SlotPhoto slotRef={p.left?.photo?.slot} className="lf-photo" style={{ maxHeight: "140px", objectFit: "cover" }} />
                
                {matchedRight !== undefined && (
                  <div style={{
                    position: "absolute", top: 8, right: 8, 
                    background: (submitted && !isCorrect) ? "var(--lf-error)" : "var(--lf-ok)",
                    color: "#fff", borderRadius: "50%", width: 24, height: 24,
                    display: "flex", alignItems: "center", justifyContent: "center", fontSize: 14
                  }}>✓</div>
                )}
              </div>
            );
          })}
        </div>

        {/* Правая колонка (текст) */}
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
                style={{
                  height: "100%", minHeight: "60px",
                  opacity: isUsed ? 0.3 : 1,
                  borderColor: selectedLeft !== null ? "var(--lf-accent)" : undefined,
                  borderWidth: selectedLeft !== null ? "2px" : "1px",
                  fontSize: "14px", textAlign: "left", padding: "12px 16px"
                }}
              >
                {pairs[originalIdx].right?.label || pairs[originalIdx].right}
              </button>
            );
          })}
        </div>
      </div>

      {!submitted ? (
        <button
          type="button"
          className="lf-btn lf-btn--primary"
          style={{ marginTop: "24px", width: "100%" }}
          onClick={handleSubmit}
          disabled={!isAllMatched}
        >
          Проверить
        </button>
      ) : (
        <div className="lf-result" style={{ marginTop: "16px" }}>
          <div className={`lf-banner ${isCorrect ? "lf-banner--ok" : "lf-banner--bad"}`}>
            {isCorrect ? "Всё верно!" : "Есть ошибки в сопоставлении."}
          </div>
          {feedbackText && (
            <p className="lf-explanation" style={{ marginTop: 12, borderLeftColor: isCorrect ? "var(--lf-ok)" : "var(--lf-error)" }}>
              {feedbackText}
            </p>
          )}
          <button
            type="button"
            className="lf-btn lf-btn--primary"
            style={{ width: "100%", marginTop: "12px" }}
            onClick={() => onComplete({ passed: isCorrect })}
          >
            Дальше →
          </button>
        </div>
      )}
    </section>
  );
}