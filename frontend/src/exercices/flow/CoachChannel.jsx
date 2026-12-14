/**
 * CoachChannel.jsx — формат FLOW-I1 «Coach-канал» (coach_channel).
 * SISFLOW Learning Module V2 — Sprint 3 (P2).
 *
 * Назначение: guided-контент — плейлисты аудио-сессий с прогрессом
 * воспроизведения. Каждый трек либо реальный аудио-файл (audioUrl),
 * либо синтез речи из текста (tts) — это позволяет доставлять контент
 * без хранения медиа, на одних промптах. Прогресс по каждому треку
 * сохраняется в localStorage.
 *
 * Схема упражнения (standalone, content из registry.jsx → sample):
 * {
 *   id: 'coach-channel-demo',
 *   title: 'Coach-канал',
 *   instruction: 'Ведущая проговаривает практики. Слушай в наушниках.',
 *   playlists: [{
 *     id: 'pl1',
 *     title: 'Мягкое утро',
 *     tracks: [
 *       { id: 't1', title: 'Пробуждение', tts: 'Сделай глубокий вдох... ты сегодня мягкая.', duration_s: 20 },
 *       { id: 't2', title: 'Аффирмация дня', tts: 'Я разрешаю себе быть девочкой.', duration_s: 15 },
 *     ],
 *   }],
 * }
 *
 * Прогресс:
 *   persistKey — ключ localStorage: {
 *     per_track: { track_id: { progress_s, completed } },
 *     history: [{ at, track_id, playlist_id }],
 *   }
 *   onComplete({ id, summary }) — после завершения трека.
 *
 * Телеметрия: trackActivityEvent:
 *   coach_track_started, coach_track_progress, coach_track_completed.
 */

import React, { useEffect, useMemo, useRef, useState } from "react";
import { trackActivityEvent } from "../../lib/telemetry";
import "./coachChannel.css";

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

function fmtTime(s) {
  const m = Math.floor(s / 60);
  const sec = Math.floor(s % 60);
  return `${m}:${String(sec).padStart(2, "0")}`;
}

