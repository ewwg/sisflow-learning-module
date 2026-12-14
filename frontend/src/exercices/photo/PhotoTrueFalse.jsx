import React, { useState } from "react";
import { SlotPhoto } from "./photoSlotContext.jsx";
import QuizResult from "../QuizResult.jsx";

export default function PhotoTrueFalse({ exercise, onComplete }) {
  const { id, prompt, answer, explanation, wrong_explanation, photo } = exercise || {};
  const [selected, setSelected] = useState(null);
  const [submitted, setSubmitted] = useState(false);

  const handleSelect = (val) => {
    setSelected(val);
    setSubmitted(true);
  };

  const handleRetry = () => {
    setSubmitted(false);
    setSelected(null);
  };

  const isCorrect = selected === answer;

  return (
    <section className="lf-describe" data-exercise-id={id}>
      <header className="lf-meta">
        <span className="lf-badge">F3 · Верно / Неверно</span>
      </header>

      <SlotPhoto slotRef={photo} className="lf-photo--describe" />
      <h3 className="lf-prompt">{prompt}</h3>

      {!submitted && (
        <div style={{ display: "flex", gap: "12px", marginTop: "20px" }}>
          <button className="lf-btn lf-btn--primary" style={{ flex: 1, padding: "16px" }} onClick={() => handleSelect(true)}>
            Верно
          </button>
          <button className="lf-btn" style={{ flex: 1, padding: "16px" }} onClick={() => handleSelect(false)}>
            Неверно
          </button>
        </div>
      )}

      {submitted && (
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