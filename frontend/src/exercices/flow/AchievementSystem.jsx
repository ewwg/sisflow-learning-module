/**
 * AchievementSystem.jsx — формат FLOW-D1 «Система достижений» (achievement_system).
 * SISFLOW Learning Module V2 — Sprint 1 (P0).
 *
 * Назначение: бейджи, уровни и unlockables. Геймификация удержания. Читает
 * прогресс из localStorage других flow-модулей и показывает, что открыт,
 * что близко к открытию, и какой уровень у пользователя.
 *
 * Источники прогресса (ключи localStorage):
 *   sisflow_affirmation_<id>     — { sessions }
 *   sisflow_color_lock_<id>      — { currency_total, levels: { [id]: { perfect } } }
 *   sisflow_mood_<id>            — [ { date, mood, emotion, context } ]
 *   sisflow_journal_<id>         — [ { id, saved_at, importance, tags, answers, words_total } ]
 *   sisflow_reflection_diary_<id>— [ { date, answers } ]
 * Если ключ изменится — это делается через DEFAULT_ACHIEVEMENTS ниже, не
 * через угадывание ID. По умолчанию ID берутся из registry sample.id.
 *
 * Схема упражнения (standalone, content из registry.jsx → sample):
 * {
 *   id: 'achievements-demo',
 *   title: 'Достижения',
 *   instruction: 'Бейджи за регулярную практику. Открываются автоматически.',
 *   // achievement_ids — какие бейджи показывать (по id из DEFAULT_ACHIEVEMENTS).
 *   // если не задано — показываем все.
 *   achievement_ids: ['first_affirmation','mood_streak_3','color_lock_perfect_3'],
 *   xp_per_badge: 50,           // опыт за каждый открытый бейдж
 *   level_step: 100,            // XP на один уровень
 * }
 *
 * Прогресс:
 *   persistKey — ключ localStorage для meta: какие бейджи уже были показаны
 *                пользователю как «ново открытые» (чтобы показать анимацию
 *                только один раз). Сам факт открытости хранится в DEFAULT_ACHIEVEMENTS
 *                check-функциями, которые читают источники прогресса.
 *   onComplete({ id, level, xp, unlocked_count, new_unlocks }) — после первого
 *                рендера, чтобы Practice.jsx мог учесть завершение.
 *
 * Телеметрия: trackActivityEvent:
 *   achievements_viewed — каждый просмотр экрана с актуальным состоянием;
 *   achievement_unlocked — когда обнаружен новый бейдж (один раз на бейдж).
 */

import React, { useMemo, useState, useEffect } from "react";
import { trackActivityEvent } from "../../lib/telemetry";
import "./achievementSystem.css";

// ── Источники прогресса ────────────────────────────────────────────────────
// Все ID жёстко прописаны, чтобы AchievementSystem работал с любым набором
// модулей, даже если пользователь ещё не открывал их. Функция check возвращает
// { unlocked: boolean, progress: number (0..1), hint: string }.

function readJSON(key, fallback) {
  try {
    const raw = window.localStorage.getItem(key);
    if (!raw) return fallback;
    return JSON.parse(raw);
  } catch {
    return fallback;
  }
}

// читаем ВСЕ ключи по префиксу и возвращаем массив значений
function readAllByPrefix(prefix) {
  const out = [];
  try {
    for (let i = 0; i < window.localStorage.length; i += 1) {
      const k = window.localStorage.key(i);
      if (k && k.startsWith(prefix)) {
        try {
          out.push(JSON.parse(window.localStorage.getItem(k)));
        } catch { /* skip */ }
      }
    }
  } catch { /* приватный режим */ }
  return out;
}

// суммарное число завершённых сессий аффирмаций (по всем ID)
function totalAffirmationSessions() {
  const all = readAllByPrefix("sisflow_affirmation_");
  return all.reduce((sum, v) => sum + (v && typeof v.sessions === "number" ? v.sessions : 0), 0);
}

// суммарная розовая валюта из ColorLock
function totalColorLockCurrency() {
  const all = readAllByPrefix("sisflow_color_lock_");
  return all.reduce((sum, v) => sum + (v && typeof v.currency_total === "number" ? v.currency_total : 0), 0);
}

// суммарное число perfect-уровней ColorLock (по всем модулям)
function totalColorLockPerfects() {
  const all = readAllByPrefix("sisflow_color_lock_");
  return all.reduce((sum, v) => {
    if (!v || !v.levels) return sum;
    return sum + Object.values(v.levels).filter((lp) => lp && lp.perfect).length;
  }, 0);
}

// число чек-инов MoodTracker
function totalMoodEntries() {
  const all = readAllByPrefix("sisflow_mood_");
  return all.reduce((sum, v) => sum + (Array.isArray(v) ? v.length : 0), 0);
}