export default function CoachChannel({ exercise = {}, onComplete }) {
  const {
    id = "coach-channel-demo",
    title = "Coach-канал",
    instruction = "Ведущая проговаривает практики. Слушай в наушниках.",
    playlists: playlistsCfg,
  } = exercise;

  const playlists = useMemo(() => {
    const list = Array.isArray(playlistsCfg) && playlistsCfg.length > 0
      ? playlistsCfg
      : [
        {
          id: "pl1",
          title: "Мягкое утро",
          tracks: [
            { id: "t1", title: "Пробуждение", tts: "Сделай глубокий вдох. Ты сегодня мягкая. День будет добрым к тебе.", duration_s: 18 },
            { id: "t2", title: "Аффирмация дня", tts: "Я разрешаю себе быть девочкой. Это моё, и я не отдам это назад.", duration_s: 14 },
            { id: "t3", title: "Перед зеркалом", tts: "Подойди к зеркалу. Скажи себе: я рада тебя видеть. Это правда.", duration_s: 16 },
          ],
        },
        {
          id: "pl2",
          title: "Вечерний спуск",
          tracks: [
            { id: "t4", title: "Сброс дня", tts: "День закончился. Всё, что нужно было, ты сделала. Теперь можно мягче.", duration_s: 20 },
            { id: "t5", title: "Тело перед сном", tts: "Расслабь плечи. Расслабь челюсть. Тело знает, как отдыхать.", duration_s: 18 },
          ],
        },
      ];
    return list;
  }, [playlistsCfg]);

  const persistKey = exercise.persistKey || `sisflow_coach_${id}`;
  const stored = useMemo(() => safeRead(persistKey) || { per_track: {}, history: [] }, [persistKey]);

  const [activePlaylist, setActivePlaylist] = useState(playlists[0]?.id || null);
  const [activeTrack, setActiveTrack] = useState(null);
  const [playing, setPlaying] = useState(false);
  const [progress, setProgress] = useState(0); // секунды
  const [perTrack, setPerTrack] = useState(stored.per_track || {});

  const audioRef = useRef(null);
  const ttsRef = useRef(null);
  const tickerRef = useRef(null);

  const playlist = playlists.find((p) => p.id === activePlaylist);
  const tracks = playlist ? playlist.tracks : [];
  const track = tracks.find((t) => t.id === activeTrack);

  const stopAll = () => {
    if (tickerRef.current) clearInterval(tickerRef.current);
    tickerRef.current = null;
    if (audioRef.current) {
      audioRef.current.pause();
      audioRef.current = null;
    }
    if (ttsRef.current) {
      try { window.speechSynthesis.cancel(); } catch { /* noop */ }
      ttsRef.current = null;
    }
  };

  useEffect(() => () => stopAll(), []);

  const persistProgress = (trackId, prog, completed) => {
    setPerTrack((prev) => {
      const next = { ...prev, [trackId]: { progress_s: prog, completed: completed || (prev[trackId]?.completed) } };
      safeWrite(persistKey, { per_track: next, history: stored.history });
      return next;
    });
  };

  const startTrack = (trackObj) => {
    stopAll();
    setActiveTrack(trackObj.id);
    setProgress(0);
    setPlaying(true);

    const storedProg = perTrack[trackObj.id]?.progress_s || 0;
    const fromSec = storedProg > 1 && storedProg < (trackObj.duration_s || 9999) - 1 ? storedProg : 0;

    trackActivityEvent("coach_track_started", {
      exercise_id: id, track_id: trackObj.id, title: trackObj.title,
      from_s: fromSec,
    });

    if (trackObj.audioUrl) {
      const audio = new Audio(trackObj.audioUrl);
      audio.currentTime = fromSec;
      audioRef.current = audio;
      audio.addEventListener("timeupdate", () => setProgress(audio.currentTime));
      audio.addEventListener("ended", () => completeTrack(trackObj));
      audio.play().catch(() => setPlaying(false));
    } else if (trackObj.tts) {
      try {
        const utter = new SpeechSynthesisUtterance(trackObj.tts);
        utter.lang = "ru-RU";
        utter.rate = 0.9;
        utter.pitch = 1.1;
        const allVoices = window.speechSynthesis.getVoices();
        const ru = allVoices.find((v) => v.lang && v.lang.toLowerCase().startsWith("ru"));
        if (ru) utter.voice = ru;
        utter.onend = () => completeTrack(trackObj);
        ttsRef.current = utter;
        window.speechSynthesis.speak(utter);
      } catch (e) {
        setPlaying(false);
      }
      // TTS не даёт точный currentTime; симулируем по duration_s
      const dur = trackObj.duration_s || Math.ceil(trackObj.tts.length / 12);
      let elapsed = fromSec;
      setProgress(elapsed);
      tickerRef.current = setInterval(() => {
        elapsed += 1;
        setProgress(elapsed);
        if (elapsed >= dur) { completeTrack(trackObj); }
      }, 1000);
    } else {
      setPlaying(false);
    }
  };

  const completeTrack = (trackObj) => {
    stopAll();
    setPlaying(false);
    persistProgress(trackObj.id, trackObj.duration_s || progress, true);
    trackActivityEvent("coach_track_completed", {
      exercise_id: id, track_id: trackObj.id, title: trackObj.title,
    });
    const allTracks = tracks;
    const idx = allTracks.findIndex((t) => t.id === trackObj.id);
    if (idx >= 0 && idx + 1 < allTracks.length) {
      // авто-переход к следующему
      startTrack(allTracks[idx + 1]);
    }
    if (typeof onComplete === "function") {
      onComplete({ id, summary: { completed_track: trackObj.id } });
    }
  };

  const togglePlay = () => {
    if (!track) return;
    if (playing) {
      stopAll();
      setPlaying(false);
      persistProgress(track.id, progress, false);
    } else {
      // resume
      if (track.audioUrl && audioRef.current === null) {
        startTrack(track);
      } else if (track.tts) {
        // для TTS resume — перезапуск с текущего прогресса (синтез не паузится точно)
        startTrack(track);
      } else if (audioRef.current) {
        audioRef.current.play();
        setPlaying(true);
      }
    }
  };

  const seek = (sec) => {
    if (!track) return;
    setProgress(sec);
    if (audioRef.current) audioRef.current.currentTime = sec;
    persistProgress(track.id, sec, false);
  };

  const completedCount = Object.values(perTrack).filter((v) => v?.completed).length;

  return (
    <section className="coach-channel" data-exercise-id={id}>
      <header className="coach-channel__header">
        <div>
          <span className="coach-channel__eyebrow">SISFLOW · COACH CHANNEL</span>
          <h2>{title}</h2>
          <p>{instruction}</p>
        </div>
        <div className="coach-channel__stats">
          <span>Прослушано</span>
          <strong>{completedCount}</strong>
        </div>
      </header>

      <div className="coach-channel__layout">
        {/* Список плейлистов */}
        <aside className="coach-channel__playlists">
          {playlists.map((p) => {
            const pTotal = p.tracks.length;
            const pDone = p.tracks.filter((t) => perTrack[t.id]?.completed).length;
            return (
              <button
                key={p.id}
                type="button"
                className={"coach-channel__playlist" + (p.id === activePlaylist ? " is-active" : "")}
                onClick={() => { setActivePlaylist(p.id); stopAll(); setActiveTrack(null); setPlaying(false); }}
              >
                <span className="coach-channel__playlist-title">{p.title}</span>
                <span className="coach-channel__playlist-meta">{pDone}/{pTotal} треков</span>
              </button>
            );
          })}
        </aside>

        {/* Текущий плейлист */}
        <div className="coach-channel__main">
          <h3 className="coach-channel__playlist-name">{playlist ? playlist.title : ""}</h3>
          <ul className="coach-channel__tracks">
            {tracks.map((t) => {
              const isActive = t.id === activeTrack;
              const isDone = perTrack[t.id]?.completed;
              const prog = perTrack[t.id]?.progress_s || 0;
              const dur = t.duration_s || 0;
              return (
                <li
                  key={t.id}
                  className={"coach-channel__track" + (isActive ? " is-active" : "")}
                >
                  <button
                    type="button"
                    className="coach-channel__track-btn"
                    onClick={() => startTrack(t)}
                  >
                    <span className={"coach-channel__track-status" + (isDone ? " is-done" : "")}>
                      {isDone ? "✓" : isActive && playing ? "❚❚" : "▶"}
                    </span>
                    <span className="coach-channel__track-info">
                      <span className="coach-channel__track-title">{t.title}</span>
                      <span className="coach-channel__track-meta">
                        {t.audioUrl ? "аудио" : "TTS"} · {fmtTime(dur)}
                        {prog > 0 && !isDone ? ` · дослушано ${fmtTime(prog)}` : ""}
                      </span>
                    </span>
                  </button>
                </li>
              );
            })}
          </ul>

          {/* Плеер */}
          {track ? (
            <div className="coach-channel__player">
              <div className="coach-channel__player-now">
                <span className="coach-channel__kicker">Сейчас играет</span>
                <strong>{track.title}</strong>
              </div>
              <div className="coach-channel__player-progress">
                <span>{fmtTime(progress)}</span>
                <input
                  type="range"
                  min={0}
                  max={track.duration_s || 60}
                  step={1}
                  value={Math.min(progress, track.duration_s || 60)}
                  onChange={(e) => seek(Number(e.target.value))}
                />
                <span>{fmtTime(track.duration_s || progress)}</span>
              </div>
              <div className="coach-channel__player-controls">
                <button type="button" className="coach-channel__play" onClick={togglePlay}>
                  {playing ? "Пауза" : "Играть"}
                </button>
                <p className="coach-channel__player-hint">
                  {track.audioUrl
                    ? "Аудио-файл. Прогресс точный."
                    : "Синтез речи из текста (TTS). Не точный прогресс, но работает без медиа-файлов."}
                </p>
              </div>
            </div>
          ) : (
            <p className="coach-channel__empty">Выбери трек из списка выше.</p>
          )}
        </div>
      </div>
    </section>
  );
}
