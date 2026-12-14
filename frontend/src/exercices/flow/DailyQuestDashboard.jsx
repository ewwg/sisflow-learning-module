/**
 * DailyQuestDashboard.jsx — формат FLOW-E3 «Дневные квесты» (daily_quest_dashboard).
 * SISFLOW Learning Module V2 — новый сисси-специфичный модуль.
 * Референс платформы: exercices/photo/VisualFlashTrainer.jsx (standalone-тренажёр)
 * и exercices/photo/FlashcardsQuiz.jsx (persistKey + onStudiedChange).
 *
 * Назначение: сводка 3-5 микро-задач на день, комбинирующих упражнения из всех
 * групп сисси-тренинга (conditioning, психология, ритуалы, эстетика).
 * Связывает разрозненные движки в единую практику и даёт «розовую валюту»
 * (группа E1 + E3).
 *
 * Важно: компонент НЕ запускает сам движок — он только показывает статус квеста
 * и либо ведёт к указанной ссылке/роуту (open_url), либо принимает отметку
 * «выполнено» от пользователя (check_in). Реальный запуск конкретного упражнения
 * платформа делает снаружи (Practice.jsx, LearningScreen и т.д.) — дашборд лишь
 * агрегирует прогресс.
 *
 * Схема упражнения (standalone, content из registry.jsx → sample):
 * {
 *   id: 'daily-quest-demo',
 *   title: 'Дневные квесты',
 *   instruction: 'Микро-задачи на сегодня. Отметь то, что выполнила.',
 *   currency_name: 'лепестки',
 *   currency_per_quest: 5,
 *   bonus_for_all: 10,
 *   quests: [{
 *     id: 'q01',
 *     title: 'Цветовая палитра',
 *     group: 'conditioning',
 *     description: '1 сессия Color Lock: выбрать розовый среди 8 цветов.',
 *     open_url: '/practice?slug=color-palette-quiz',  // опционально
 *     check_in: true,                                   // если true — кнопка «Выполнила»
 *     reward: 5,                                        // если нет — берётся currency_per_quest
 *   }, ...],
 * }
 *
 * Прогресс:
 *   persistKey — ключ localStorage, хранит отметки по дням;
 *   onComplete({ id, day, completed, total, currency_earned, currency_total }) — финал дня;
 *   onProgress({ quest_id, completed }) — после отметки (опционально).
 *
 * Телеметрия: trackActivityEvent:
 *   daily_quest_opened           — открытие дашборда;
 *   daily_quest_checked          — отметка квеста;
 *   daily_quest_unchecked        — снятие отметки;
 *   daily_quest_external_opened  — клик «Открыть упражнение»;
 *   daily_quest_completed        — финал дня со сводкой.
 */

import React, { useEffect, useMemo, useState } from "react";
import { trackActivityEvent } from "../../lib/telemetry";
import "./dailyQuestDashboard.css";

const GROUP_META = {
  conditioning: { label: "Conditioning", color: "#a56c88" },
  psychology:   { label: "Психология",   color: "#7c6ca5" },
  ritual:       { label: "Ритуал",        color: "#c98a2d" },
  aesthetic:    { label: "Эстетика",     color: "#4e7a5a" },
  behavior:     { label: "Поведение",     color: "#3a7c9a" },
};

const DEFAULT_QUESTS = [
  {
    id: "q01",
    title: "Цветовая палитра",
    group: "conditioning",
    description: "1 сессия Color Lock: выбрать розовый среди 8 цветов.",
    open_url: "/practice?slug=color-palette-quiz",
    check_in: true,
    reward: 5,
  },
  {
    id: "q02",
    title: "Аффирмационный цикл",
    group: "psychology",
    description: "7 повторов × 3 фразы в AffirmationLoop.",
    open_url: "/practice?slug=affirmation-loop",
    check_in: true,
    reward: 5,
  },
  {
    id: "q03",
    title: "Ритуал ухода",
    group: "ritual",
    description: "Утренний или вечерний уход за кожей лица (3+ шага).",
    check_in: true,
    reward: 5,
  },
  {
    id: "q04",
    title: "Дневник рефлексии",
    group: "psychology",
    description: "Ответить на 3 промпта сегодняшнего дня.",
    open_url: "/practice?slug=reflection-diary",
    check_in: true,
    reward: 5,
  },
  {
    id: "q05",
    title: "Осанка: 3 напоминания",
    group: "behavior",
    description: "Проверить осанку 3 раза в течение дня (закрытые колени, прямая спина).",
    check_in: true,
    reward: 5,
  },
];

