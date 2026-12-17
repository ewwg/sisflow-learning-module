import "./assignments.css";
import React, { useCallback, useEffect, useMemo, useState } from "react";
import { Link, useLocation } from "react-router-dom";
import { apiFetch } from "../lib/api";
import { useFetch } from "../lib/useFetch";

const STATUS_LABELS = { assigned: "Новое", accepted: "Принято к выполнению", blocked: "Заблокировано", clarification_requested: "Нужно уточнение", result_submitted: "На проверке", completed: "Завершено", cancelled: "Отменено" };
const ACTIVE = new Set(["assigned", "accepted", "blocked", "clarification_requested", "result_submitted"]);
const dateTime = value => value ? new Date(value).toLocaleString("ru-RU", { dateStyle: "medium", timeStyle: "short" }) : "Не задано";
const duration = minutes => { if (!minutes) return "Не указана"; const h=Math.floor(minutes/60),m=minutes%60; return [h?`${h} ч`:"",m?`${m} мин`:""].filter(Boolean).join(" ") || "менее минуты"; };

export default function AssignmentsScreen() {
 const location=useLocation();
 const selectedAssignmentID=new URLSearchParams(location.search).get("assignment_id");
 const [filter,setFilter]=useState("active");
 const [scheduleFor,setScheduleFor]=useState(null);
 const [slotStart,setSlotStart]=useState("");
 const [slotDuration,setSlotDuration]=useState(30);
 const [savingSlot,setSavingSlot]=useState(false);
 const [slotError,setSlotError]=useState("");
 const [actionFor,setActionFor]=useState(null);
 const [actionError,setActionError]=useState("");
 const [actionBusy,setActionBusy]=useState(false);
 const acknowledge=async assignmentId=>{setActionBusy(true);setActionFor(assignmentId);setActionError("");try{await apiFetch(`/api/v1/governance/assignments/${encodeURIComponent(assignmentId)}/acknowledge`,{method:"POST",json:{}});await refetch();}catch(e){setActionError(e.message||"Не удалось подтвердить ознакомление");}finally{setActionBusy(false);}};
 const start=async assignmentId=>{setActionBusy(true);setActionError("");setActionFor(assignmentId);try{await apiFetch(`/api/v1/governance/assignments/${encodeURIComponent(assignmentId)}/start`,{method:"POST",json:{}});await refetch();}catch(e){setActionError(e.message||"Не удалось начать назначение");}finally{setActionBusy(false);}};
 const createSlot=async assignmentId=>{ if(!slotStart)return; setSavingSlot(true);setSlotError("");try{await apiFetch(`/api/v1/governance/assignments/${encodeURIComponent(assignmentId)}/schedule-slots`,{method:"POST",json:{starts_at:new Date(slotStart).toISOString(),duration_minutes:Number(slotDuration),schedule_mode:"recommended"}});setScheduleFor(null);setSlotStart("");refetch();}catch(e){setSlotError(e.message||"Не удалось добавить слот");}finally{setSavingSlot(false);} };
 const fetchAssignments=useCallback(signal=>apiFetch("/api/v1/governance/assignments",{signal}),[]);
 const {data,loading,error,refetch}=useFetch(fetchAssignments,{initialData:{assignments:[]}});
 const assignments=Array.isArray(data?.assignments)?data.assignments:[];
 useEffect(()=>{if(selectedAssignmentID)setFilter("all");},[selectedAssignmentID]);
 useEffect(()=>{if(!selectedAssignmentID)return;document.getElementById(`assignment-${selectedAssignmentID}`)?.scrollIntoView({block:"center",behavior:"smooth"});},[assignments,filter,selectedAssignmentID]);
 useEffect(()=>{
  const waiting=assignments.some(a=>a.id===actionFor&&a.started_at&&["pending","processing"].includes(a.dispatch_status));
  if(!waiting)return undefined;
  const timer=window.setInterval(refetch,1200);
  return ()=>window.clearInterval(timer);
 },[assignments,actionFor,refetch]);
 const visible=useMemo(()=>assignments.filter(a=>filter==="all"||(filter==="active"?ACTIVE.has(a.status):!ACTIVE.has(a.status))),[assignments,filter]);
 return <main className="page-container assignments-screen">
  <header className="page-header"><div><p className="eyebrow">GOVERNANCE · TASK INBOX</p><h1>Мои назначения</h1><p>Здесь находятся задания, назначенные тебе. Уведомления сообщают об изменениях, а этот список хранит актуальный статус.</p></div><button type="button" onClick={refetch} disabled={loading}>Обновить</button></header>
  <div className="assignments-toolbar"><div className="assignments-tabs" role="group" aria-label="Фильтр назначений"><button className={filter==="active"?"is-active":""} onClick={()=>setFilter("active")}>Текущие</button><button className={filter==="closed"?"is-active":""} onClick={()=>setFilter("closed")}>Завершённые</button><button className={filter==="all"?"is-active":""} onClick={()=>setFilter("all")}>Все</button></div><span>{visible.length} назначений</span></div>
  {loading&&<p>Загружаю назначения…</p>}{error&&<section className="assignments-empty"><p>Не удалось загрузить список: {error.message}</p><button onClick={refetch}>Повторить</button></section>}
  {!loading&&!error&&visible.length===0&&<section className="assignments-empty"><h2>Назначений пока нет</h2><p>Когда куратор создаст новое задание, оно появится здесь.</p></section>}
  <div className="assignments-list">{visible.map(a=><article className={`assignment-card${selectedAssignmentID===a.id?" is-highlighted":""}`} key={a.id} id={`assignment-${a.id}`}><div className="assignment-card__top"><span className={`assignment-status assignment-status--${a.started_at ? (a.dispatch_status === "execution_started" ? "execution_started" : "starting") : a.status}`}>{a.started_at ? (a.dispatch_status === "execution_started" ? "Выполняется" : ["pending","processing"].includes(a.dispatch_status) ? "Запускается" : STATUS_LABELS[a.status]||a.status) : (STATUS_LABELS[a.status]||a.status)}</span><time>{dateTime(a.created_at)}</time></div><h2>{a.title}</h2><p className="assignment-card__instructions">{a.instructions}</p><dl className="assignment-meta"><div><dt>Срок</dt><dd>{dateTime(a.deadline_at)}</dd></div><div><dt>Плановая длительность</dt><dd>{duration(a.estimated_duration_minutes)}</dd></div><div><dt>Курс</dt><dd>{a.execution?.course_id||"Не указан"}</dd></div></dl>{a.schedule_slots?.length>0&&<div className="assignment-slots"><strong>В расписании</strong>{a.schedule_slots.map(slot=><div key={slot.id}>{dateTime(slot.starts_at)} · {duration(slot.duration_minutes)} · {slot.schedule_mode==="fixed"?"Фиксированное":"Рекомендуемое"}</div>)}</div>}{a.acknowledged_at&&<p className="assignment-ack">Ознакомление подтверждено: {dateTime(a.acknowledged_at)}</p>}
   {a.started_at&&<p className="assignment-ack">Начато: {dateTime(a.started_at)}</p>}
   {a.status==="result_submitted"&&<section className="assignment-result"><strong>Результат выполнения</strong><p>Отправлен на проверку: {dateTime(a.submitted_at)}</p>{a.result?.outcome&&<p>{a.result.outcome==="exercise_completed"?"Упражнение успешно завершено":"Курс завершён"}</p>}{a.result?.course_id&&<p>Курс: {a.result.course_id}</p>}{a.result?.unit_id&&<p>Учебный блок: {a.result.unit_id}</p>}{a.review_comment&&<p>{a.review_comment}</p>}<details><summary>Технические данные результата</summary><pre>{JSON.stringify(a.result,null,2)}</pre></details></section>}
   {a.status==="completed"&&<section className="assignment-result"><strong>Результат принят</strong>{a.completed_at&&<p>Завершено: {dateTime(a.completed_at)}</p>}{a.result?.outcome&&<p>{a.result.outcome==="exercise_completed"?"Упражнение успешно завершено":"Курс завершён"}</p>}{a.result?.course_id&&<p>Курс: {a.result.course_id}</p>}<details><summary>Технические данные результата</summary><pre>{JSON.stringify(a.result,null,2)}</pre></details></section>}
   {ACTIVE.has(a.status)&&<div className="assignment-user-actions">
    {["assigned","accepted"].includes(a.status)&&!a.acknowledged_at&&<button type="button" disabled={actionBusy} onClick={()=>acknowledge(a.id)}>{actionBusy&&actionFor===a.id?"Сохраняю…":"Принято"}</button>}
    {["assigned","accepted"].includes(a.status)&&a.acknowledged_at&&!a.started_at&&<button type="button" disabled={actionBusy} onClick={()=>start(a.id)}>{actionBusy&&actionFor===a.id?"Запускаю…":"Начать"}</button>}
    {a.started_at&&a.dispatch_status==="execution_started"&&a.execution_id&&a.execution?.course_id&&<Link className="assignment-start-link" to={`/learning/${encodeURIComponent(a.execution.course_id)}?session_id=${encodeURIComponent(a.execution_id)}`}>Продолжить выполнение</Link>}
    {a.started_at&&["pending","processing"].includes(a.dispatch_status)&&<span role="status">Dispatch запускает учебную сессию. Это обычно занимает несколько секунд.</span>}
    {a.started_at&&a.dispatch_status==="failed"&&<span role="alert">Не удалось запустить Runtime. Требуется разбор ошибки Dispatch.</span>}
    {actionError&&actionFor===a.id&&<p role="alert">{actionError}</p>}
   </div>}
   {ACTIVE.has(a.status)&&<div className="assignment-schedule-action"><button type="button" onClick={()=>{setScheduleFor(scheduleFor===a.id?null:a.id);setSlotError("");}}>Запланировать занятие</button>
    {scheduleFor===a.id&&<form className="assignment-slot-form" onSubmit={e=>{e.preventDefault();createSlot(a.id);}}><label>Начало <input type="datetime-local" required value={slotStart} onChange={e=>setSlotStart(e.target.value)}/></label><label>Длительность, мин <input type="number" min="1" max="1440" required value={slotDuration} onChange={e=>setSlotDuration(e.target.value)}/></label><button type="submit" disabled={savingSlot||!slotStart}>{savingSlot?"Сохраняю…":"Добавить в календарь"}</button>{slotError&&<p role="alert">{slotError}</p>}</form>}
   </div>}</article>)}</div>
 </main>;
}
