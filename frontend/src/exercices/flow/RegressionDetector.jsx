/**
 * RegressionDetector.jsx — формат FLOW-K1 «Детектор откатов» (regression_detector).
 * SISFLOW Learning Module V2 — Sprint 3 (P2).
 *
 * Назначение: анализ локальных данных практики на предмет «откатов» —
 * просадок настроения, роста пропусков, снижения частоты, роста тяжёлых
 * эмоций. Без ML: простые, прозрачные правила (пороги + сравнение окон
 * 7 vs 14 дней). Каждое срабатывание — с конкретной рекомендацией.
 *
 * Источники (читает из localStorage по префиксам):
 *   sisflow_mood_*        — чек-ины настроения
 *   sisflow_journal_*     — записи дневника (важность, теги)
 *   sisflow_affirmation_* — сессии аффирмаций
 *   sisflow_mirror_*      — сессии зеркального режима
 *   sisflow_audio_*       — вокальные сессии
 *   sisflow_pose_*        — сессии анализа позы
 *   sisflow_hypnosis_*    — гипно-сессии
 *   sisflow_routine_*     — расписание (пропуски)
 *
 * Паттерны (rules):
 *   1. mood_dip          — среднее настроение за 7 дней < 2.5 или упало на ≥1.5 vs предыдущие 7
 *   2. heavy_emotions    — тревога/стыд/усталость в ≥60% чек-инов за 7 дней
 *   3. practice_gap     — ни одной сессии практики за ≥3 дня
 *   4. routine_misses    — пропуски рутины ≥30% за 7 дней
 *   5. journal_trend_down — важность записей падает (среднее за 7 < за предыдущие 7 на ≥1)
 *   6. isolation         — нет записей ни в одном модуле ≥5 дней
 *
 * Прогресс:
 *   persistKey — ключ localStorage: { last_scan_at, last_alerts: [], history: [] }
 *   onComplete({ id, summary }) — после сканирования.
 *
 * Телеметрия: trackActivityEvent:
 *   regression_scan_completed (с alert_count, alert_ids).
 *
 * Приватность: только локальные агрегаты, тексты ответов не читаются.
 */

import React, { useMemo, useState } from "react";
import { trackActivityEvent } from "../../lib/telemetry";
import "./regressionDetector.css";

// ── Чтение localStorage по префиксу ──────────────────────────────────────
function readAllByPrefix(prefix) {
  const out = [];
  try {
    for (let i = 0; i < window.localStorage.length; i += 1) {
      const k = window.localStorage.key(i);
      if (k && k.startsWith(prefix)) {
        try {
          out.push({ key: k, value: JSON.parse(window.localStorage.getItem(k)) });
        } catch { /* skip */ }
      }
    }
  } catch { /* приватный режим */ }
  return out;
}

function dateKey(d) {
  const y = d.getFullYear();
  const m = String(d.getMonth() + 1).padStart(2, "0");
  const day = String(d.getDate()).padStart(2, "0");
  return `${y}-${m}-${day}`;
}

function daysAgo(n) {
  const d = new Date();
  d.setDate(d.getDate() - n);
  return d;
}

// ── Агрегаторы источников ───────────────────────────────────────────────
function getMoodEntries() {
  const all = readAllByPrefix("sisflow_mood_");
  return all.flatMap((e) => Array.isArray(e.value) ? e.value.map((v) => ({ ...v })) : []);
}

function getJournalEntries() {
  const all = readAllByPrefix("sisflow_journal_");
  return all.flatMap((e) => Array.isArray(e.value) ? e.value.map((v) => ({ ...v })) : []);
}

function getAffirmationSessions() {
  const all = readAllByPrefix("sisflow_affirmation_");
  return all.map((e) => e.value).filter(Boolean);
}

function getMirrorSessions() {
  const all = readAllByPrefix("sisflow_mirror_");
  return all.map((e) => e.value).filter(Boolean);
}

function getAudioSessions() {
  const all = readAllByPrefix("sisflow_audio_");
  return all.map((e) => e.value).filter(Boolean);
}

