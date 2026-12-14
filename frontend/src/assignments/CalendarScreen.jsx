import "./assignments.css";
import React, { useCallback, useMemo, useState } from "react";
import { apiFetch } from "../lib/api";
import { useFetch } from "../lib/useFetch";

const pad = value => String(value).padStart(2, "0");
const dayKey = date => `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())}`;
const localDate = value => {
 const date = new Date(value);
 return Number.isNaN(date.getTime()) ? null : date;
};
const monthTitle = date => date.toLocaleDateString("ru-RU", { year: "numeric", month: "long" });
const timeLabel = date => date.toLocaleTimeString("ru-RU", { hour: "2-digit", minute: "2-digit" });
const durationLabel = minutes => {
 const value = Number(minutes) || 0;
 const hours = Math.floor(value / 60);
 const rest = value % 60;
 return [hours ? `${hours} ч` : "", rest ? `${rest} мин` : ""].filter(Boolean).join(" ") || "менее минуты";
};

export default function CalendarScreen() {
 const [month, setMonth] = useState(() => new Date(new Date().getFullYear(), new Date().getMonth(), 1));
 const [selectedDay, setSelectedDay] = useState(() => dayKey(new Date()));
 const load = useCallback(signal => apiFetch("/api/v1/governance/assignments", { signal }), []);
 const { data, loading, error, refetch } = useFetch(load, { initialData: { assignments: [] } });

 const entries = useMemo(() => {
  const all = [];
  for (const assignment of data?.assignments || []) {
   for (const slot of assignment.schedule_slots || []) {
    if (!slot.cancelled_at) {
     const when = localDate(slot.starts_at);
     if (when) all.push({ key: slot.id, assignmentId: assignment.id, when, title: assignment.title, kind: "Занятие", detail: `${durationLabel(slot.duration_minutes)} · ${slot.schedule_mode === "fixed" ? "фиксированное" : "рекомендуемое"}`, status: assignment.status, type: "slot" });
    }
   }
   if (assignment.deadline_at) {
    const when = localDate(assignment.deadline_at);
    if (when) all.push({ key: `deadline-${assignment.id}`, assignmentId: assignment.id, when, title: assignment.title, kind: "Крайний срок", detail: "Завершить назначение до этого времени", status: assignment.status, type: "deadline" });
   }
  }
  return all.sort((a, b) => a.when - b.when);
 }, [data]);

 const byDay = useMemo(() => {
  const grouped = new Map();
  for (const entry of entries) {
   const key = dayKey(entry.when);
   if (!grouped.has(key)) grouped.set(key, []);
   grouped.get(key).push(entry);
  }
  return grouped;
 }, [entries]);

 const calendarDays = useMemo(() => {
  const first = new Date(month.getFullYear(), month.getMonth(), 1);
  const offset = (first.getDay() + 6) % 7;
  const start = new Date(first);
  start.setDate(first.getDate() - offset);
  return Array.from({ length: 42 }, (_, index) => {
   const date = new Date(start);
   date.setDate(start.getDate() + index);
   return date;
  });
 }, [month]);
 const selectedEntries = byDay.get(selectedDay) || [];
 const todayKey = dayKey(new Date());

 const changeMonth = delta => {
  setMonth(current => new Date(current.getFullYear(), current.getMonth() + delta, 1));
 };
 const goToday = () => {
  const today = new Date();
  setMonth(new Date(today.getFullYear(), today.getMonth(), 1));
  setSelectedDay(dayKey(today));
 };

 return <main className="page-container assignments-screen calendar-screen">
  <header className="page-header">
   <div><p className="eyebrow">LEARNING SCHEDULE</p><h1>Календарь обучения</h1><p>Плановые занятия и крайние сроки назначений. Нажми на дату, чтобы увидеть события этого дня.</p></div>
   <button type="button" onClick={refetch} disabled={loading}>Обновить</button>
  </header>
  {error && <section className="assignments-empty"><p>Не удалось загрузить календарь: {error.message}</p><button type="button" onClick={refetch}>Повторить</button></section>}
  <section className="calendar-panel" aria-label="Месячный календарь обучения">
   <div className="calendar-toolbar">
    <div className="calendar-month-nav"><button type="button" aria-label="Предыдущий месяц" onClick={() => changeMonth(-1)}>‹</button><h2>{monthTitle(month)}</h2><button type="button" aria-label="Следующий месяц" onClick={() => changeMonth(1)}>›</button></div>
    <button type="button" onClick={goToday}>Сегодня</button>
   </div>
   <div className="calendar-grid calendar-weekdays" aria-hidden="true">{["Пн", "Вт", "Ср", "Чт", "Пт", "Сб", "Вс"].map(day => <div key={day}>{day}</div>)}</div>
   <div className="calendar-grid calendar-month-grid">
    {calendarDays.map(date => {
     const key = dayKey(date);
     const items = byDay.get(key) || [];
     const outside = date.getMonth() !== month.getMonth();
     const selected = key === selectedDay;
     return <button type="button" key={key} className={`calendar-cell${outside ? " is-outside" : ""}${selected ? " is-selected" : ""}${key === todayKey ? " is-today" : ""}`} onClick={() => setSelectedDay(key)} aria-pressed={selected} aria-label={`${date.toLocaleDateString("ru-RU", { dateStyle: "full" })}, событий: ${items.length}`}>
      <span className="calendar-cell__number">{date.getDate()}</span>
      <span className="calendar-cell__events">{items.slice(0, 3).map(item => <span key={item.key} className={`calendar-dot calendar-dot--${item.type}`} title={`${item.kind}: ${item.title}`}>{item.type === "deadline" ? "Срок" : timeLabel(item.when)}</span>)}{items.length > 3 && <span className="calendar-more">+{items.length - 3}</span>}</span>
     </button>;
    })}
   </div>
   <div className="calendar-legend"><span><i className="calendar-legend__slot" /> Занятие</span><span><i className="calendar-legend__deadline" /> Крайний срок</span></div>
  </section>
  <section className="calendar-selected-day">
   <div className="calendar-selected-day__heading"><h2>{new Date(`${selectedDay}T12:00:00`).toLocaleDateString("ru-RU", { weekday: "long", day: "numeric", month: "long" })}</h2><span>{selectedEntries.length} событий</span></div>
   {loading && <p>Обновляю данные…</p>}
   {!loading && selectedEntries.length === 0 && <div className="assignments-empty"><p>На эту дату событий нет.</p></div>}
   {!loading && selectedEntries.map(item => <article className="calendar-selected-entry" key={item.key}>
    <time>{item.type === "deadline" ? timeLabel(item.when) : timeLabel(item.when)}</time>
    <div><strong>{item.title}</strong><p>{item.kind} · {item.detail}</p></div>
   </article>)}
  </section>
 </main>;
}
