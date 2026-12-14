import React, { useEffect, useMemo, useRef, useState } from "react";
import "./voiceLibrary.css";

/**
 * VoiceLibrary (FLOW-L1, Sprint 4)
 * Каталог женских звуков: слушай и копируй.
 * Выбранный образец сохраняется в localStorage (voice_library_selected)
 * и может быть использован в AudioTrainer как эталон вместо синтетического тона.
 * 18+ записи показываются только после подтверждения.
 */
export default function VoiceLibrary({ sample, onComplete }) {
  const sampleData = sample || {};
  const categories = sampleData.categories || [];
  const allowUpload = !!sampleData.allow_upload;

  const [activeCat, setActiveCat] = useState(categories[0]?.id || "");
  const [playingId, setPlayingId] = useState(null);
  const [selected, setSelected] = useState(null);
  const [adultOk, setAdultOk] = useState(() => localStorage.getItem("voice_library_adult") === "1");
  const [audioEl, setAudioEl] = useState(null);
  const [rate, setRate] = useState(1);
  const [loop, setLoop] = useState(false);
  const [uploadInfo, setUploadInfo] = useState("");
  const [userSounds, setUserSounds] = useState(() => {
    try { return JSON.parse(localStorage.getItem("voice_library_user") || "[]"); }
    catch { return []; }
  });
  const audioRef = useRef(null);
  const objectUrlsRef = useRef([]);

  useEffect(() => () => {
    if (audioRef.current) { try { audioRef.current.pause(); } catch { /* noop */ } }
    objectUrlsRef.current.forEach((u) => { try { URL.revokeObjectURL(u); } catch { /* noop */ } });
  }, []);

  const allCats = useMemo(() => {
    const base = [...categories];
    if (userSounds.length) {
      base.push({ id: "user", label: "Мои загрузки", tag: "user", sounds: userSounds });
    }
    return base;
  }, [categories, userSounds]);

  const current = allCats.find((c) => c.id === activeCat) || allCats[0];
  const sounds = (current?.sounds || []).filter((s) => !s.adult || adultOk);

  const play = (sound) => {
    if (audioRef.current) { try { audioRef.current.pause(); } catch { /* noop */ } }
    let url = null;
    if (sound.src_type === "recorded" && sound.audio_url) {
      url = sound.audio_url;
    } else if (sound.src_type === "tts" && sound.tts) {
      // TTS через Web Speech API — без файла
      try {
        const u = new SpeechSynthesisUtterance(sound.tts);
        u.lang = "ru-RU";
        u.rate = rate;
        // попытка взять женский голос
        const voices = window.speechSynthesis.getVoices();
        const ru = voices.find((v) => /ru/i.test(v.lang) && /female|woman|Milena|Alena|Tatyana/i.test(v.name))
          || voices.find((v) => /ru/i.test(v.lang));
        if (ru) u.voice = ru;
        u.onend = () => setPlayingId(null);
        setPlayingId(sound.id);
        window.speechSynthesis.cancel();
        window.speechSynthesis.speak(u);
        markListened(sound);
        return;
      } catch {
        setPlayingId(null);
        return;
      }
    } else if (sound.src_type === "user" && sound.audio_url) {
      url = sound.audio_url;
    }
    if (!url) return;
    const a = new Audio(url);
    a.playbackRate = rate;
    a.loop = loop;
    audioRef.current = a;
    a.onended = () => { if (!loop) setPlayingId(null); };
    a.onerror = () => setPlayingId(null);
    setPlayingId(sound.id);
    a.play().catch(() => setPlayingId(null));
    markListened(sound);
  };

  const stop = () => {
    if (audioRef.current) { try { audioRef.current.pause(); } catch { /* noop */ } }
    if (window.speechSynthesis) { try { window.speechSynthesis.cancel(); } catch { /* noop */ } }
    setPlayingId(null);
  };

  const markListened = (sound) => {
    try {
      const key = "voice_library_progress";
      const raw = JSON.parse(localStorage.getItem(key) || "{}");
      raw[sound.id] = { at: new Date().toISOString(), label: sound.label };
      localStorage.setItem(key, JSON.stringify(raw));
    } catch { /* noop */ }
  };

  const useAsReference = (sound) => {
    const payload = {
      id: sound.id,
      label: sound.label,
      url: sound.audio_url || null,
      f0_target: sound.f0_target || null,
      src_type: sound.src_type,
    };
    setSelected(payload);
    try { localStorage.setItem("voice_library_selected", JSON.stringify(payload)); } catch { /* noop */ }
    if (typeof onComplete === "function") {
      onComplete({ id: "voice-library", summary: { selected: sound.id } });
    }
  };

  const onUpload = (e) => {
    const file = e.target.files?.[0];
    if (!file) return;
    const url = URL.createObjectURL(file);
    objectUrlsRef.current.push(url);
    const item = {
      id: "u" + Date.now(),
      label: file.name,
      src_type: "user",
      audio_url: url,
      f0_target: 0,
    };
    // URL в localStorage не переживёт перезагрузку (blob) — сохраняем только мету
    const next = [...userSounds, item];
    setUserSounds(next);
    try {
      localStorage.setItem("voice_library_user", JSON.stringify(
        next.map((s) => ({ ...s, audio_url: s.src_type === "user" ? null : s.audio_url, _need_reupload: s.src_type === "user" }))
      ));
    } catch { /* noop */ }
    setUploadInfo("Добавлено: " + file.name + ". Blob-URL живёт до перезагрузки страницы — для постоянного хранения положи файл в public/voices.");
    setActiveCat("user");
  };

  const adultFilter = (cat) => {
    // категории oral и часть vocs/scenes — 18+
    const hasAdult = (cat.sounds || []).some((s) => s.adult);
    return hasAdult && !adultOk;
  };

  return (
    <div className="voice-library">
      <header className="voice-library__head">
        <h2 className="voice-library__title">{sampleData.title || "Библиотека голосов"}</h2>
        <p className="voice-library__sub">{sampleData.instruction || "Слушай женские образцы и копируй их."}</p>
      </header>

      {!adultOk && (
        <div className="voice-library__adult-gate">
          <p>
            В библиотеке есть записи 18+ (вокализации, оральные звуки).
            Покажи их только если ты взрослый(ая) и сам(а) этого хочешь.
          </p>
          <div className="voice-library__adult-actions">
            <button type="button" className="voice-library__btn voice-library__btn--primary"
              onClick={() => { setAdultOk(true); localStorage.setItem("voice_library_adult", "1"); }}>
              Мне 18+, показать
            </button>
            <button type="button" className="voice-library__btn"
              onClick={() => setAdultOk(false)}>
              Скрыть 18+
            </button>
          </div>
        </div>
      )}

      <div className="voice-library__filters">
        {allCats.map((c) => (
          <button
            key={c.id}
            type="button"
            className={"voice-library__tab" + (c.id === activeCat ? " is-active" : "") + (adultFilter(c) ? " is-locked" : "")}
            onClick={() => setActiveCat(c.id)}
          >
            {c.label}
            {adultFilter(c) ? " 🔒" : ""}
          </button>
        ))}
      </div>

      <div className="voice-library__controls">
        <label className="voice-library__ctrl">
          Скорость
          <select value={rate} onChange={(e) => setRate(Number(e.target.value))}>
            <option value={0.75}>0.75×</option>
            <option value={1}>1×</option>
            <option value={1.25}>1.25×</option>
          </select>
        </label>
        <label className="voice-library__ctrl">
          <input type="checkbox" checked={loop} onChange={(e) => setLoop(e.target.checked)} />
          Петля
        </label>
        {allowUpload && (
          <label className="voice-library__ctrl voice-library__upload">
            Загрузить свой файл
            <input type="file" accept="audio/*" onChange={onUpload} />
          </label>
        )}
        {uploadInfo && <span className="voice-library__upload-info">{uploadInfo}</span>}
      </div>

      <div className="voice-library__grid">
        {sounds.length === 0 && (
          <p className="voice-library__empty">
            {adultFilter(current) ? "Категория скрыта: включи 18+ вверху." : "Пусто."}
          </p>
        )}
        {sounds.map((s) => (
          <article key={s.id} className={"voice-library__card" + (playingId === s.id ? " is-playing" : "") + (selected?.id === s.id ? " is-selected" : "")}>
            <div className="voice-library__card-head">
              <span className="voice-library__card-title">{s.label}</span>
              {s.adult && <span className="voice-library__badge">18+</span>}
              {selected?.id === s.id && <span className="voice-library__badge voice-library__badge--ok">эталон</span>}
            </div>
            <div className="voice-library__card-meta">
              {s.f0_target ? <span>{s.f0_target} Hz</span> : null}
              {s.emotion ? <span>{s.emotion}</span> : null}
              {s.speaker ? <span>{s.speaker}</span> : null}
              {s.src_type === "tts" && <span>TTS</span>}
              {s.src_type === "recorded" && <span>запись</span>}
            </div>
            <div className="voice-library__card-actions">
              {playingId === s.id ? (
                <button type="button" className="voice-library__btn" onClick={stop}>Стоп</button>
              ) : (
                <button type="button" className="voice-library__btn voice-library__btn--primary" onClick={() => play(s)}>
                  ♪ Слушать
                </button>
              )}
              {s.audio_url && (
                <button type="button" className="voice-library__btn" onClick={() => useAsReference(s)}>
                  Эталон для тренажёра
                </button>
              )}
            </div>
          </article>
        ))}
      </div>

      {selected && (
        <footer className="voice-library__selected">
          Выбран эталон: <strong>{selected.label}</strong>. Открой «Вокальный тренажёр» → «♪ Из библиотеки голосов».
        </footer>
      )}

      <audio ref={setAudioEl} hidden />
    </div>
  );
}
