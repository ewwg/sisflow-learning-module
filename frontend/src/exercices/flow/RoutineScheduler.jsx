/**
 * RoutineScheduler.jsx — формат FLOW-H1 «Планировщик рутины» (routine_scheduler).
 * SISFLOW Learning Module V2 — Sprint 2 (P1).
 *
 * Назначение: cron-like расписание практик. Пользователь задаёт набор
 * рутинных заданий (день недели + время + ID модуля), модуль отмечает
 * выполнения, считает streak, показывает «следующее срабатывание» и
 * подсвечивает пропущенные. Уведомления через Notification API (если
 * разрешено) — мягкий пуш, не агрессивный.
 *
 * Без бэкенда: расписание и выполнения живут в localStorage. Когда
 * появится бэкенд, ключи переедут в API без изменения call-site'ов.
 *
 * Схема упражнения (standalone, content из registry.jsx → sample):
 * {
 *   id: 'routine-scheduler-demo',
 *   title: 'Планировщик рутины',
 *   instruction: 'Составь расписание практик и отмечай выполнения.',
 *   default_routines: [
 *     { id: 'r1', label: 'Аффирмации', module: '/flow/affirmations', days: [1,2,3,4,5], time: '08:30' },
 *     { id: 'r2', label: 'Трекер настроения', module: '/flow/mood', days: [0,1,2,3,4,5,6], time: '21:00' },
 *   ],
 * }
 *
 * Прогресс:
 *   persistKey — ключ localStorage: {
 *     routines: [{ id, label, module, days: [0..6], time: 'HH:MM' }],
 *     completions: { 'YYYY-MM-DD': { routine_id: ISO } },
 *     created_at, updated_at,
 *   }
 *   onComplete({ id, summary }) — после любого изменения состояния.
 *
 * Телеметрия: trackActivityEvent:
 *   routine_added, routine_removed, routine_completed, routine_missed_detected.
 *
 * days: 0=вс, 1=пн, ..., 6=сб (как Date.getDay()).
 */

import React, { useEffect, useMemo, useRef, useState } from "react";
import { trackActivityEvent } from "../../lib/telemetry";
import "./routineScheduler.css";

const DAYS_RU = ["Вс", "Пн", "Вт", "Ср", "Чт", "Пт", "Сб"];

function safeRead(persistKey) {
  try {
    const raw = window.localStorage.getItem(persistKey);
    if (!raw) return null;
    return JSON.parse(raw);
  } catch { return null; }
}
function safeWrite(persistKey, v) {
  try { window.localStorage.setItem(persistKey, JSON.stringify(v)); } catch { /* noop */ }
}

function todayKey(d = new Date()) {
  const y = d.getFullYear();
  const m = String(d.getMonth() + 1).padStart(2, "0");
  const day = String(d.getDate()).padStart(2, "0");
  return `${y}-${m}-${day}`;
}

function dateKey(d) {
  const y = d.getFullYear();
  const m = String(d.getMonth() + 1).padStart(2, "0");
  const day = String(d.getDate()).padStart(2, "0");
  return `${y}-${m}-${day}`;
}

function parseHHMM(s) {
  const m = /^(\d{1,2}):(\d{2})$/.exec(s || "");
  if (!m) return null;
  return { h: parseInt(m[1], 10), mm: parseInt(m[2], 10) };
}

// Следующее срабатывание рутины начиная с now
function nextOccurrence(routine, now = new Date()) {
  const t = parseHHMM(routine.time);
  if (!t) return null;
  for (let offset = 0; offset < 14; offset += 1) {
    const d = new Date(now);
    d.setDate(d.getDate() + offset);
    d.setHours(t.h, t.mm, 0, 0);
    if (d.getTime() < now.getTime()) continue;
    if (routine.days.includes(d.getDay())) return d;
  }
  return null;
}

// Пропущенные за последние N дней: рутина была запланирована, но не отмечена
function missedDays(routine, completions, daysBack = 7, now = new Date()) {
  const missed = [];
  for (let i = 1; i <= daysBack; i += 1) {
    const d = new Date(now);
    d.setDate(d.getDate() - i);
    if (!routine.days.includes(d.getDay())) continue;
    const key = dateKey(d);
    const done = completions[key] && completions[key][routine.id];
    if (!done) missed.push(key);
  }
  return missed;
}

