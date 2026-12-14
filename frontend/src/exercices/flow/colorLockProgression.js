/**
 * colorLockProgression.js — конфиг прогрессии пилотного модуля «Color Lock».
 * SISFLOW Learning Module V2 — группа E1.
 *
 * Прогрессия по уровням:
 *   - Каждый уровень: 8 раундов.
 *   - min_correct_to_unlock_next: сколько верных нужно, чтобы открыть следующий уровень.
 *     (порог берётся из colorLockContent.js — там он задан в поле уровня).
 *   - Все 8 верных = полный «чистый» проход уровня + бонусная валюта.
 *
 * Валюта:
 *   - currency_name — «лепестки» (сисси-валюта из группы E1).
 *   - За верный раунд: currency_per_correct.
 *   - За неверный: 0 (штрафа нет — это conditioning, не наказание).
 *   - За чистый проход уровня (8/8): bonus_perfect_level.
 *   - За прохождение ВСЕХ уровней с 8/8 на каждом: bonus_perfect_module.
 *
 * Статусы уровня:
 *   "locked" | "available" | "unlocked" | "perfect"
 *
 * Хранение прогресса:
 *   localStorage[persistKey] = {
 *     levels: { [levelId]: { best_correct, total_correct, perfect, last_played_round } },
 *     currency_total,
 *     history: [{ day, level_id, correct, total, currency_earned }],
 *   }
 *
 * Этот конфиг — чистые данные и чистые функции без React.
 * ColorLockModule.jsx импортирует их и использует.
 */

export const COLOR_LOCK_PROGRESSION = {
  currency_name: "лепестки",
  currency_per_correct: 2,
  bonus_perfect_level: 8,
  bonus_perfect_module: 25,

  // пороги разблокировки уровня по требованию — берутся из content (min_correct_to_unlock_next),
  // здесь только глобальные правила.
  retry_cooldown_ms: 0,        // без ограничения повторов
  max_attempts_per_round: 3,  // после 3 неверных — показываем ответ (см. ColorLockModule)
};

/**
 * Вычисляет статус уровня по прогрессу.
 * @param {object} level        — запись уровня из colorLockContent
 * @param {object} levelProgress — { best_correct, perfect } из localStorage
 * @param {boolean} prevUnlocked — открыт ли предыдущий уровень
 */
export function getLevelStatus(level, levelProgress, prevUnlocked) {
  if (!level) return "locked";
  if (levelProgress?.perfect) return "perfect";
  // первый уровень всегда available, остальные — только если предыдущий разблокирован
  if (prevUnlocked === false) return "locked";
  if (levelProgress?.best_correct >= (level.min_correct_to_unlock_next || 6)) return "unlocked";
  return "available";
}

/**
 * Считает награду за один раунд.
 */
export function computeRoundReward(isCorrect) {
  return isCorrect ? COLOR_LOCK_PROGRESSION.currency_per_correct : 0;
}

/**
 * Считает итоговую награду за уровень (только верные раунды + бонус за чистый проход).
 */
export function computeLevelReward(correctCount, total) {
  const base = correctCount * COLOR_LOCK_PROGRESSION.currency_per_correct;
  const perfect = correctCount === total ? COLOR_LOCK_PROGRESSION.bonus_perfect_level : 0;
  return base + perfect;
}

/**
 * Считает бонус за прохождение ВСЕХ уровней с perfect.
 */
export function computeModuleBonus(perfectLevelCount, totalLevels) {
  if (perfectLevelCount === totalLevels && totalLevels > 0) {
    return COLOR_LOCK_PROGRESSION.bonus_perfect_module;
  }
  return 0;
}

/**
 * Загружает прогресс из localStorage.
 */
export function loadColorLockProgress(persistKey) {
  if (!persistKey) return defaultProgress();
  try {
    const raw = window.localStorage.getItem(persistKey);
    if (!raw) return defaultProgress();
    const parsed = JSON.parse(raw);
    if (!parsed || typeof parsed !== "object") return defaultProgress();
    return {
      levels: parsed.levels || {},
      currency_total: typeof parsed.currency_total === "number" ? parsed.currency_total : 0,
      history: Array.isArray(parsed.history) ? parsed.history.slice(-90) : [],
      last_saved_at: parsed.last_saved_at || null,
    };
  } catch (err) {
    return defaultProgress();
  }
}

/**
 * Сохраняет прогресс в localStorage.
 */
export function saveColorLockProgress(persistKey, progress) {
  if (!persistKey) return;
  try {
    const toStore = {
      levels: progress.levels || {},
      currency_total: progress.currency_total || 0,
      history: (progress.history || []).slice(-90),
      last_saved_at: new Date().toISOString(),
    };
    window.localStorage.setItem(persistKey, JSON.stringify(toStore));
  } catch (err) { /* приватный режим — тихо игнорируем */ }
}

/**
 * Применяет результат одного уровня к прогрессу и возвращает обновлённый объект + дельту валюты.
 *
 * @param {object} progress   — текущий прогресс
 * @param {object} level      — запись уровня из colorLockContent
 * @param {number[]} roundResults — массив boolean (true = верно) длиной = level.rounds.length
 * @returns {{ progress: object, currency_earned: number, perfect: boolean, newlyPerfect: boolean }}
 */
export function applyLevelResult(progress, level, roundResults) {
  const correctCount = roundResults.filter(Boolean).length;
  const total = roundResults.length;
  const perfect = correctCount === total;
  const prev = progress.levels?.[level.id] || { best_correct: 0, perfect: false };

  const newlyPerfect = perfect && !prev.perfect;
  const currency_earned = computeLevelReward(correctCount, total);

  const nextLevels = {
    ...(progress.levels || {}),
    [level.id]: {
      best_correct: Math.max(prev.best_correct || 0, correctCount),
      total_correct: (prev.total_correct || 0) + correctCount,
      perfect: prev.perfect || perfect,
      last_played_round: total - 1,
      last_played_at: new Date().toISOString(),
    },
  };

  const todayKey = (() => {
    const d = new Date();
    return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, "0")}-${String(d.getDate()).padStart(2, "0")}`;
  })();

  const history = [
    ...(progress.history || []),
    {
      day: todayKey,
      level_id: level.id,
      correct: correctCount,
      total,
      currency_earned,
      perfect,
    },
  ].slice(-90);

  const nextProgress = {
    levels: nextLevels,
    currency_total: (progress.currency_total || 0) + currency_earned,
    history,
    last_saved_at: new Date().toISOString(),
  };

  return { progress: nextProgress, currency_earned, perfect, newlyPerfect };
}

function defaultProgress() {
  return {
    levels: {},
    currency_total: 0,
    history: [],
    last_saved_at: null,
  };
}

export default COLOR_LOCK_PROGRESSION;
