/**
 * useProfile.js — хук психологического профиля пользователя.
 *
 * Раньше профиль был захардкожен в Practice.jsx:279 как `mockProfile`. Это
 * работало, но: (1) не сохранялся между сессиями, (2) не было способа его
 * изменить, (3) CinematicCaptionQuiz читал `profile.analysis_instead_of_feeling`
 * и `profile.regression_flag` без единого источника правды.
 *
 * Сейчас профиль живёт в localStorage под ключом `sisflow_profile`. По умолчанию
 * возвращается DEFAULT_PROFILE (совпадает со старым mockProfile, чтобы
 * CinematicCaptionQuiz не сломался). Любой модуль может звать updateProfile
 * для частичного обновления (merge), изменения сохраняются персистентно.
 *
 * Контракт:
 *   const { profile, updateProfile, resetProfile } = useProfile();
 *   profile: {
 *     analysis_instead_of_feeling: number,   // 1..5, >3 → whisper_dark
 *     somatic_response_ratio: number,        // 0..1
 *     regression_flag: boolean,
 *     envy_triggers: number,                 // 1..5
 *     display_name?: string,                // имя для приветствий
 *     created_at: string (ISO),
 *     updated_at: string (ISO),
 *   }
 *   updateProfile(partial) — merge partial в профиль и персист.
 *   resetProfile()         — вернуть профиль к DEFAULT_PROFILE.
 *
 * Бэкенд пока не подключён (single-tenant, user_id="local-user"). Когда
 * появится /api/v1/profile, hook расширится до fetch+sync без изменения
 * call-sites — профиль остаётся объектом с теми же полями.
 */

import { useCallback, useEffect, useState } from "react";

const STORAGE_KEY = "sisflow_profile";

export const DEFAULT_PROFILE = {
  analysis_instead_of_feeling: 4, // > 3 включит режим whisper_dark (тёмный шёпот)
  somatic_response_ratio: 0.6,
  regression_flag: false,
  envy_triggers: 1,
  created_at: null,
  updated_at: null,
};

function safeRead() {
  try {
    const raw = window.localStorage.getItem(STORAGE_KEY);
    if (!raw) return null;
    const parsed = JSON.parse(raw);
    if (!parsed || typeof parsed !== "object") return null;
    // merge с дефолтом, чтобы новые поля не затёрли старые записи
    return { ...DEFAULT_PROFILE, ...parsed };
  } catch {
    return null; // приватный режим / битый JSON — тихо откатываемся
  }
}

function safeWrite(value) {
  try {
    window.localStorage.setItem(STORAGE_KEY, JSON.stringify(value));
  } catch {
    /* приватный режим — игнорируем */
  }
}

export function useProfile() {
  const [profile, setProfile] = useState(() => {
    const stored = safeRead();
    if (stored) return stored;
    // первый запуск — инициализируем дефолтом с метками времени
    const initial = {
      ...DEFAULT_PROFILE,
      created_at: new Date().toISOString(),
      updated_at: new Date().toISOString(),
    };
    safeWrite(initial);
    return initial;
  });

  // синхронизация между вкладками: если в другой вкладке изменили профиль,
  // подхватываем. storage-событие НЕ срабатывает в той же вкладке, поэтому
  // updateProfile ниже обновляет state напрямую.
  useEffect(() => {
    const onStorage = (e) => {
      if (e.key === STORAGE_KEY && e.newValue) {
        try {
          const parsed = JSON.parse(e.newValue);
          if (parsed && typeof parsed === "object") {
            setProfile({ ...DEFAULT_PROFILE, ...parsed });
          }
        } catch { /* ignore */ }
      }
    };
    window.addEventListener("storage", onStorage);
    return () => window.removeEventListener("storage", onStorage);
  }, []);

  const updateProfile = useCallback((partial) => {
    setProfile((prev) => {
      const next = {
        ...prev,
        ...partial,
        updated_at: new Date().toISOString(),
      };
      safeWrite(next);
      return next;
    });
  }, []);

  const resetProfile = useCallback(() => {
    const next = {
      ...DEFAULT_PROFILE,
      created_at: new Date().toISOString(),
      updated_at: new Date().toISOString(),
    };
    safeWrite(next);
    setProfile(next);
  }, []);

  return { profile, updateProfile, resetProfile };
}
