import React, { useState } from "react";
import { SlotPhoto } from "./photoSlotContext.jsx";

export default function SwipeReviewQuiz({ exercise, onComplete }) {
  const { id, prompt, items = [], explanation, wrong_explanation } = exercise || {};
  const [index, setIndex] = useState(0);
  const [finished, setFinished] = useState(false);
  
  const [correctCount, setCorrectCount] = useState(0);
  const [userChoices, setUserChoices] = useState([]);

  const handleSwipe = (isLike) => {
    const item = items[index];
    const isCorrect = (item.correct === true && isLike) || (item.correct === false && !isLike);
    
    if (isCorrect) setCorrectCount((prev) => prev + 1);
    setUserChoices((prev) => [...prev, { ...item, userSaid: isLike, wasCorrect: isCorrect }]);

    if (index < items.length - 1) {
      setIndex(index + 1);
    } else {
      setFinished(true);
    }
  };

  if (items.length === 0) {
    return <div style={{ padding: 20, color: "var(--sub)" }}>Нет карточек для свайпа (проверьте JSON).</div>;
  }

  if (finished) {
    const passed = correctCount === items.length;
    const finalText = passed ? explanation : (wrong_explanation || explanation);
    
    return (
      <section className="lf-describe" data-exercise-id={id}>
        <header className="lf-meta">
          <span className="lf-badge">Swipe Review · Результат</span>
        </header>
        
        <div style={{ textAlign: "center", padding: "30px 0" }}>
          <h2 style={{ fontSize: 28, marginBottom: 16, color: passed ? "var(--lf-ok)" : "var(--lf-ink)" }}>
            {passed ? "Идеально! Ты справилась." : "Оценка завершена"}
          </h2>
          
          <p style={{ fontSize: 18, marginBottom: 24 }}>
            Правильных решений: <strong>{correctCount}</strong> из {items.length}
          </p>

          {finalText && (
            <div style={{ 
              textAlign: "left", background: passed ? "var(--lf-accent-soft)" : "var(--lf-bad-soft)", 
              borderLeft: `4px solid ${passed ? "var(--lf-accent)" : "var(--lf-bad)"}`,
              borderRadius: 8, padding: 16, marginBottom: 32, fontSize: 15, lineHeight: 1.5
            }}>
              {finalText}
            </div>
          )}

          <div style={{ textAlign: "left", background: "var(--lf-card)", borderRadius: 12, padding: 16, marginBottom: 32, border: "1px solid var(--lf-border)" }}>
            {userChoices.map((c, i) => (
              <div key={i} style={{ display: "flex", justifyContent: "space-between", padding: "10px 0", borderBottom: i < userChoices.length - 1 ? "1px solid var(--lf-border)" : "none" }}>
                <span>{c.label}</span>
                <span style={{ color: c.wasCorrect ? "var(--lf-ok)" : "var(--lf-error)", fontWeight: 600 }}>
                  {c.wasCorrect ? "✓ Верно" : "✕ Ошибка"}
                </span>
              </div>
            ))}
          </div>

          <button className="lf-btn lf-btn--primary" onClick={() => onComplete({ passed })} style={{ padding: "16px 32px", fontSize: 16, width: "100%" }}>
            Вернуться к упражнениям →
          </button>
        </div>
      </section>
    );
  }

  const item = items[index];
  const slotRef = item.slot || item.photo?.slot;

  return (
    <section className="lf-describe" data-exercise-id={id}>
      <header className="lf-meta">
        <span className="lf-badge">Swipe Review</span>
        <span className="lf-level">{index + 1} из {items.length}</span>
      </header>

      {prompt && <h3 className="lf-prompt">{prompt}</h3>}

      <div style={{ marginTop: 20, borderRadius: 16, overflow: "hidden", background: "var(--lf-card)", border: "1px solid var(--lf-border)" }}>
        {slotRef ? (
          <SlotPhoto slotRef={slotRef} className="lf-photo" style={{ width: "100%", maxHeight: 400, objectFit: "cover" }} />
        ) : (
          <div style={{ padding: 40, textAlign: "center", color: "var(--lf-error)" }}>Слот не указан в JSON</div>
        )}
        <div style={{ padding: 20, textAlign: "center" }}>
          <h4 style={{ fontSize: 20, margin: 0 }}>{item.label}</h4>
        </div>
      </div>

      <div style={{ display: "flex", gap: 16, marginTop: 24 }}>
        <button className="lf-btn" style={{ flex: 1, border: "1px solid var(--lf-error)", color: "var(--lf-error)" }} onClick={() => handleSwipe(false)}>
          ✕ Не подходит
        </button>
        <button className="lf-btn lf-btn--primary" style={{ flex: 1 }} onClick={() => handleSwipe(true)}>
          ✓ Подходит
        </button>
      </div>
    </section>
  );
}