function getPoseSessions() {
  const all = readAllByPrefix("sisflow_pose_");
  return all.map((e) => e.value).filter(Boolean);
}

function getHypnosisSessions() {
  const all = readAllByPrefix("sisflow_hypnosis_");
  return all.map((e) => e.value).filter(Boolean);
}

function getRoutineData() {
  const all = readAllByPrefix("sisflow_routine_");
  return all.map((e) => e.value).filter(Boolean);
}

// ── Правила детекции ────────────────────────────────────────────────────
function scanRules() {
  const alerts = [];
  const now = new Date();
  const sevenAgo = dateKey(daysAgo(7));
  const fourteenAgo = dateKey(daysAgo(14));

  // 1. mood_dip
  const moods = getMoodEntries();
  if (moods.length >= 4) {
    const recent7 = moods.filter((m) => m.date >= sevenAgo);
    const prev7 = moods.filter((m) => m.date >= fourteenAgo && m.date < sevenAgo);
    if (recent7.length >= 2) {
      const meanRecent = recent7.reduce((s, m) => s + m.mood, 0) / recent7.length;
      if (meanRecent < 2.5) {
        alerts.push({
          id: "mood_dip",
          severity: meanRecent < 2 ? "high" : "medium",
          title: "Просадка настроения",
          detail: `Среднее за 7 дней: ${meanRecent.toFixed(1)} / 5. Норма для тебя — выше 3.`,
          recommendation: "Сделай сегодня трекер настроения и аффирмации. Если dips повторяются — добавь гипно-сессию на 10 мин.",
        });
      } else if (prev7.length >= 2) {
        const meanPrev = prev7.reduce((s, m) => s + m.mood, 0) / prev7.length;
        if (meanPrev - meanRecent >= 1.5) {
          alerts.push({
            id: "mood_dip",
            severity: "medium",
            title: "Настроение падает",
            detail: `За неделю снизилось с ${meanPrev.toFixed(1)} до ${meanRecent.toFixed(1)}.`,
            recommendation: "Загляни в дневник — что изменилось? routines сработают лучше, если заметить паттерн.",
          });
        }
      }
    }
  }

  // 2. heavy_emotions
  const HEAVY = new Set(["тревога", "стыд", "усталость"]);
  if (moods.length >= 3) {
    const recent7 = moods.filter((m) => m.date >= sevenAgo);
    if (recent7.length >= 3) {
      const heavy = recent7.filter((m) => HEAVY.has(m.emotion));
      if (heavy.length / recent7.length >= 0.6) {
        alerts.push({
          id: "heavy_emotions",
          severity: "medium",
          title: "Тяжёлые эмоции преобладают",
          detail: `${heavy.length} из ${recent7.length} чек-инов — тревога/стыд/усталость.`,
          recommendation: "Это не диагноз, а сигнал. Зеркальный режим + дневник помогают замечать, что запускает эти состояния.",
        });
      }
    }
  }

  // 3. practice_gap
  const allPracticeSessions = [
    ...getAffirmationSessions(),
    ...getMirrorSessions(),
    ...getAudioSessions(),
    ...getPoseSessions(),
    ...getHypnosisSessions(),
  ];
  // последняя активность по updated_at/last_at/sessions
  const lastActivity = allPracticeSessions
    .map((s) => s.last_at || s.updated_at || s.last_scan_at)
    .filter(Boolean)
    .sort()
    .pop();
  if (lastActivity) {
    const days = Math.floor((now.getTime() - new Date(lastActivity).getTime()) / 86400000);
    if (days >= 3) {
      alerts.push({
        id: "practice_gap",
        severity: days >= 7 ? "high" : "medium",
        title: "Перерыв в практике",
        detail: `Последняя сессия была ${days} дн. назад.`,
        recommendation: "Перерывы бывают. Начни с малого: одна аффирмация или трекер настроения. RoutineScheduler напомнит.",
      });
    }
  } else if (allPracticeSessions.length === 0) {
    // нет ни одной сессии вообще — не алерт, а мягкий nudge
  }

  // 4. routine_misses
  const routines = getRoutineData();
  if (routines.length > 0) {
    // берём первое расписание (single-tenant)
    const r = routines[0];
    if (r.routines && r.completions) {
      let planned = 0, missed = 0;
      for (let i = 0; i < 7; i += 1) {
        const d = daysAgo(i);
        const plannedDay = r.routines.filter((rt) => rt.days.includes(d.getDay()));
        if (plannedDay.length === 0) continue;
        planned += plannedDay.length;
        const key = dateKey(d);
        const dayC = r.completions[key] || {};
        plannedDay.forEach((rt) => { if (!dayC[rt.id]) missed += 1; });
      }
      if (planned >= 3 && missed / planned >= 0.3) {
        alerts.push({
          id: "routine_misses",
          severity: missed / planned >= 0.5 ? "high" : "medium",
          title: "Пропуски рутины",
          detail: `${missed} из ${planned} запланированных практик за 7 дней пропущено.`,
          recommendation: "Снизь планку: лучше 2 минуты каждый день, чем 30 минут раз в неделю. Открой RoutineScheduler.",
        });
      }
    }
  }

  // 5. journal_trend_down
  const journals = getJournalEntries();
  if (journals.length >= 4) {
    const recent7 = journals.filter((j) => j.saved_at && j.saved_at.slice(0, 10) >= sevenAgo);
    const prev7 = journals.filter((j) => j.saved_at && j.saved_at.slice(0, 10) >= fourteenAgo && j.saved_at.slice(0, 10) < sevenAgo);
    if (recent7.length >= 2 && prev7.length >= 2) {
      const meanRecent = recent7.reduce((s, j) => s + (j.importance || 0), 0) / recent7.length;
      const meanPrev = prev7.reduce((s, j) => s + (j.importance || 0), 0) / prev7.length;
      if (meanPrev - meanRecent >= 1) {
        alerts.push({
          id: "journal_trend_down",
          severity: "medium",
          title: "Важность записей падает",
          detail: `Средняя важность: ${meanPrev.toFixed(1)} → ${meanRecent.toFixed(1)}.`,
          recommendation: "Может, ты обесцениваешь то, что раньше цепляло. Перечитай старые записи в JournalComponent.",
        });
      }
    }
  }

  // 6. isolation — нет записей нигде ≥5 дней
  const allLastActs = [
    ...moods.map((m) => m.date),
    ...journals.map((j) => j.saved_at?.slice(0, 10)),
    ...allPracticeSessions.map((s) => s.last_at || s.updated_at || s.last_scan_at),
  ].filter(Boolean).sort();
  if (allLastActs.length > 0) {
    const last = allLastActs[allLastActs.length - 1];
    const daysSince = Math.floor((now.getTime() - new Date(last).getTime()) / 86400000);
    if (daysSince >= 5) {
      alerts.push({
        id: "isolation",
        severity: daysSince >= 10 ? "high" : "medium",
        title: "Нет записей несколько дней",
        detail: `Последняя активность была ${daysSince} дн. назад.`,
        recommendation: "Даже один чек-ин настроения прерывает тишину. Открой MoodTracker на 30 секунд.",
      });
    }
  }

  return { alerts, stats: { moods: moods.length, journals: journals.length, practiceSessions: allPracticeSessions.length } };
}

