import React, { useState } from "react";
import { SlotPhoto } from "./photoSlotContext.jsx";
import QuizResult from "../QuizResult.jsx";

export default function PhotoFillBlank({ exercise, onComplete }) {
  const { id, prompt, answers = [], explanation, wrong_explanation, photo } = exercise || {};
  const [value, setValue] = useState("");
  const [submitted, setSubmitted] = useState(false);

  const handleSubmit = () => {
    if (!value.trim()) return;
    setSubmitted(true);
  };

  const handleRetry = () => {
    setSubmitted(false);
    setValue("");
  };

  const clean = value.trim().toLowerCase().replace(/ё/g, "е");
  const isCorrect = answers.some(ans => ans.toLowerCase().replace(/ё/g, "е") === clean);

  return (
    <section className="lf-describe" data-exercise-id={id}>
      <header className="lf-meta">
        <span className="lf-badge">F4 · Заполни пропуск</span>
      </header>

      <SlotPhoto slotRef={photo} className="lf-photo--describe" />
      <h3 className="lf-prompt">{prompt}</h3>

      <input
        type="text"
        className="lf-textarea"
        style={{ minHeight: "auto", padding: "12px", marginTop: 16 }}
        value={value}
        onChange={(e) => setValue(e.target.value)}
        disabled={submitted}
        placeholder="Впишите ответ..."
      />

      {!submitted ? (
        <button className="lf-btn lf-btn--primary" style={{ marginTop: 16, width: "100%" }} onClick={handleSubmit} disabled={!value.trim()}>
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