/**
 * JournalComponent.jsx — формат FLOW-B1 «Структурированный дневник» (journal).
 * SISFLOW Learning Module V2 — Sprint 1 (P0).
 *
 * Назначение: интегрированный структурированный дневник с промптами, шкалами
 * и тегами. Не отдельное приложение, а часть flow — собирает длинные записи
 * рефлексии с возможностью листать прошлые.
 *
 * Отличие от ReflectionDiary: тот — ежедневный самоотчёт по 3 промптам,
 * перезаписывает сегодняшний. Journal — исторический: хранит массив записей,
 * поддерживает свободные теги и шкалу «насколько это важно» по каждому
 * промпту. Подходит для ситуаций, которые не привязаны к дню (разбор
 * конкретного события, длинная рефлексия).
 *
 * Схема упражнения (standalone, content из registry.jsx → sample):
 * {
 *   id: 'journal-demo',
 *   title: 'Структурированный дневник',
 *   instruction: 'Запиши событие и разбери его. Записи остаются у тебя.',
 *   min_words: 30,                 // мягкий порог на текст промпта
 *   importance_scale: 5,           // 1..5
 *   suggested_tags: ['тело','голос','общение','одежда','стыд','радость'],
 *   prompts: [{
 *     id: 'j01',
 *     text: 'Опиши событие, которое сегодня тебя зацепило.',
 *     placeholder: 'Что произошло, где, с кем, что ты сделала?',
 *   }, {
 *     id: 'j02',
 *     text: 'Что ты почувствовала в теле?',
 *     placeholder: 'Плечи, челюсть, дыхание, живот...',
 *   }],
 * }
 *
 * Прогресс:
 *   persistKey — ключ localStorage для массива записей;
 *   onComplete({ id, entry, total_entries }) — после сохранения.
 *
 * Телеметрия: trackActivityEvent:
 *   journal_started, journal_entry_saved (с meta: words, tags_count, importance).
 *   Тексты ответов НЕ уходят в телеметрию — только длины (как в ReflectionDiary).
 *
 * Приватность: всё в localStorage, наружу только мета.
 */

import React, { useMemo, useState } from "react";
import { trackActivityEvent } from "../../lib/telemetry";
import "./journalComponent.css";

const DEFAULT_PROMPTS = [
  {
    id: "j01",
    text: "Опиши событие, которое сегодня тебя зацепило.",
    placeholder: "Что произошло, где, с кем, что ты сделала?",
  },
  {
    id: "j02",
    text: "Что ты почувствовала в теле?",
    placeholder: "Плечи, челюсть, дыхание, живот...",
  },
];

const DEFAULT_TAGS = ["тело", "голос", "общение", "одежда", "стыд", "радость"];

function emptyAnswers(prompts) {
  return prompts.reduce((acc, p) => {
    acc[p.id] = "";
    return acc;
  }, {});
}

function safeReadEntries(persistKey) {
  try {
    const raw = window.localStorage.getItem(persistKey);
    if (!raw) return [];
    const parsed = JSON.parse(raw);
    return Array.isArray(parsed) ? parsed : [];
  } catch {
    return [];
  }
}

function safeWriteEntries(persistKey, entries) {
  try {
    window.localStorage.setItem(persistKey, JSON.stringify(entries));
  } catch { /* приватный режим — игнорируем */ }
}

function wordsCount(s) {
  const t = (s || "").trim();
  if (!t) return 0;
  return t.split(/\s+/u).length;
}

function fmtDate(iso) {
  try {
    const d = new Date(iso);
    return d.toLocaleString("ru-RU", {
      day: "2-digit",
      month: "2-digit",
      hour: "2-digit",
      minute: "2-digit",
    });
  } catch {
    return iso;
  }
}