export default function RegressionDetector({ exercise = {}, onComplete }) {
  const {
    id = "regression-detector-demo",
    title = "Детектор откатов",
    instruction = "Анализирует твои локальные данные и подсвечивает паттерны регрессии.",
  } = exercise;

  const persistKey = exercise.persistKey || `sisflow_regression_${id}`;

  const [scanned, setScanned] = useState(false);
  const [result, setResult] = useState(null);

  const runScan = () => {
    const res = scanRules();
    setResult(res);
    setScanned(true);
    try {
      const prev = JSON.parse(window.localStorage.getItem(persistKey) || "null") || {
        last_scan_at: null, last_alerts: [], history: [],
      };
      const next = {
        last_scan_at: new Date().toISOString(),
        last_alerts: res.alerts.map((a) => a.id),
        history: [...(prev.history || []), {
          at: new Date().toISOString(),
          alert_count: res.alerts.length,
          alert_ids: res.alerts.map((a) => a.id),
        }].slice(-30),
      };
      window.localStorage.setItem(persistKey, JSON.stringify(next));
    } catch { /* noop */ }
    trackActivityEvent("regression_scan_completed", {
      exercise_id: id,
      alert_count: res.alerts.length,
      alert_ids: res.alerts.map((a) => a.id),
    });
    if (typeof onComplete === "function") {
      onComplete({ id, summary: { alerts: res.alerts.length, stats: res.stats } });
    }
  };

  const alerts = result?.alerts || [];
  const highCount = alerts.filter((a) => a.severity === "high").length;
  const mediumCount = alerts.filter((a) => a.severity === "medium").length;

  return (
    <section className="regression-detector" data-exercise-id={id}>
      <header className="regression-detector__header">
        <div>
          <span className="regression-detector__eyebrow">SISFLOW · REGRESSION DETECTOR</span>
          <h2>{title}</h2>
          <p>{instruction}</p>
        </div>
      </header>

      <div className="regression-detector__panel">
        <p className="regression-detector__hint">
          Модуль читает твои локальные записи (настроение, дневник, сессии
          практики, рутина) и ищет 6 паттернов: просадка настроения, рост
          тяжёлых эмоций, перерыв в практике, пропуски рутины, падение
          важности записей, изоляция. Без ML — простые правила с порогами.
          Тексты ответов не читаются.
        </p>
        <button type="button" className="regression-detector__button" onClick={runScan}>
          {scanned ? "Сканировать заново" : "Запустить сканирование"}
        </button>
      </div>

      {scanned ? (
        <>
          {/* Сводка */}
          <div className="regression-detector__summary">
            <div className={"regression-detector__status " + (alerts.length === 0 ? "is-ok" : highCount > 0 ? "is-high" : "is-medium")}>
              {alerts.length === 0
                ? "✓ Паттернов регрессии не найдено"
                : highCount > 0
                ? `Найдено ${alerts.length} паттерн(ов), из них ${highCount} серьёзных`
                : `Найдено ${alerts.length} мягких паттерн(ов)`}
            </div>
            <div className="regression-detector__counts">
              <span>Серьёзных: <strong>{highCount}</strong></span>
              <span>Мягких: <strong>{mediumCount}</strong></span>
            </div>
          </div>

          {/* Алерты */}
          {alerts.length === 0 ? (
            <div className="regression-detector__panel regression-detector__ok">
              <h3>Ты в стабильной зоне</h3>
              <p className="regression-detector__hint">
                Регулярность практики держит. Продолжай в том же темпе —
                RoutineScheduler поможет не терять ритм, а MoodTracker
                покажет тренд. Сканируй раз в неделю.
              </p>
            </div>
          ) : (
            <ul className="regression-detector__alerts">
              {alerts.map((a) => (
                <li
                  key={a.id}
                  className={"regression-detector__alert is-" + a.severity}
                >
                  <div className="regression-detector__alert-head">
                    <span className={"regression-detector__severity severity-" + a.severity}>
                      {a.severity === "high" ? "серьёзный" : "мягкий"}
                    </span>
                    <h4>{a.title}</h4>
                  </div>
                  <p className="regression-detector__alert-detail">{a.detail}</p>
                  <p className="regression-detector__alert-rec">
                    <span>Что делать:</span> {a.recommendation}
                  </p>
                </li>
              ))}
            </ul>
          )}

          {/* Источники */}
          {result?.stats ? (
            <div className="regression-detector__sources">
              <span className="regression-detector__kicker">Обнаружено записей</span>
              <div className="regression-detector__source-grid">
                <div><span>Чек-инов</span><strong>{result.stats.moods}</strong></div>
                <div><span>Записей дневника</span><strong>{result.stats.journals}</strong></div>
                <div><span>Сессий практики</span><strong>{result.stats.practiceSessions}</strong></div>
              </div>
            </div>
          ) : null}
        </>
      ) : null}
    </section>
  );
}