function todayKey() {
  const d = new Date();
  return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, "0")}-${String(d.getDate()).padStart(2, "0")}`;
}

export default function DailyQuestDashboard({ exercise = {}, onComplete, onProgress }) {
  const {
    id = "daily-quest-demo",
    title = "Дневные квесты",
    instruction = "Микро-задачи на сегодня. Отметь то, что выполнила.",
    currency_name: currencyName = "лепестки",
    currency_per_quest: currencyPerQuest = 5,
    bonus_for_all: bonusForAll = 10,
    quests: questsCfg = DEFAULT_QUESTS,
  } = exercise;

  const quests = useMemo(
    () => (Array.isArray(questsCfg) && questsCfg.length > 0 ? questsCfg : DEFAULT_QUESTS),
    [questsCfg],
  );

  const persistKey = exercise.persistKey || `sisflow_daily_quest_${id}`;
  const [dayKey, setDayKey] = useState(() => todayKey());
  const [checked, setChecked] = useState(() => ({}));      // { quest_id: true }
  const [currencyTotal, setCurrencyTotal] = useState(0);
  const [historyCount, setHistoryCount] = useState(0);
  const [phase, setPhase] = useState("dashboard");         // dashboard | complete

  // ── Восстановление состояния по дню ─────────────────────────────────────
  useEffect(() => {
    if (!persistKey) return undefined;
    try {
      const raw = window.localStorage.getItem(persistKey);
      if (!raw) return undefined;
      const parsed = JSON.parse(raw);
      if (!parsed || typeof parsed !== "object") return undefined;

      const history = Array.isArray(parsed.history) ? parsed.history : [];
      setHistoryCount(history.length);
      setCurrencyTotal(typeof parsed.currency_total === "number" ? parsed.currency_total : 0);

      const today = history.find((h) => h.day === dayKey);
      if (today && today.checked) {
        const restored = {};
        (today.checked || []).forEach((qid) => { restored[qid] = true; });
        setChecked(restored);
      }
    } catch (err) { /* приватный режим — тихо игнорируем */ }
    return undefined;
  }, [persistKey, dayKey]);

  const persist = (nextChecked, addCurrency = 0) => {
    if (!persistKey) return;
    try {
      const raw = window.localStorage.getItem(persistKey);
      const parsed = raw ? JSON.parse(raw) : { history: [], currency_total: 0 };
      const history = Array.isArray(parsed.history) ? parsed.history : [];
      const withoutToday = history.filter((h) => h.day !== dayKey);
      const now = new Date().toISOString();
      const completedCount = Object.values(nextChecked).filter(Boolean).length;
      withoutToday.push({
        day: dayKey,
        saved_at: now,
        checked: Object.keys(nextChecked).filter((k) => nextChecked[k]),
        completed_count: completedCount,
        total: quests.length,
      });
      const nextCurrency = (parsed.currency_total || 0) + addCurrency;
      const next = {
        history: withoutToday.slice(-90),
        currency_total: nextCurrency,
        last_saved_at: now,
      };
      window.localStorage.setItem(persistKey, JSON.stringify(next));
      setCurrencyTotal(nextCurrency);
    } catch (err) { /* ignore */ }
  };

  const rewardFor = (q) => Number(q.reward) || currencyPerQuest;

  const toggleQuest = (q) => {
    setChecked((prev) => {
      const isOn = !!prev[q.id];
      const next = { ...prev, [q.id]: !isOn };
      const delta = !isOn ? rewardFor(q) : -rewardFor(q);
      persist(next, delta);

      trackActivityEvent(!isOn ? "daily_quest_checked" : "daily_quest_unchecked", {
        exercise_id: id,
        quest_id: q.id,
        quest_group: q.group,
        day: dayKey,
        reward: rewardFor(q),
      });
      if (typeof onProgress === "function") {
        onProgress({ quest_id: q.id, completed: !isOn });
      }
      return next;
    });
  };

  const openExternal = (q) => {
    if (!q.open_url) return;
    trackActivityEvent("daily_quest_external_opened", {
      exercise_id: id,
      quest_id: q.id,
      quest_group: q.group,
      url: q.open_url,
      day: dayKey,
    });
    // Платформа сама решит, как открыть — мы только сообщаем намерение.
    // Если есть window.__sisflow_open_url, используем его; иначе window.location.
    if (typeof window !== "undefined" && typeof window.__sisflow_open_url === "function") {
      window.__sisflow_open_url(q.open_url);
    } else if (typeof window !== "undefined") {
      window.location.assign(q.open_url);
    }
  };

  const completedCount = quests.filter((q) => checked[q.id]).length;
  const allDone = completedCount === quests.length;
  const todayReward = quests.reduce((s, q) => s + (checked[q.id] ? rewardFor(q) : 0), 0);
  const bonus = allDone ? bonusForAll : 0;

  const finishDay = () => {
    if (!allDone) return;
    // начисляем бонус за выполнение всех квестов
    persist(checked, bonusForAll);
    const summary = {
      id,
      day: dayKey,
      completed: completedCount,
      total: quests.length,
      currency_earned: todayReward + bonus,
      currency_total: currencyTotal + bonus,
    };
    trackActivityEvent("daily_quest_completed", {
      exercise_id: id,
      day: dayKey,
      completed: completedCount,
      total: quests.length,
      currency_earned: todayReward + bonus,
      bonus_for_all: bonus,
    });
    setPhase("complete");
    if (typeof onComplete === "function") onComplete(summary);
  };

  const startNewDay = () => {
    setChecked({});
    setDayKey(todayKey());
    setPhase("dashboard");
  };

  const sessionProgress = quests.length > 0
    ? Math.round((completedCount / quests.length) * 100)
    : 0;

  return (
    <section className="daily-quest" aria-label="Дневные квесты" data-exercise-id={id}>
      <header className="daily-quest__header">
        <div>
          <span className="daily-quest__eyebrow">SISFLOW · DAILY QUESTS</span>
          <h2>{title}</h2>
          <p>{instruction}</p>
        </div>
        <div className="daily-quest__wallet">
          <span>{currencyName}</span>
          <strong>{currencyTotal}</strong>
        </div>
      </header>

      {phase === "dashboard" && (
        <>
          <div className="daily-quest__progress-row">
            <div className="daily-quest__progress" role="progressbar" aria-valuemin={0} aria-valuemax={quests.length} aria-valuenow={completedCount}>
              <div className="daily-quest__progress-bar" style={{ width: `${sessionProgress}%` }} />
            </div>
            <span className="daily-quest__progress-label">
              {completedCount} / {quests.length} · сегодня +{todayReward + bonus} {currencyName}
            </span>
          </div>
          <div className="daily-quest__date">{dayKey}</div>

          <ul className="daily-quest__list">
            {quests.map((q) => {
              const meta = GROUP_META[q.group] || { label: q.group, color: "#777" };
              const isChecked = !!checked[q.id];
              return (
                <li
                  key={q.id}
                  className={`daily-quest__item ${isChecked ? "is-checked" : ""}`}
                >
                  <button
                    type="button"
                    className="daily-quest__check"
                    aria-pressed={isChecked}
                    onClick={() => toggleQuest(q)}
                  >
                    <span className="daily-quest__check-mark" aria-hidden="true">{isChecked ? "✓" : ""}</span>
                  </button>
                  <div className="daily-quest__body">
                    <div className="daily-quest__head">
                      <span className="daily-quest__group" style={{ background: meta.color }}>{meta.label}</span>
                      <h3>{q.title}</h3>
                      <span className="daily-quest__reward">+{rewardFor(q)}</span>
                    </div>
                    <p className="daily-quest__desc">{q.description}</p>
                    {q.open_url ? (
                      <button
                        type="button"
                        className="daily-quest__open"
                        onClick={() => openExternal(q)}
                      >
                        Открыть упражнение →
                      </button>
                    ) : null}
                  </div>
                </li>
              );
            })}
          </ul>

          <button
            className="daily-quest__button"
            onClick={finishDay}
            disabled={!allDone}
          >
            {allDone
              ? `Завершить день (+${bonusForAll} ${currencyName} бонус)`
              : `Осталось: ${quests.length - completedCount}`}
          </button>
        </>
      )}

      {phase === "complete" && (
        <div className="daily-quest__panel">
          <p className="daily-quest__kicker">День завершён</p>
          <h3>Все квесты выполнены</h3>
          <div className="daily-quest__summary">
            <div>
              <span>Выполнено</span>
              <strong>{completedCount} / {quests.length}</strong>
            </div>
            <div>
              <span>Заработано сегодня</span>
              <strong>+{todayReward + bonus} {currencyName}</strong>
            </div>
            <div>
              <span>Всего {currencyName}</span>
              <strong>{currencyTotal}</strong>
            </div>
          </div>
          <p className="daily-quest__hint">
            Регулярная практика важнее объёма. Возвращайся завтра — список квестов обновится автоматически.
          </p>
          <button className="daily-quest__button" onClick={startNewDay}>Закрыть</button>
        </div>
      )}
    </section>
  );
}