export default function JournalComponent({ exercise = {}, onComplete }) {
  const {
    id = "journal-demo",
    title = "Структурированный дневник",
    instruction = "Запиши событие и разбери его. Записи остаются у тебя.",
    min_words: minWordsCfg = 30,
    importance_scale: importanceScaleCfg = 5,
    suggested_tags: suggestedTagsCfg = DEFAULT_TAGS,
    prompts: promptsCfg = DEFAULT_PROMPTS,
  } = exercise;

  const prompts = useMemo(
    () => (Array.isArray(promptsCfg) && promptsCfg.length > 0 ? promptsCfg : DEFAULT_PROMPTS),
    [promptsCfg],
  );
  const suggestedTags = useMemo(
    () => (Array.isArray(suggestedTagsCfg) ? suggestedTagsCfg : DEFAULT_TAGS),
    [suggestedTagsCfg],
  );
  const minWords = Math.max(0, Number(minWordsCfg) || 0);
  const importanceScale = Math.max(2, Math.min(7, Number(importanceScaleCfg) || 5));

  const persistKey = exercise.persistKey || `sisflow_journal_${id}`;
  const [entries, setEntries] = useState(() => safeReadEntries(persistKey));
  const [phase, setPhase] = useState("list"); // list | edit | saved
  const [answers, setAnswers] = useState(() => emptyAnswers(prompts));
  const [importance, setImportance] = useState(0);
  const [tags, setTags] = useState([]);
  const [customTag, setCustomTag] = useState("");
  const [viewIndex, setViewIndex] = useState(null);

  const sortedEntries = useMemo(
    () => [...entries].sort((a, b) => (a.saved_at < b.saved_at ? 1 : -1)),
    [entries],
  );

  const startNew = () => {
    setAnswers(emptyAnswers(prompts));
    setImportance(0);
    setTags([]);
    setCustomTag("");
    setPhase("edit");
    trackActivityEvent("journal_started", {
      exercise_id: id,
      prompts_count: prompts.length,
      total_entries_before: entries.length,
    });
  };

  const toggleTag = (t) => {
    setTags((prev) => (prev.includes(t) ? prev.filter((x) => x !== t) : [...prev, t]));
  };

  const addCustomTag = () => {
    const t = customTag.trim().toLowerCase();
    if (!t) return;
    if (!tags.includes(t)) setTags((prev) => [...prev, t]);
    setCustomTag("");
  };

  const totalWords = useMemo(
    () => prompts.reduce((sum, p) => sum + wordsCount(answers[p.id]), 0),
    [answers, prompts],
  );
  const allFilled = prompts.every((p) => (answers[p.id] || "").trim().length > 0);
  const meetsMin = totalWords >= minWords;
  const importanceSet = importance > 0;
  const canSave = allFilled && meetsMin && importanceSet;

  const save = () => {
    if (!canSave) return;
    const entry = {
      id: `j-${Date.now()}`,
      saved_at: new Date().toISOString(),
      importance,
      tags,
      answers: prompts.reduce((acc, p) => {
        acc[p.id] = answers[p.id].trim();
        return acc;
      }, {}),
      words_total: totalWords,
    };
    const next = [...entries, entry];
    setEntries(next);
    safeWriteEntries(persistKey, next);
    setPhase("saved");
    trackActivityEvent("journal_entry_saved", {
      exercise_id: id,
      prompts_count: prompts.length,
      words_total: totalWords,
      importance,
      tags_count: tags.length,
      total_entries: next.length,
    });
    if (typeof onComplete === "function") {
      onComplete({ id, entry, total_entries: next.length });
    }
  };

  // ── Фаза: список прошлых записей + кнопка «новая» ──────────────────────
  if (phase === "list") {
    return (
      <section className="journal" data-exercise-id={id}>
        <header className="journal__header">
          <div>
            <span className="journal__eyebrow">SISFLOW · JOURNAL</span>
            <h2>{title}</h2>
            <p>{instruction}</p>
          </div>
          <div className="journal__stats">
            <span>Записей</span>
            <strong>{entries.length}</strong>
          </div>
        </header>

        <div className="journal__panel">
          <button className="journal__button" onClick={startNew}>
            + Новая запись
          </button>
        </div>

        {sortedEntries.length === 0 ? (
          <p className="journal__hint">
            Пока нет записей. Новая запись начнётся с промптов, определённых в
            задании. Тексты хранятся только у тебя.
          </p>
        ) : (
          <ul className="journal__list">
            {sortedEntries.map((e, i) => (
              <li
                key={e.id}
                className="journal__list-item"
                onClick={() => { setViewIndex(i); setPhase("view"); }}
                role="button"
                tabIndex={0}
                onKeyDown={(ev) => {
                  if (ev.key === "Enter" || ev.key === " ") {
                    ev.preventDefault();
                    setViewIndex(i);
                    setPhase("view");
                  }
                }}
              >
                <div className="journal__list-meta">
                  <span>{fmtDate(e.saved_at)}</span>
                  <span className="journal__list-importance">
                    важность {e.importance}/{importanceScale}
                  </span>
                </div>
                <p className="journal__list-excerpt">
                  {(e.answers[prompts[0]?.id] || "").slice(0, 140)}
                  {(e.answers[prompts[0]?.id] || "").length > 140 ? "…" : ""}
                </p>
                {e.tags?.length ? (
                  <div className="journal__list-tags">
                    {e.tags.map((t) => (
                      <span key={t} className="journal__tag">#{t}</span>
                    ))}
                  </div>
                ) : null}
              </li>
            ))}
          </ul>
        )}
      </section>
    );
  }

  // ── Фаза: просмотр прошлой записи ──────────────────────────────────────
  if (phase === "view" && viewIndex !== null && sortedEntries[viewIndex]) {
    const e = sortedEntries[viewIndex];
    return (
      <section className="journal" data-exercise-id={id}>
        <header className="journal__header">
          <div>
            <span className="journal__eyebrow">SISFLOW · JOURNAL</span>
            <h2>{fmtDate(e.saved_at)}</h2>
          </div>
          <div className="journal__stats">
            <span>Важность</span>
            <strong>{e.importance}/{importanceScale}</strong>
          </div>
        </header>
        <div className="journal__panel">
          {prompts.map((p) => (
            <div key={p.id} className="journal__view-block">
              <p className="journal__kicker">{p.text}</p>
              <p className="journal__view-answer">{e.answers[p.id]}</p>
            </div>
          ))}
          {e.tags?.length ? (
            <div className="journal__view-tags">
              {e.tags.map((t) => (
                <span key={t} className="journal__tag">#{t}</span>
              ))}
            </div>
          ) : null}
          <div className="journal__row">
            <button
              type="button"
              className="journal__button journal__button--ghost"
              onClick={() => { setPhase("list"); setViewIndex(null); }}
            >
              ← К списку
            </button>
            <button className="journal__button" onClick={startNew}>
              + Новая запись
            </button>
          </div>
        </div>
      </section>
    );
  }

  // ── Фаза: сохранение подтверждено ──────────────────────────────────────
  if (phase === "saved") {
    return (
      <section className="journal" data-exercise-id={id}>
        <header className="journal__header">
          <div>
            <span className="journal__eyebrow">SISFLOW · JOURNAL</span>
            <h2>{title}</h2>
          </div>
          <div className="journal__stats">
            <span>Всего записей</span>
            <strong>{entries.length}</strong>
          </div>
        </header>
        <div className="journal__panel">
          <p className="journal__kicker">Записано</p>
          <h3>Слов: {totalWords} · важность {importance}/{importanceScale}</h3>
          {tags.length ? (
            <div className="journal__view-tags">
              {tags.map((t) => (
                <span key={t} className="journal__tag">#{t}</span>
              ))}
            </div>
          ) : null}
          <p className="journal__hint">
            Запись остаётся только у тебя. Регулярная рефлексия помогает
            замечать паттерны, которые RegressionDetector позже использует для
            анализа откатов.
          </p>
          <div className="journal__row">
            <button
              type="button"
              className="journal__button journal__button--ghost"
              onClick={() => setPhase("list")}
            >
              К списку записей
            </button>
            <button className="journal__button" onClick={startNew}>
              + Ещё одна запись
            </button>
          </div>
        </div>
      </section>
    );
  }

  // ── Фаза: редактирование (edit) ────────────────────────────────────────
  const wordsForPrompt = (p) => wordsCount(answers[p.id]);
  const promptMeetsMin = (p) => !minWords || wordsForPrompt(p) >= Math.ceil(minWords / prompts.length);
  return (
    <section className="journal" data-exercise-id={id}>
      <header className="journal__header">
        <div>
          <span className="journal__eyebrow">SISFLOW · JOURNAL</span>
          <h2>{title}</h2>
          <p>{instruction}</p>
        </div>
        <div className="journal__stats">
          <span>Слов всего</span>
          <strong>{totalWords}{minWords ? `/${minWords}` : ""}</strong>
        </div>
      </header>

      <div className="journal__panel">
        {prompts.map((p) => (
          <div key={p.id} className="journal__prompt-block">
            <p className="journal__kicker">{p.text}</p>
            <textarea
              className="journal__textarea"
              placeholder={p.placeholder || ""}
              value={answers[p.id]}
              onChange={(ev) =>
                setAnswers((prev) => ({ ...prev, [p.id]: ev.target.value }))
              }
              rows={5}
            />
            <div className="journal__prompt-meta">
              <span>{wordsForPrompt(p)} слов</span>
              {minWords && !promptMeetsMin(p) ? (
                <span className="journal__warn">
                  нужно ещё {Math.ceil(minWords / prompts.length) - wordsForPrompt(p)}
                </span>
              ) : null}
            </div>
          </div>
        ))}

        {/* Шкала важности */}
        <div className="journal__prompt-block">
          <p className="journal__kicker">Насколько это важно для тебя?</p>
          <div className="journal__scale">
            {Array.from({ length: importanceScale }, (_, i) => i + 1).map((v) => (
              <button
                key={v}
                type="button"
                className={"journal__scale-btn" + (importance === v ? " is-active" : "")}
                onClick={() => setImportance(v)}
              >
                {v}
              </button>
            ))}
          </div>
        </div>

        {/* Теги */}
        <div className="journal__prompt-block">
          <p className="journal__kicker">Теги</p>
          <div className="journal__tags">
            {suggestedTags.map((t) => (
              <button
                key={t}
                type="button"
                className={"journal__tag" + (tags.includes(t) ? " is-active" : "")}
                onClick={() => toggleTag(t)}
              >
                #{t}
              </button>
            ))}
            {tags.filter((t) => !suggestedTags.includes(t)).map((t) => (
              <button
                key={t}
                type="button"
                className="journal__tag is-active"
                onClick={() => toggleTag(t)}
              >
                #{t}
              </button>
            ))}
          </div>
          <div className="journal__tag-input">
            <input
              type="text"
              className="journal__input"
              placeholder="свой тег..."
              value={customTag}
              onChange={(ev) => setCustomTag(ev.target.value)}
              onKeyDown={(ev) => { if (ev.key === "Enter") { ev.preventDefault(); addCustomTag(); } }}
            />
            <button type="button" className="journal__button journal__button--ghost" onClick={addCustomTag}>
              Добавить
            </button>
          </div>
        </div>

        <div className="journal__row">
          <button
            type="button"
            className="journal__button journal__button--ghost"
            onClick={() => setPhase("list")}
          >
            ← Отмена
          </button>
          <button
            type="button"
            className="journal__button"
            disabled={!canSave}
            onClick={save}
          >
            Сохранить запись
          </button>
        </div>
        {!allFilled ? <p className="journal__warn">Заполни все промпты.</p> : null}
        {allFilled && !meetsMin ? (
          <p className="journal__warn">
            Минимум {minWords} слов всего, сейчас {totalWords}.
          </p>
        ) : null}
        {allFilled && meetsMin && !importanceSet ? (
          <p className="journal__warn">Отметь важность по шкале.</p>
        ) : null}
      </div>
    </section>
  );
}