// Streak: подряд идущие дни, в которые все запланированные на день рутины выполнены
function computeStreak(routines, completions, now = new Date()) {
  let streak = 0;
  let cursor = new Date(now);
  // позволяем начать «вчера», если сегодня ещё не завершено
  for (let back = 0; back < 90; back += 1) {
    const d = new Date(cursor);
    const planned = routines.filter((r) => r.days.includes(d.getDay()));
    if (planned.length === 0) {
      // день без планов — не прерывает streak, идём дальше
      cursor.setDate(cursor.getDate() - 1);
      continue;
    }
    const key = dateKey(d);
    const allDone = planned.every((r) => completions[key] && completions[key][r.id]);
    if (allDone) {
      streak += 1;
      cursor.setDate(cursor.getDate() - 1);
    } else {
      // первый незавершённый день обрывает
      if (back === 0) {
        // сегодня ещё не всё сделано — не обрывает, просто не плюсует
        cursor.setDate(cursor.getDate() - 1);
        continue;
      }
      break;
    }
  }
  return streak;
}

export default function RoutineScheduler({ exercise = {}, onComplete }) {
  const {
    id = "routine-scheduler-demo",
    title = "Планировщик рутины",
    instruction = "Составь расписание практик и отмечай выполнения.",
    default_routines: defaultRoutines = [],
  } = exercise;

  const persistKey = exercise.persistKey || `sisflow_routine_${id}`;
  const initial = useMemo(() => {
    const stored = safeRead(persistKey);
    if (stored && stored.routines) return stored;
    return {
      routines: (Array.isArray(defaultRoutines) && defaultRoutines.length > 0
        ? defaultRoutines
        : [
          { id: "r1", label: "Аффирмации", module: "/flow/affirmations", days: [1, 2, 3, 4, 5], time: "08:30" },
          { id: "r2", label: "Трекер настроения", module: "/flow/mood", days: [0, 1, 2, 3, 4, 5, 6], time: "21:00" },
        ]),
      completions: {},
      created_at: new Date().toISOString(),
      updated_at: new Date().toISOString(),
    };
  }, [persistKey, defaultRoutines]);

  const [routines, setRoutines] = useState(initial.routines);
  const [completions, setCompletions] = useState(initial.completions);
  const [now, setNow] = useState(new Date());
  const [showForm, setShowForm] = useState(false);
  const [draft, setDraft] = useState({
    label: "", module: "/flow/affirmations", time: "09:00", days: [1, 2, 3, 4, 5],
  });
  const [notifGranted, setNotifGranted] = useState(
    typeof Notification !== "undefined" && Notification.permission === "granted"
  );

  // тикер для пересчёта «следующее срабатывание»
  useEffect(() => {
    const t = setInterval(() => setNow(new Date()), 30000);
    return () => clearInterval(t);
  }, []);

  // персист при изменении
  useEffect(() => {
    const next = {
      routines, completions,
      created_at: initial.created_at,
      updated_at: new Date().toISOString(),
    };
    safeWrite(persistKey, next);
  }, [routines, completions, persistKey, initial.created_at]);

  // проверка срабатываний и уведомления
  const lastNotifiedRef = useRef({});
  useEffect(() => {
    if (!notifGranted) return;
    const todayK = todayKey(now);
    for (const r of routines) {
      const next = nextOccurrence(r, now);
      if (!next) continue;
      // если время наступило (±60 c) и сегодня ещё не выполнено и не уведомляли
      const diff = Math.abs(next.getTime() - now.getTime());
      const todayDone = completions[todayK] && completions[todayK][r.id];
      const notifKey = `${todayK}:${r.id}`;
      if (diff < 60000 && !todayDone && !lastNotifiedRef.current[notifKey]) {
        lastNotifiedRef.current[notifKey] = true;
        try {
          new Notification("SisFlow · " + r.label, {
            body: `Время практики: ${r.time}. Перейти: ${r.module}`,
            tag: notifKey,
          });
        } catch { /* noop */ }
        trackActivityEvent("routine_missed_detected", {
          exercise_id: id, routine_id: r.id, label: r.label, fired_at: todayK,
        });
      }
    }
  }, [now, routines, completions, notifGranted, id]);

  const requestNotif = async () => {
    if (typeof Notification === "undefined") return;
    const perm = await Notification.requestPermission();
    setNotifGranted(perm === "granted");
  };

  const toggleDay = (day) => {
    setDraft((d) => ({
      ...d,
      days: d.days.includes(day) ? d.days.filter((x) => x !== day) : [...d.days, day].sort(),
    }));
  };

  const addRoutine = () => {
    if (!draft.label.trim()) return;
    const newR = {
      id: `r${Date.now()}`,
      label: draft.label.trim(),
      module: draft.module || "/flow/affirmations",
      time: draft.time || "09:00",
      days: draft.days.length > 0 ? draft.days : [1, 2, 3, 4, 5],
    };
    setRoutines((prev) => [...prev, newR]);
    trackActivityEvent("routine_added", { exercise_id: id, routine_id: newR.id, label: newR.label });
    setDraft({ label: "", module: "/flow/affirmations", time: "09:00", days: [1, 2, 3, 4, 5] });
    setShowForm(false);
    if (typeof onComplete === "function") {
      onComplete({ id, summary: { action: "added", routine_id: newR.id, total: routines.length + 1 } });
    }
  };

  const removeRoutine = (rid) => {
    setRoutines((prev) => prev.filter((r) => r.id !== rid));
    trackActivityEvent("routine_removed", { exercise_id: id, routine_id: rid });
  };

  const markComplete = (rid) => {
    const key = todayKey(now);
    setCompletions((prev) => {
      const dayC = { ...(prev[key] || {}) };
      if (dayC[rid]) {
        delete dayC[rid]; // тоггл: повторный клик снимает отметку
      } else {
        dayC[rid] = new Date().toISOString();
      }
      return { ...prev, [key]: dayC };
    });
    trackActivityEvent("routine_completed", {
      exercise_id: id, routine_id: rid, date: key,
    });
  };

  const streak = useMemo(
    () => computeStreak(routines, completions, now),
    [routines, completions, now],
  );

  const todayK = todayKey(now);
  const todayRoutines = routines
    .filter((r) => r.days.includes(now.getDay()))
    .map((r) => {
      const next = nextOccurrence(r, now);
      return {
        ...r,
        next,
        completedToday: Boolean(completions[todayK] && completions[todayK][r.id]),
        missed: missedDays(r, completions, 3, now).length,
      };
    });

  const upcomingRoutines = routines
    .filter((r) => !r.days.includes(now.getDay()) ||
      (nextOccurrence(r, now) && nextOccurrence(r, now).getTime() > now.getTime() + 3600000))
    .map((r) => ({ ...r, next: nextOccurrence(r, now) }))
    .filter((r) => r.next)
    .sort((a, b) => a.next.getTime() - b.next.getTime())
    .slice(0, 5);

  return (
    <section className="routine-scheduler" data-exercise-id={id}>
      <header className="routine-scheduler__header">
        <div>
          <span className="routine-scheduler__eyebrow">SISFLOW · ROUTINE SCHEDULER</span>
          <h2>{title}</h2>
          <p>{instruction}</p>
        </div>
        <div className="routine-scheduler__stats">
          <span>Серия дней</span>
          <strong>{streak}</strong>
        </div>
      </header>

      {!notifGranted && typeof Notification !== "undefined" ? (
        <div className="routine-scheduler__notif">
          <span>Включи напоминания, чтобы получать мягкий пуш перед практикой.</span>
          <button type="button" className="routine-scheduler__button routine-scheduler__button--ghost" onClick={requestNotif}>
            Разрешить уведомления
          </button>
        </div>
      ) : null}

      {/* Сегодня */}
      <div className="routine-scheduler__panel">
        <div className="routine-scheduler__panel-head">
          <h3>Сегодня · {DAYS_RU[now.getDay()]} {now.getDate()}</h3>
          <button type="button" className="routine-scheduler__button" onClick={() => setShowForm((v) => !v)}>
            {showForm ? "Закрыть" : "+ Добавить рутину"}
          </button>
        </div>

        {todayRoutines.length === 0 ? (
          <p className="routine-scheduler__empty">На сегодня нет запланированных практик.</p>
        ) : (
          <ul className="routine-scheduler__list">
            {todayRoutines.map((r) => (
              <li
                key={r.id}
                className={"routine-scheduler__item" + (r.completedToday ? " is-done" : "")}
              >
                <button
                  type="button"
                  className={"routine-scheduler__check" + (r.completedToday ? " is-checked" : "")}
                  onClick={() => markComplete(r.id)}
                  aria-label="Отметить выполнение"
                >
                  {r.completedToday ? "✓" : ""}
                </button>
                <div className="routine-scheduler__item-body">
                  <div className="routine-scheduler__item-label">
                    {r.label}
                    {r.completedToday ? <span className="routine-scheduler__badge-done">выполнено</span> : null}
                  </div>
                  <div className="routine-scheduler__item-meta">
                    <span>{r.time}</span>
                    {r.next && !r.completedToday ? (
                      <span>· след. {r.next.toLocaleTimeString("ru-RU", { hour: "2-digit", minute: "2-digit" })}</span>
                    ) : null}
                    {r.missed > 0 ? (
                      <span className="routine-scheduler__badge-miss">· пропусков: {r.missed}</span>
                    ) : null}
                  </div>
                </div>
                <a className="routine-scheduler__link" href={r.module}>Перейти →</a>
                <button
                  type="button"
                  className="routine-scheduler__remove"
                  onClick={() => removeRoutine(r.id)}
                  aria-label="Удалить рутину"
                >
                  ×
                </button>
              </li>
            ))}
          </ul>
        )}
      </div>

      {/* Форма добавления */}
      {showForm ? (
        <div className="routine-scheduler__panel">
          <h3>Новая рутина</h3>
          <div className="routine-scheduler__form">
            <label className="routine-scheduler__field">
              <span>Название</span>
              <input
                type="text"
                value={draft.label}
                onChange={(e) => setDraft({ ...draft, label: e.target.value })}
                placeholder="Например: Зеркальный режим"
              />
            </label>
            <label className="routine-scheduler__field">
              <span>Время</span>
              <input
                type="time"
                value={draft.time}
                onChange={(e) => setDraft({ ...draft, time: e.target.value })}
              />
            </label>
            <label className="routine-scheduler__field routine-scheduler__field--full">
              <span>Дни недели</span>
              <div className="routine-scheduler__days">
                {DAYS_RU.map((d, i) => (
                  <button
                    key={i}
                    type="button"
                    className={"routine-scheduler__day" + (draft.days.includes(i) ? " is-on" : "")}
                    onClick={() => toggleDay(i)}
                  >
                    {d}
                  </button>
                ))}
              </div>
            </label>
            <label className="routine-scheduler__field routine-scheduler__field--full">
              <span>Модуль (путь)</span>
              <select
                value={draft.module}
                onChange={(e) => setDraft({ ...draft, module: e.target.value })}
              >
                <option value="/flow/affirmations">Аффирмации</option>
                <option value="/flow/quests">Дневные квесты</option>
                <option value="/flow/diary">Дневник рефлексии</option>
                <option value="/flow/mood">Трекер настроения</option>
                <option value="/flow/journal">Дневник</option>
                <option value="/flow/achievements">Достижения</option>
                <option value="/flow/audio">Вокальный тренажёр</option>
                <option value="/flow/mirror">Зеркальный режим</option>
                <option value="/flow/pose">Анализатор позы</option>
                <option value="/flow/coach">Coach-канал</option>
                <option value="/flow/hypnosis">Гипно-сессия</option>
              </select>
            </label>
            <div className="routine-scheduler__form-actions">
              <button type="button" className="routine-scheduler__button routine-scheduler__button--ghost" onClick={() => setShowForm(false)}>
                Отмена
              </button>
              <button type="button" className="routine-scheduler__button" onClick={addRoutine} disabled={!draft.label.trim()}>
                Сохранить рутину
              </button>
            </div>
          </div>
        </div>
      ) : null}

      {/* Ближайшие */}
      {upcomingRoutines.length > 0 ? (
        <div className="routine-scheduler__panel">
          <h3>Ближайшие срабатывания</h3>
          <ul className="routine-scheduler__upcoming">
            {upcomingRoutines.map((r) => (
              <li key={r.id}>
                <span className="routine-scheduler__upcoming-label">{r.label}</span>
                <span className="routine-scheduler__upcoming-date">
                  {r.next.toLocaleDateString("ru-RU", { weekday: "short", day: "numeric", month: "short" })} · {r.time}
                </span>
              </li>
            ))}
          </ul>
        </div>
      ) : null}
    </section>
  );
}
