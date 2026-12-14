import React, { useState } from "react";

/**
 * FillintheBlank.jsx — формат text/fill_blank.
 * Предложение с пропуском; учащийся вводит слово/фразу, проверка по списку
 * answers (с нормализацией: trim + lowercase + ё→е).
 *
 * Контракт exercise (registry.jsx sample):
 *   { id, prompt: "Сегодня я пошла ___ в магазин.", answers: ["одной", "одна"],
 *     hint?: "В какой форме — женский род?", explanation?: "Женский род: одна/одной.",
 *     placeholder?: "впишите ответ" }
 *
 * Прогресс: по зачёту вызывается onComplete({ id, passed, answer, attempts }).
 * Ретраи не ограничены.
 *
 * История: изначально файл случайно экспортировал function TestQuiz с хардкодным
 * Go-горутин-тестом (см. отдельный TestQuiz.jsx). Это переименование ломало
 * DevTools и stack traces, а контент был не по теме сисси-курса. Здесь —
 * настоящая реализация fill_blank под контент из registry/practice.
 */

export function normalizeRu(text) {
  return String(text || "")
    .toLowerCase()
    .replace(/ё/g, "е")
    .trim();
}

export default function FillintheBlank({ exercise = {}, onComplete, minChars = 1 }) {
  const {
    id = "fill-blank",
    prompt = "Заполните пропуск.",
    hint,
    answers = [],
    accepted_answers: alt = [],
    explanation,
    placeholder = "впишите ответ",
  } = exercise || {};

  const acceptable = Array.from(new Set([...answers, ...alt].map(normalizeRu).filter(Boolean)));

  const [value, setValue] = useState("");
  const [result, setResult] = useState(null); // { passed, given, attempt }
  const [attempt, setAttempt] = useState(0);
  const [showExpl, setShowExpl] = useState(false);
  const [done, setDone] = useState(false);

  const canSubmit = value.trim().length >= minChars;

  const onSubmit = () => {
    const given = normalizeRu(value);
    const passed = acceptable.length > 0 && acceptable.includes(given);
    const nextAttempt = attempt + 1;
    setAttempt(nextAttempt);
    setResult({ passed, given, attempt: nextAttempt });
    if (passed && !done) {
      setDone(true);
      if (typeof onComplete === "function") {
        onComplete({ id, passed: true, answer: value, attempts: nextAttempt });
      }
    }
  };

  const onRetry = () => {
    setResult(null);
    setValue("");
    setShowExpl(false);
  };

  return (
    <section className="lf-describe" data-format="fill_blank" data-exercise-id={id}>
      <header className="lf-meta">
        <span className="lf-badge">TEXT · Заполни пропуск</span>
        {exercise?.level ? <span className="lf-level">Уровень {exercise.level}</span> : null}
      </header>

      <h3 className="lf-prompt">{prompt}</h3>
      {hint ? <p className="lf-hint">{hint}</p> : null}

      <input
        type="text"
        className="lf-textarea"
        value={value}
        onChange={(e) => setValue(e.target.value)}
        disabled={Boolean(result)}
        placeholder={placeholder}
        aria-label="Ваш ответ"
        style={{ minHeight: "auto", padding: "10px 12px", fontFamily: "inherit" }}
      />

      <div className="lf-textarea-foot">
        {!result ? (
          <button type="button" className="lf-btn lf-btn--primary" onClick={onSubmit} disabled={!canSubmit}>
            Проверить
          </button>
        ) : (
          <button type="button" className="lf-btn" onClick={onRetry}>
            Попробовать ещё раз
          </button>
        )}
      </div>

      {result ? (
        <div className="lf-result">
          <div className={`lf-banner ${result.passed ? "lf-banner--ok" : "lf-banner--bad"}`}>
            {result.passed ? "Зачёт. Точно в цель." : "Не совсем. Подумай над формой слова."}
          </div>
          {explanation ? (
            <div className="lf-ref">
              <button type="button" className="lf-link" onClick={() => setShowExpl((s) => !s)}>
                {showExpl ? "Скрыть разбор" : "Показать разбор"}
              </button>
              {showExpl ? <p className="lf-explanation">{explanation}</p> : null}
            </div>
          ) : null}
        </div>
      ) : null}
    </section>
  );
}
