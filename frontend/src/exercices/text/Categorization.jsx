import React, { useState } from "react";
import QuizResult from "../QuizResult";

export default function Categorization({ exercise, onComplete }) {
  const { id, prompt, categories = [], items = [], explanation, wrong_explanation } = exercise || {};
  const [assigned, setAssigned] = useState({});
  const [selectedItem, setSelectedItem] = useState(null);
  const [submitted, setSubmitted] = useState(false);

  const handleSelectItem = (itemId) => {
    if (submitted) return;
    setSelectedItem(itemId);
  };
  
  const handleAssign = (catName) => {
    if (!selectedItem || submitted) return;
    setAssigned(prev => ({ ...prev, [selectedItem]: catName }));
    setSelectedItem(null);
  };

  const handleRetry = () => {
    setSubmitted(false);
    setAssigned({});
    setSelectedItem(null);
  };

  const handleSubmit = () => setSubmitted(true);
  const isAllDone = items.length > 0 && Object.keys(assigned).length === items.length;
  const isCorrect = isAllDone && items.every(item => assigned[item.id] === item.cat);

  return (
    <section className="lf-describe" data-exercise-id={id}>
      <header className="lf-meta">
        <span className="lf-badge">Categorization</span>
      </header>
      
      <h3 className="lf-prompt">{prompt}</h3>

      <div style={{ display: "grid", gridTemplateColumns: "1fr 1fr", gap: 20, marginTop: 20 }}>
        <div>
          <h4 style={{ fontSize: 14, color: "var(--sub)", marginBottom: 10 }}>Элементы:</h4>
          <div style={{ display: "flex", flexDirection: "column", gap: 8 }}>
            {items.map(item => (
              <button
                key={item.id}
                onClick={() => handleSelectItem(item.id)}
                className={`lf-btn ${assigned[item.id] ? 'lf-btn--ghost' : ''}`}
                style={{ textAlign: "left", border: selectedItem === item.id ? "2px solid var(--lf-accent)" : undefined, opacity: assigned[item.id] ? 0.5 : 1 }}
                disabled={!!assigned[item.id] || submitted}
              >
                {item.label} {assigned[item.id] && `→ ${assigned[item.id]}`}
              </button>
            ))}
          </div>
        </div>

        <div>
          <h4 style={{ fontSize: 14, color: "var(--sub)", marginBottom: 10 }}>Категории:</h4>
          <div style={{ display: "flex", flexDirection: "column", gap: 8 }}>
            {categories.map(cat => (
              <button
                key={cat}
                onClick={() => handleAssign(cat)}
                className="lf-btn lf-btn--primary"
                style={{ height: 50 }}
                disabled={!selectedItem || submitted}
              >
                {cat}
              </button>
            ))}
          </div>
        </div>
      </div>

      {!submitted ? (
        <button className="lf-btn lf-btn--primary" style={{ marginTop: 24, width: "100%" }} onClick={handleSubmit} disabled={!isAllDone}>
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