// серия подряд дней MoodTracker (по самому длинному набору среди всех ID)
function maxMoodStreak() {
  const all = readAllByPrefix("sisflow_mood_");
  let max = 0;
  for (const v of all) {
    if (!Array.isArray(v) || v.length === 0) continue;
    const days = new Set(v.map((e) => e.date));
    let cursor = new Date();
    if (!days.has(cursor.toISOString().slice(0, 10))) {
      cursor.setDate(cursor.getDate() - 1);
      if (!days.has(cursor.toISOString().slice(0, 10))) continue;
    }
    let streak = 0;
    while (days.has(cursor.toISOString().slice(0, 10))) {
      streak += 1;
      cursor.setDate(cursor.getDate() - 1);
    }
    if (streak > max) max = streak;
  }
  return max;
}

// число записей в JournalComponent
function totalJournalEntries() {
  const all = readAllByPrefix("sisflow_journal_");
  return all.reduce((sum, v) => sum + (Array.isArray(v) ? v.length : 0), 0);
}

// ── Бейджи ─────────────────────────────────────────────────────────────────
export const DEFAULT_ACHIEVEMENTS = [
  {
    id: "first_affirmation",
    title: "Первый шёпот",
    description: "Заверши первую сессию аффирмаций.",
    icon: "💬",
    check: () => {
      const n = totalAffirmationSessions();
      return {
        unlocked: n >= 1,
        progress: Math.min(1, n / 1),
        hint: `${n} сессий — нужно 1`,
      };
    },
  },
  {
    id: "affirmation_7",
    title: "Ритм недели",
    description: "Заверши 7 сессий аффирмаций.",
    icon: "🌿",
    check: () => {
      const n = totalAffirmationSessions();
      return {
        unlocked: n >= 7,
        progress: Math.min(1, n / 7),
        hint: `${n} / 7 сессий`,
      };
    },
  },
  {
    id: "color_lock_first_perfect",
    title: "Чистый розовый",
    description: "Пройди один уровень Color Lock без ошибок.",
    icon: "🌸",
    check: () => {
      const n = totalColorLockPerfects();
      return {
        unlocked: n >= 1,
        progress: Math.min(1, n / 1),
        hint: `${n} perfect-уровней`,
      };
    },
  },
  {
    id: "color_lock_perfect_3",
    title: "Цветовое тело",
    description: "Пройди 3 уровня Color Lock без ошибок.",
    icon: "🎨",
    check: () => {
      const n = totalColorLockPerfects();
      return {
        unlocked: n >= 3,
        progress: Math.min(1, n / 3),
        hint: `${n} / 3 perfect-уровней`,
      };
    },
  },
  {
    id: "color_lock_currency_50",
    title: "Лепестки копятся",
    description: "Собери 50 розовой валюты в Color Lock.",
    icon: "💎",
    check: () => {
      const n = totalColorLockCurrency();
      return {
        unlocked: n >= 50,
        progress: Math.min(1, n / 50),
        hint: `${n} / 50 лепестков`,
      };
    },
  },
  {
    id: "mood_first",
    title: "Честный взгляд",
    description: "Сделай первый чек-ин настроения.",
    icon: "🌤",
    check: () => {
      const n = totalMoodEntries();
      return {
        unlocked: n >= 1,
        progress: Math.min(1, n / 1),
        hint: `${n} чек-инов`,
      };
    },
  },
  {
    id: "mood_streak_3",
    title: "Три дня подряд",
    description: "Отмечай настроение 3 дня без перерыва.",
    icon: "🔥",
    check: () => {
      const n = maxMoodStreak();
      return {
        unlocked: n >= 3,
        progress: Math.min(1, n / 3),
        hint: `${n} / 3 дней подряд`,
      };
    },
  },
  {
    id: "mood_streak_7",
    title: "Неделя самонаблюдения",
    description: "Отмечай настроение 7 дней подряд.",
    icon: "⭐",
    check: () => {
      const n = maxMoodStreak();
      return {
        unlocked: n >= 7,
        progress: Math.min(1, n / 7),
        hint: `${n} / 7 дней подряд`,
      };
    },
  },
  {
    id: "journal_first",
    title: "Первый разбор",
    description: "Сделай первую запись в дневнике.",
    icon: "📖",
    check: () => {
      const n = totalJournalEntries();
      return {
        unlocked: n >= 1,
        progress: Math.min(1, n / 1),
        hint: `${n} записей`,
      };
    },
  },
  {
    id: "journal_5",
    title: "Хроника",
    description: "Сделай 5 записей в дневнике.",
    icon: "📚",
    check: () => {
      const n = totalJournalEntries();
      return {
        unlocked: n >= 5,
        progress: Math.min(1, n / 5),
        hint: `${n} / 5 записей`,
      };
    },
  },
];

