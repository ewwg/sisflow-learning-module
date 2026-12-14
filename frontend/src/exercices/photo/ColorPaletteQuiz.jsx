import React, { useState } from "react";
import { SlotPhoto } from "./photoSlotContext.jsx";

export default function ColorPaletteQuiz({ exercise, onComplete, onSelectionChange }) {
  const { id, prompt, photo, options = [], answer = [], explanation, wrong_explanation } = exercise || {};
  // behavior.show_labels: если false — подписи цветов НЕ рендерятся (чтобы не
  // служить подсказкой). Для скринридеров кнопка получает нейтральный
  // aria-label "Цвет N". По умолчанию true — обратная совместимость.
  const showLabels = exercise?.behavior?.show_labels !== false;
  const [selected, setSelected] = useState([]);
  const [submitted, setSubmitted] = useState(false);

  // Приводим options к единому виду, чтобы работало и со строками, и с объектами.
  // Внимание: при show_labels=false НЕ подставляем hex как label-фолбэк — иначе
  // движок сам превратит пустой label в "#FFC0CB", что и есть подсказка.
  const normalizedOptions = options.map((opt, index) => {
    if (typeof opt === "string") {
      return { id: index, hex: opt, label: showLabels ? opt : "" };
    }
    return {
      id: opt.id !== undefined ? opt.id : index,
      hex: opt.hex,
      label: showLabels ? (opt.label || opt.hex) : "",
    };
  });


  const toggle = (optId) => {
    if (submitted) return;
    const nextSelected = selected.includes(optId)
      ? selected.filter((item) => item !== optId)
      : [...selected, optId];
    setSelected(nextSelected);
    onSelectionChange?.(nextSelected);
  };

  const handleSubmit = () => setSubmitted(true);
  
  // Проверяем ответ. Если в answer лежат индексы (числа), тоже сработает
  const isCorrect = selected.length === answer.length && selected.every(id => answer.includes(id) || answer.includes(String(id)));
  const feedbackText = isCorrect ? explanation : (wrong_explanation || explanation);

  return (
    <section className="lf-describe" data-exercise-id={id}>
      <header className="lf-meta">
        <span className="lf-badge">Color Palette</span>
      </header>

      <h3 className="lf-prompt">{prompt}</h3>

      {photo && (
        <div style={{ marginTop: 20, borderRadius: 16, overflow: "hidden", border: "1px solid var(--lf-border)", maxHeight: 400 }}>
          <SlotPhoto slotRef={photo} className="lf-photo" style={{ width: "100%", height: 300, objectFit: "cover", objectPosition: "top" }} />
        </div>
      )}

      <div style={{ display: "grid", gridTemplateColumns: "repeat(auto-fill, minmax(100px, 1fr))", gap: 12, marginTop: 20 }}>
        {normalizedOptions.map((opt) => {
          const isSelected = selected.includes(opt.id);
          const isAnsCorrect = submitted && (answer.includes(opt.id) || answer.includes(String(opt.id)));
          const isWrong = submitted && isSelected && !(answer.includes(opt.id) || answer.includes(String(opt.id)));

          let border = "2px solid transparent";
          let ring = "none";
          
          if (isSelected && !submitted) border = "2px solid var(--lf-accent)";
          if (isAnsCorrect) { border = "2px solid var(--lf-ok)"; ring = "0 0 0 2px var(--lf-ok-soft)"; }
          if (isWrong) { border = "2px solid var(--lf-bad)"; ring = "0 0 0 2px var(--lf-bad-soft)"; }

          return (
            <button
              key={opt.id}
              type="button"
              disabled={submitted}
              onClick={() => toggle(opt.id)}
              aria-label={showLabels ? undefined : `Цвет ${opt.id + 1}`}
              style={{
                display: "flex", flexDirection: "column", alignItems: "center", gap: 8,
                padding: 12, background: "var(--lf-card)", borderRadius: 12,
                border: "1px solid var(--lf-border)", cursor: submitted ? "default" : "pointer",
                transition: "all 0.15s ease"
              }}
            >
              <div style={{
                width: 60, height: 60, borderRadius: "50%",
                backgroundColor: opt.hex || "#ccc",
                border: border,
                boxShadow: ring,
                transition: "all 0.15s ease"
              }} />
              {showLabels && (
                <span style={{ fontSize: 13, fontWeight: 500, color: "var(--lf-ink)" }}>
                  {opt.label}
                </span>
              )}
            </button>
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
            {isCorrect ? "Верно! Палитра собрана." : "Неверно. Выбраны неправильные цвета."}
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