function safeReadSeen(persistKey) {
  try {
    const raw = window.localStorage.getItem(persistKey);
    if (!raw) return {};
    const parsed = JSON.parse(raw);
    return parsed && typeof parsed === "object" ? parsed : {};
  } catch {
    return {};
  }
}

function safeWriteSeen(persistKey, seen) {
  try {
    window.localStorage.setItem(persistKey, JSON.stringify(seen));
  } catch { /* приватный режим — игнорируем */ }
}

export default function AchievementSystem({ exercise = {}, onComplete }) {
  const {
    id = "achievements-demo",
    title = "Достижения",
    instruction = "Бейджи за регулярную практику. Открываются автоматически.",
    achievement_ids: idsCfg,
    xp_per_badge: xpPerBadge = 50,
    level_step: levelStep = 100,
  } = exercise;

  const achievements = useMemo(() => {
    const list = (Array.isArray(idsCfg) && idsCfg.length > 0)
      ? DEFAULT_ACHIEVEMENTS.filter((a) => idsCfg.includes(a.id))
      : DEFAULT_ACHIEVEMENTS;
    return list;
  }, [idsCfg]);

  const persistKey = exercise.persistKey || `sisflow_achievements_${id}`;
  const [seen, setSeen] = useState(() => safeReadSeen(persistKey));

  // считаем состояние бейджей на каждом рендере (прогресс меняется в LS)
  const states = useMemo(
    () => achievements.map((a) => ({ ...a, ...a.check() })),
    [achievements],
  );

  const unlockedCount = states.filter((s) => s.unlocked).length;
  const xp = unlockedCount * xpPerBadge;
  const level = Math.floor(xp / levelStep) + 1;
  const xpInLevel = xp % levelStep;

  // Детект новых разблокировок и отправка телеметрии
  useEffect(() => {
    const newUnlocks = [];
    const nextSeen = { ...seen };
    for (const s of states) {
      if (s.unlocked && !seen[s.id]) {
        nextSeen[s.id] = new Date().toISOString();
        newUnlocks.push(s.id);
        trackActivityEvent("achievement_unlocked", {
          exercise_id: id,
          achievement_id: s.id,
          title: s.title,
        });
      }
    }
    if (newUnlocks.length > 0) {
      setSeen(nextSeen);
      safeWriteSeen(persistKey, nextSeen);
    }
    trackActivityEvent("achievements_viewed", {
      exercise_id: id,
      unlocked_count: unlockedCount,
      total: states.length,
      level,
      xp,
    });
    if (typeof onComplete === "function") {
      onComplete({
        id,
        level,
        xp,
        unlocked_count: unlockedCount,
        new_unlocks: newUnlocks,
      });
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  const sortedStates = useMemo(() => {
    return [...states].sort((a, b) => {
      if (a.unlocked !== b.unlocked) return a.unlocked ? -1 : 1;
      return b.progress - a.progress;
    });
  }, [states]);

  return (
    <section className="achievements" data-exercise-id={id}>
      <header className="achievements__header">
        <div>
          <span className="achievements__eyebrow">SISFLOW · ACHIEVEMENTS</span>
          <h2>{title}</h2>
          <p>{instruction}</p>
        </div>
        <div className="achievements__level">
          <span>Уровень</span>
          <strong>{level}</strong>
          <span className="achievements__xp">{xpInLevel}/{levelStep} XP</span>
        </div>
      </header>

      {/* Полоса прогресса уровня */}
      <div className="achievements__level-bar">
        <div
          className="achievements__level-fill"
          style={{ width: `${Math.round((xpInLevel / levelStep) * 100)}%` }}
        />
      </div>

      <div className="achievements__grid">
        {sortedStates.map((s) => (
          <div
            key={s.id}
            className={"achievements__card" + (s.unlocked ? " is-unlocked" : "")}
          >
            <div className="achievements__icon">{s.icon}</div>
            <div className="achievements__body">
              <h3>{s.title}</h3>
              <p>{s.description}</p>
              <div className="achievements__bar">
                <div
                  className="achievements__bar-fill"
                  style={{ width: `${Math.round(s.progress * 100)}%` }}
                />
              </div>
              <span className="achievements__hint">
                {s.unlocked ? "Открыто" : s.hint}
              </span>
            </div>
          </div>
        ))}
      </div>

      <p className="achievements__foot">
        Открыто {unlockedCount} из {states.length}. XP: {xp}. Прогресс берётся из
        твоих локальных записей — бейджи открываются автоматически, без сервера.
      </p>
    </section>
  );
}
