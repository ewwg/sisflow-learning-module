import React, { useState, useEffect, useRef, useCallback } from "react";
import { SlotPhoto } from "./photoSlotContext.jsx";

/* ==========================================================================
   CaptionPresentationV2.jsx — SIMPLIFIED
   Работает гарантированно. Без Ken Burns, без word-by-word.
   Что включено:
   1. 6 режимов подачи (layouts)
   2. text_blocks (многоблочный текст с позициями)
   3. highlights (markdown **bold** и *italic*)
   4. Аудио (voice + ambient)
   5. Управление (пауза/пропуск/повтор)
   6. Индикатор прогресса
   7. Crossfade переходы
   ========================================================================== */


/* ============================================================
   1. КОНФИГУРАЦИЯ РЕЖИМОВ
   ============================================================ */

const PRESENTATIONS = {
  mirror_intimate: {
    label: "Зеркало",
    layout: "vertical_split",
    background: "linear-gradient(180deg, #2a2a2a 0%, #1a1a1a 100%)",
    imageStyle: { opacity: 1, filter: "none" },
    textStyle: {
      fontFamily: "Georgia, serif",
      fontStyle: "italic",
      fontSize: 22,
      fontWeight: 400,
      color: "#e8e8e8",
      textAlign: "center",
      letterSpacing: "0.02em",
      lineHeight: 1.6,
    },
    timing: { image_first_ms: 2500, text_fade_ms: 2000, hold_ms: 8000 },
    audio: { voice: "ingrid_soft", ambient: "theta_4hz", ambient_volume: 0.3 },
    buttonText: "Принять →",
  },

  fullscreen_command: {
    label: "Команда",
    layout: "fullscreen_overlay",
    background: "#000000",
    imageStyle: { opacity: 0.85, filter: "none" },
    textStyle: {
      fontFamily: "system-ui, sans-serif",
      fontSize: 20,
      fontWeight: 700,
      color: "#ffffff",
      textAlign: "center",
      letterSpacing: "0.05em",
      lineHeight: 1.5,
      textTransform: "uppercase",
    },
    timing: { image_first_ms: 500, text_fade_ms: 300, hold_ms: 5000 },
    audio: { voice: "ingrid_firm", ambient: null, ambient_volume: 0 },
    buttonText: "Выполнила →",
    overlay: "bottom_gradient",
  },

  whisper_dark: {
    label: "Шёпот",
    layout: "centered_text_over_blurred",
    background: "#000000",
    imageStyle: { opacity: 0.2, filter: "blur(12px) brightness(0.4)" },
    textStyle: {
      fontFamily: "Georgia, serif",
      fontSize: 28,
      fontWeight: 400,
      color: "#cccccc",
      textAlign: "center",
      lineHeight: 1.6,
    },
    timing: { image_first_ms: 3000, text_fade_ms: 3000, hold_ms: 10000 },
    audio: { voice: "ingrid_whisper", ambient: "theta_4hz", ambient_volume: 0.5 },
    buttonText: "Я поняла →",
    overlay: "vignette",
  },

  dominant_weight: {
    label: "Доминант",
    layout: "top_text_bottom_image",
    background: "#0a0a0a",
    imageStyle: { opacity: 1, filter: "none" },
    textStyle: {
      fontFamily: "system-ui, sans-serif",
      fontSize: 24,
      fontWeight: 700,
      color: "#ffffff",
      textAlign: "center",
      lineHeight: 1.4,
    },
    timing: { image_first_ms: 1000, text_fade_ms: 500, hold_ms: 6000 },
    audio: { voice: "ingrid_low", ambient: null, ambient_volume: 0 },
    buttonText: "Приняла →",
    overlay: "top_gradient",
  },

  cinematic_wide: {
    label: "Кинематограф",
    layout: "letterbox",
    background: "#000000",
    imageStyle: { opacity: 1, filter: "none" },
    textStyle: {
      fontFamily: "system-ui, sans-serif",
      fontSize: 18,
      fontWeight: 400,
      color: "#e0e0e0",
      textAlign: "center",
      lineHeight: 1.6,
    },
    timing: { image_first_ms: 1500, text_fade_ms: 1000, hold_ms: 7000 },
    audio: { voice: "ingrid_narrator", ambient: "cinematic_drone", ambient_volume: 0.2 },
    buttonText: "Дальше →",
  },

  split_contrast: {
    label: "Контраст",
    layout: "split_horizontal",
    background: "#000000",
    imageStyle: { opacity: 1, filter: "none" },
    textStyle: {
      fontFamily: "Georgia, serif",
      fontSize: 20,
      fontWeight: 400,
      color: "#ffffff",
      textAlign: "center",
      lineHeight: 1.6,
    },
    timing: { image_first_ms: 2000, text_fade_ms: 1500, hold_ms: 8000 },
    audio: { voice: "ingrid_neutral", ambient: null, ambient_volume: 0 },
    buttonText: "Поняла →",
  },
};


/* ============================================================
   2. МАППИНГ ТИП → РЕЖИМ
   ============================================================ */

const TYPE_TO_PRESENTATION = {
  identification: "mirror_intimate",
  somatic: "fullscreen_command",
  koan: "whisper_dark",
  male_optics: "dominant_weight",
  scenario: "cinematic_wide",
  contrast: "split_contrast",
  shame_inversion: "whisper_dark",
  command: "fullscreen_command",
  attraction_to_men: "dominant_weight",
  feminization_journey: "whisper_dark",
  crossdressing_identity: "mirror_intimate",
  submission_surrender: "whisper_dark",
  oral_worship: "dominant_weight",
  relationship_goals: "cinematic_wide",
  guilt_pleasure: "whisper_dark",
  identity_shift: "mirror_intimate",
  chastity_denial: "whisper_dark",
  body_phantom: "mirror_intimate",
};


/* ============================================================
   3. ВЫБОР РЕЖИМА
   ============================================================ */

export function selectPresentation(caption, profile = null) {
  if (caption.presentation && PRESENTATIONS[caption.presentation]) {
    return caption.presentation;
  }
  let mode = TYPE_TO_PRESENTATION[caption.type] || "mirror_intimate";
  if (profile) {
    if (profile.error_pattern?.analysis_instead_of_feeling > 3) return "whisper_dark";
    if (profile.identity_metrics?.somatic_response_ratio < 0.4) return "fullscreen_command";
    if (profile.behavioral_metrics?.regression_flag) return "mirror_intimate";
    if (profile.error_pattern?.envy_triggers > 2) return "split_contrast";
  }
  return mode;
}


/* ============================================================
   4. СТИЛИ ТЕКСТОВЫХ БЛОКОВ
   ============================================================ */

const TEXT_STYLES = {
  small_muted: { fontSize: 14, fontWeight: 400, color: "#888888", opacity: 0.7 },
  medium_normal: { fontSize: 18, fontWeight: 400, color: "#cccccc" },
  medium_italic: { fontSize: 18, fontWeight: 400, color: "#cccccc", fontStyle: "italic" },
  medium_accent: { fontSize: 20, fontWeight: 600, color: "#ff6b6b" },
  large_bold: { fontSize: 28, fontWeight: 700, color: "#ffffff" },
  large_bold_accent: { fontSize: 28, fontWeight: 700, color: "#ff4444" },
  large_serif: { fontSize: 26, fontWeight: 400, color: "#cccccc", fontFamily: "Georgia, serif", lineHeight: 1.5 },
  large_serif_accent: { fontSize: 28, fontWeight: 400, color: "#ff6b6b", fontFamily: "Georgia, serif" },
  huge_bold: { fontSize: 42, fontWeight: 800, color: "#ffffff" },
  huge_bold_accent: { fontSize: 42, fontWeight: 800, color: "#ff4444" },
  // Имя-обращение — красивое, заметное, женственное
  name_elegant: { fontSize: 28, fontWeight: 400, color: "#ff69b4", fontStyle: "italic", fontFamily: "Georgia, serif", letterSpacing: "0.1em", textShadow: "0 0 20px rgba(255,105,180,0.4)" },
  // Вводная фраза ("доказанный факт:")
  intro_phrase: { fontSize: 20, fontWeight: 600, color: "#ff6b6b", letterSpacing: "0.05em" },
  // Финальная фраза
  closing_italic: { fontSize: 18, fontWeight: 400, color: "#999999", fontStyle: "italic" },
};

const POSITION_STYLES = {
  top_left: { position: "absolute", top: "8%", left: "8%" },
  top_center: { position: "absolute", top: "8%", left: "50%", transform: "translateX(-50%)" },
  top_right: { position: "absolute", top: "8%", right: "8%" },
  center: { position: "absolute", top: "50%", left: "50%", transform: "translate(-50%, -50%)" },
  center_top: { position: "absolute", top: "30%", left: "50%", transform: "translateX(-50%)" },
  center_bottom: { position: "absolute", top: "65%", left: "50%", transform: "translateX(-50%)" },
  bottom_left: { position: "absolute", bottom: "8%", left: "8%" },
  bottom_center: { position: "absolute", bottom: "8%", left: "50%", transform: "translateX(-50%)" },
  bottom_right: { position: "absolute", bottom: "8%", right: "8%" },
  overlay_full: { position: "absolute", top: "50%", left: "50%", transform: "translate(-50%, -50%)", zIndex: 50 },
};


/* ============================================================
   5. РАЗБОР MARKDOWN
   ============================================================ */

function parseHighlights(text) {
  if (!text || typeof text !== "string") return text;

  const parts = [];
  let remaining = text;
  let key = 0;

  const combinedRegex = /\*\*(.+?)\*\*|__(.+?)__|==(.+?)==|\*(.+?)\*|~~(.+?)~~/g;
  let lastIndex = 0;
  let match;

  while ((match = combinedRegex.exec(remaining)) !== null) {
    if (match.index > lastIndex) {
      parts.push(remaining.slice(lastIndex, match.index));
    }

    if (match[1]) {
      parts.push(<span key={key++} style={{ fontWeight: 700, color: "#ff6b6b", fontSize: "1.1em" }}>{match[1]}</span>);
    } else if (match[2]) {
      parts.push(<span key={key++} style={{ textDecoration: "underline", color: "#ff6b6b" }}>{match[2]}</span>);
    } else if (match[3]) {
      // ==слово== → маскулинное, синий, жирный, крупнее
      parts.push(<span key={key++} style={{ fontWeight: 700, color: "#4a90d9", fontSize: "1.15em", textShadow: "0 0 12px rgba(74,144,217,0.4)" }}>{match[3]}</span>);
    } else if (match[4]) {
      parts.push(<span key={key++} style={{ fontStyle: "italic", color: "#dda0dd" }}>{match[4]}</span>);
    } else if (match[5]) {
      parts.push(<span key={key++} style={{ textDecoration: "line-through", opacity: 0.5 }}>{match[5]}</span>);
    }

    lastIndex = combinedRegex.lastIndex;
  }

  if (lastIndex < remaining.length) {
    parts.push(remaining.slice(lastIndex));
  }

  return parts.length > 0 ? parts : text;
}


/* ============================================================
   6. OVERLAY STYLES
   ============================================================ */

function getOverlayStyle(overlayType) {
  switch (overlayType) {
    case "bottom_gradient":
      return {
        position: "absolute", bottom: 0, left: 0, right: 0, height: "45%",
        background: "linear-gradient(0deg, rgba(0,0,0,0.97) 30%, transparent 100%)",
        pointerEvents: "none",
      };
    case "vignette":
      return {
        position: "absolute", top: 0, left: 0, right: 0, bottom: 0,
        background: "radial-gradient(ellipse at center, transparent 25%, rgba(0,0,0,0.85) 100%)",
        pointerEvents: "none",
      };
    case "top_gradient":
      return {
        position: "absolute", top: 0, left: 0, right: 0, height: "35%",
        background: "linear-gradient(180deg, rgba(0,0,0,0.97) 0%, transparent 100%)",
        pointerEvents: "none",
      };
    default:
      return null;
  }
}


/* ============================================================
   7. ГЛАВНЫЙ КОМПОНЕНТ
   ============================================================ */

export default function CaptionPresentation({
  caption,
  profile = null,
  onAdvance,
  children,
  autoAdvance = true,
  audioBaseUrl = "/content/audio/",
}) {
  const {
    text: captionText,
    text_blocks,
    type = "identification",
    presentation: explicitPresentation,
    timing: customTiming,
    background: customBackground,       // Цвет фона вместо фото
    background_image: backgroundImage,  // URL фонового изображения
  } = caption || {};

  // Выбор режима
  const presentationName = selectPresentation(
    { ...caption, presentation: explicitPresentation },
    profile
  );
  const config = PRESENTATIONS[presentationName];
  const timing = { ...config.timing, ...customTiming };

  // Состояние
  const [textVisible, setTextVisible] = useState(false);
  const [showButton, setShowButton] = useState(false);
  const [isPaused, setIsPaused] = useState(false);
  const [crossfadeOut, setCrossfadeOut] = useState(false);
  const [progress, setProgress] = useState(0);

  const timersRef = useRef([]);
  const audioRef = useRef({ voice: null, ambient: null });
  const startTimeRef = useRef(Date.now());
  const rafRef = useRef(null);

  // --- Очистка таймеров ---
  const clearAllTimers = useCallback(() => {
    timersRef.current.forEach(t => clearTimeout(t));
    timersRef.current = [];
  }, []);

  // --- Аудио ---
  const startAudio = useCallback(() => {
    const { audio } = config;
    if (!audio) return;

    try {
      if (audio.ambient && audio.ambient_volume > 0) {
        const ambient = new Audio(`${audioBaseUrl}${audio.ambient}.mp3`);
        ambient.loop = true;
        ambient.volume = audio.ambient_volume;
        ambient.play().catch(() => {});
        audioRef.current.ambient = ambient;
      }

      if (audio.voice) {
        const voice = new Audio(`${audioBaseUrl}${audio.voice}.mp3`);
        voice.volume = 0.8;
        voice.play().catch(() => {});
        audioRef.current.voice = voice;
      }
    } catch (e) {
      // Аудио не критично
    }
  }, [config, audioBaseUrl]);

  const stopAudio = useCallback(() => {
    if (audioRef.current.ambient) {
      audioRef.current.ambient.pause();
      audioRef.current.ambient = null;
    }
    if (audioRef.current.voice) {
      audioRef.current.voice.pause();
      audioRef.current.voice = null;
    }
  }, []);

  // --- Advance ---
  const handleAdvance = useCallback(() => {
    setCrossfadeOut(true);
    setTimeout(() => {
      clearAllTimers();
      stopAudio();
      if (onAdvance) onAdvance();
    }, 500);
  }, [clearAllTimers, stopAudio, onAdvance]);

  // --- Запуск ---
  useEffect(() => {
    clearAllTimers();
    setTextVisible(false);
    setShowButton(false);
    setCrossfadeOut(false);
    setIsPaused(false);
    setProgress(0);
    startTimeRef.current = Date.now();

    // Фаза: Появление текста
    const t1 = setTimeout(() => {
      setTextVisible(true);
      startAudio();
    }, timing.image_first_ms);
    timersRef.current.push(t1);

    // Фаза: Кнопка
    const t2 = setTimeout(() => {
      setShowButton(true);
    }, timing.image_first_ms + timing.hold_ms - 2000);
    timersRef.current.push(t2);

    // Фаза: Авто-переход
    if (autoAdvance) {
      const total = timing.image_first_ms + timing.text_fade_ms + timing.hold_ms;
      const t3 = setTimeout(() => {
        handleAdvance();
      }, total);
      timersRef.current.push(t3);
    }

    return () => {
      clearAllTimers();
      stopAudio();
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [caption, presentationName]);

  // --- Прогресс-бар ---
  useEffect(() => {
    if (isPaused) return;

    const total = timing.image_first_ms + timing.text_fade_ms + timing.hold_ms;
    const animate = () => {
      const elapsed = Date.now() - startTimeRef.current;
      const pct = Math.min(elapsed / total, 1);
      setProgress(pct);
      if (pct < 1 && !isPaused) {
        rafRef.current = requestAnimationFrame(animate);
      }
    };
    rafRef.current = requestAnimationFrame(animate);

    return () => cancelAnimationFrame(rafRef.current);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [isPaused, caption, presentationName]);

  // --- Управление ---
  const handleSkip = () => handleAdvance();

  const handleRepeat = () => {
    clearAllTimers();
    stopAudio();
    setTextVisible(false);
    setShowButton(false);
    setCrossfadeOut(false);
    setIsPaused(false);
    setProgress(0);
    startTimeRef.current = Date.now();

    setTimeout(() => {
      const t1 = setTimeout(() => {
        setTextVisible(true);
        startAudio();
      }, timing.image_first_ms);
      timersRef.current.push(t1);

      const t2 = setTimeout(() => {
        setShowButton(true);
      }, timing.image_first_ms + timing.hold_ms - 2000);
      timersRef.current.push(t2);

      if (autoAdvance) {
        const total = timing.image_first_ms + timing.text_fade_ms + timing.hold_ms;
        const t3 = setTimeout(() => {
          handleAdvance();
        }, total);
        timersRef.current.push(t3);
      }
    }, 100);
  };

  const handleTogglePause = () => {
    setIsPaused(prev => {
      const newPaused = !prev;
      if (newPaused) {
        if (audioRef.current.ambient) audioRef.current.ambient.pause();
        if (audioRef.current.voice) audioRef.current.voice.pause();
      } else {
        startTimeRef.current = Date.now() - progress * (timing.image_first_ms + timing.text_fade_ms + timing.hold_ms);
        if (audioRef.current.ambient) audioRef.current.ambient.play().catch(() => {});
        if (audioRef.current.voice) audioRef.current.voice.play().catch(() => {});
      }
      return newPaused;
    });
  };

  // --- Рендер текста ---

  const renderSingleText = () => {
    const baseStyle = {
      ...config.textStyle,
      margin: 0,
      textShadow: "0 2px 12px rgba(0,0,0,0.8)",
    };

    return (
      <div style={{
        opacity: textVisible ? 1 : 0,
        transform: textVisible ? "translateY(0)" : "translateY(15px)",
        transition: `opacity ${timing.text_fade_ms}ms ease, transform ${timing.text_fade_ms}ms ease`,
        padding: "16px 24px",
        backdropFilter: "blur(4px)",
        background: "rgba(0,0,0,0.3)",
        borderRadius: 8,
        maxWidth: "90%",
      }}>
        <p style={baseStyle}>
          {parseHighlights(captionText)}
        </p>
      </div>
    );
  };

  const renderTextBlocks = () => {
    return text_blocks.map((block, i) => {
      const customStyle = block.style ? TEXT_STYLES[block.style] : {};
      const positionStyle = block.position ? POSITION_STYLES[block.position] : {};

      const combinedStyle = {
        ...config.textStyle,
        ...customStyle,
        margin: 0,
        textShadow: "0 2px 12px rgba(0,0,0,0.8)",
      };

      return (
        <TextBlock
          key={i}
          block={block}
          combinedStyle={combinedStyle}
          positionStyle={positionStyle}
          textVisible={textVisible}
          fadeMs={timing.text_fade_ms}
        />
      );
    });
  };

  // --- Рендер кнопки ---
  const renderButton = () => {
    if (!showButton) return null;
    return (
      <button
        onClick={handleAdvance}
        style={{
          marginTop: 20,
          padding: "12px 32px",
          background: "rgba(255,255,255,0.1)",
          border: "1px solid rgba(255,255,255,0.3)",
          borderRadius: 8,
          color: "#ffffff",
          fontSize: 14,
          fontFamily: "system-ui, sans-serif",
          cursor: "pointer",
          backdropFilter: "blur(8px)",
        }}
      >
        {config.buttonText || "Дальше →"}
      </button>
    );
  };

  // --- Рендер контролов ---
  const renderControls = () => (
    <div style={{
      position: "absolute",
      top: 12,
      right: 12,
      display: "flex",
      gap: 8,
      zIndex: 200,
      opacity: 0.4,
      transition: "opacity 0.3s ease",
    }}
    onMouseEnter={(e) => { e.currentTarget.style.opacity = 1; }}
    onMouseLeave={(e) => { e.currentTarget.style.opacity = 0.4; }}
    >
      <button onClick={handleTogglePause} style={controlBtnStyle} title={isPaused ? "Продолжить" : "Пауза"}>
        {isPaused ? "▶" : "❚❚"}
      </button>
      <button onClick={handleRepeat} style={controlBtnStyle} title="Повтор">
        ↻
      </button>
      <button onClick={handleSkip} style={controlBtnStyle} title="Пропустить">
        →
      </button>
    </div>
  );

  // --- Рендер прогресс-бара ---
  const renderProgressBar = () => (
    <div style={{
      position: "absolute",
      bottom: 0,
      left: 0,
      right: 0,
      height: 3,
      background: "rgba(255,255,255,0.1)",
      zIndex: 100,
    }}>
      <div style={{
        width: `${progress * 100}%`,
        height: "100%",
        background: "linear-gradient(90deg, rgba(255,107,107,0.8), rgba(255,255,255,0.6))",
        transition: "width 0.1s linear",
      }} />
    </div>
  );
  // --- Рендер фото ИЛИ фона ---
   // --- Рендер фото ИЛИ фона ---
  const renderPhoto = (wrapperStyle = {}) => {
    if (customBackground) {
      return <div style={{ width: "100%", height: "100%", background: customBackground, ...wrapperStyle }} />;
    }
    
    if (backgroundImage) {
      // Проверяем: строка это или объект слота
      const isSlot = typeof backgroundImage === "object";
      
      return (
        <div style={{
          width: "100%", height: "100%",
          position: "relative",
          display: "flex", justifyContent: "center", alignItems: "center",
          ...wrapperStyle,
          // Если это строка (URL), применяем как backgroundImage
          ...(isSlot ? {} : {
            backgroundImage: `url(${backgroundImage})`,
            backgroundSize: "cover",
            backgroundPosition: "center",
          })
        }}>
          {/* Если это слот, рендерим его через SlotPhoto */}
          {isSlot && (
            <div style={{ position: "absolute", inset: 0, zIndex: 0 }}>
              <SlotPhoto slotRef={backgroundImage} style={{ width: "100%", height: "100%", objectFit: "cover" }} />
            </div>
          )}

          {/* Основное фото поверх фона */}
          {children && (
            <div style={{ width: "100%", height: "100%", zIndex: 1, ...config.imageStyle }}>
              {children}
            </div>
          )}
        </div>
      );
    }

    // Если фона нет — только фото
    return (
      <div style={{ width: "100%", height: "100%", overflow: "hidden", ...config.imageStyle, ...wrapperStyle }}>
        {children}
      </div>
    );
  };



  // Если задан кастомный фон — переопределяем background секции
  const sectionBackground = customBackground || config.background;

  // --- Рендер overlay ---
  const renderOverlay = () => {
    const overlayStyle = getOverlayStyle(config.overlay);
    if (!overlayStyle) return null;
    return <div style={overlayStyle} />;
  };

  // --- РЕНДЕР LAYOUT ---

  const renderLayout = () => {
    switch (config.layout) {

      /* === MIRROR_INTIMATE === */
      case "vertical_split":
        return (
          <div style={{ display: "flex", flexDirection: "column", height: "100%", background: sectionBackground }}>
            <div style={{ flex: 1.8, display: "flex", justifyContent: "center", alignItems: "center", overflow: "hidden", padding: "16px" }}>
              {renderPhoto({ borderRadius: 16 })}
            </div>
            <div style={{ flex: 1, display: "flex", flexDirection: "column", justifyContent: "center", alignItems: "center", padding: "32px 24px", textAlign: "center" }}>
              {text_blocks ? renderTextBlocks() : renderSingleText()}
              {renderButton()}
            </div>
          </div>
        );

      /* === FULLSCREEN_COMMAND === */
      case "fullscreen_overlay":
        return (
          <div style={{ position: "relative", width: "100%", height: "100%", background: sectionBackground, overflow: "hidden" }}>
            <div style={{ position: "absolute", top: 0, left: 0, right: 0, bottom: 0 }}>
              {renderPhoto()}
            </div>
            {renderOverlay()}
            <div style={{ position: "absolute", bottom: 0, left: 0, right: 0, padding: "32px 24px", textAlign: "center" }}>
              {text_blocks ? renderTextBlocks() : renderSingleText()}
              {renderButton()}
            </div>
          </div>
        );

      /* === WHISPER_DARK === */
      case "centered_text_over_blurred":
        return (
          <div style={{ position: "relative", width: "100%", height: "100%", background: sectionBackground, overflow: "hidden" }}>
            {/* Размытое фото */}
            <div style={{ position: "absolute", top: 0, left: 0, right: 0, bottom: 0 }}>
              {renderPhoto()}
            </div>
            {renderOverlay()}
            
            {/* Контейнер текста — flex column, не наезжает */}
            <div style={{
              position: "absolute",
              top: 0, left: 0, right: 0, bottom: 0,
              display: "flex",
              flexDirection: "column",
              justifyContent: "center",
              alignItems: "center",
              padding: "40px 32px",
              opacity: textVisible ? 1 : 0,
              transform: textVisible ? "scale(1)" : "scale(0.95)",
              transition: `opacity ${timing.text_fade_ms}ms ease, transform ${timing.text_fade_ms}ms ease`,
            }}>
              {text_blocks ? (
                <div style={{ 
                  display: "flex", 
                  flexDirection: "column", 
                  alignItems: "center",
                  gap: 24,
                  maxWidth: "85%",
                  textAlign: "center",
                }}>
                  {text_blocks.map((block, i) => {
                    const customStyle = block.style ? TEXT_STYLES[block.style] : {};
                    return (
                      <TextBlockFlex
                        key={i}
                        block={block}
                        combinedStyle={{
                          ...config.textStyle,
                          ...customStyle,
                          textShadow: "0 2px 16px rgba(0,0,0,0.9)",
                        }}
                        textVisible={textVisible}
                        fadeMs={timing.text_fade_ms}
                      />
                    );
                  })}
                  {/* Кнопка — отдельная строка, не перекрывает */}
                  <div style={{ marginTop: 16 }}>
                    {renderButton()}
                  </div>
                </div>
              ) : (
                <>
                  <p style={{ ...config.textStyle, margin: 0, textShadow: "0 2px 16px rgba(0,0,0,0.9)", maxWidth: "80%", textAlign: "center" }}>
                    {parseHighlights(captionText)}
                  </p>
                  <div style={{ marginTop: 24 }}>
                    {renderButton()}
                  </div>
                </>
              )}
            </div>
          </div>
        );

      /* === DOMINANT_WEIGHT === */
      case "top_text_bottom_image":
        return (
          <div style={{ position: "relative", width: "100%", height: "100%", background: sectionBackground, overflow: "hidden" }}>
            <div style={{ position: "absolute", top: 0, left: 0, right: 0, bottom: 0 }}>
              {renderPhoto()}
            </div>
            {renderOverlay()}
            <div style={{
              position: "absolute", top: 0, left: 0, right: 0,
              padding: "32px 24px", textAlign: "center",
              opacity: textVisible ? 1 : 0,
              transform: textVisible ? "translateY(0)" : "translateY(-20px)",
              transition: `opacity ${timing.text_fade_ms}ms ease, transform ${timing.text_fade_ms}ms ease`,
            }}>
              {text_blocks ? renderTextBlocks() : (
                <p style={{ ...config.textStyle, margin: 0, textShadow: "0 2px 12px rgba(0,0,0,0.9)" }}>
                  {parseHighlights(captionText)}
                </p>
              )}
            </div>
            <div style={{ position: "absolute", bottom: 24, left: "50%", transform: "translateX(-50%)" }}>
              {renderButton()}
            </div>
          </div>
        );

      /* === CINEMATIC_WIDE === */
      case "letterbox":
        return (
          <div style={{ display: "flex", flexDirection: "column", width: "100%", height: "100%", background: sectionBackground }}>
            <div style={{ flex: 1, background: "#000" }} />
            <div style={{ width: "100%", maxHeight: "65vh", aspectRatio: "16 / 9", overflow: "hidden" }}>
              {renderPhoto()}
            </div>
            <div style={{
              padding: "20px 24px", textAlign: "center", background: "#000", minHeight: "80px",
              opacity: textVisible ? 1 : 0,
              transition: `opacity ${timing.text_fade_ms}ms ease`,
            }}>
              {text_blocks ? renderTextBlocks() : (
                <p style={{ ...config.textStyle, margin: 0, textShadow: "0 2px 8px rgba(0,0,0,0.8)" }}>
                  {parseHighlights(captionText)}
                </p>
              )}
              {renderButton()}
            </div>
            <div style={{ flex: 1, background: "#000" }} />
          </div>
        );

      /* === SPLIT_CONTRAST === */
      case "split_horizontal":
        return (
          <div style={{ display: "flex", flexDirection: "column", width: "100%", height: "100%", background: sectionBackground }}>
            <div style={{ flex: 1, display: "flex", overflow: "hidden" }}>
              <div style={{ flex: 1, overflow: "hidden" }}>
                {renderPhoto()}
              </div>
              <div style={{ flex: 1, overflow: "hidden", transform: "scaleX(-1)" }}>
                {renderPhoto()}
              </div>
            </div>
            <div style={{
              padding: "24px", textAlign: "center", background: "#111",
              opacity: textVisible ? 1 : 0,
              transform: textVisible ? "translateY(0)" : "translateY(20px)",
              transition: `opacity ${timing.text_fade_ms}ms ease, transform ${timing.text_fade_ms}ms ease`,
            }}>
              {text_blocks ? renderTextBlocks() : (
                <p style={{ ...config.textStyle, margin: 0, textShadow: "0 2px 8px rgba(0,0,0,0.8)" }}>
                  {parseHighlights(captionText)}
                </p>
              )}
              {renderButton()}
            </div>
          </div>
        );

      default:
        return <div style={{ padding: 40, color: "#fff" }}>Неизвестный layout: {config.layout}</div>;
    }
  };

  // === ФИНАЛЬНЫЙ РЕНДЕР ===

  return (
    <section
      data-presentation={presentationName}
      data-caption-type={type}
      style={{
        width: "100%",
        height: "100%",
        background: sectionBackground,
        overflow: "hidden",
        position: "relative",
        opacity: crossfadeOut ? 0 : 1,
        transition: "opacity 0.5s ease",
      }}
    >
      {renderControls()}
      {renderLayout()}
      {renderProgressBar()}
    </section>
  );
}


/* ============================================================
   8. TEXT BLOCK COMPONENTS
   ============================================================ */

// Для whisper_dark — flex, без absolute, не наезжает
function TextBlockFlex({ block, combinedStyle, textVisible, fadeMs }) {
  const [visible, setVisible] = useState(false);

  useEffect(() => {
    if (!textVisible) {
      setVisible(false);
      return;
    }
    const timer = setTimeout(() => setVisible(true), block.delay_ms || 0);
    return () => clearTimeout(timer);
  }, [textVisible, block.delay_ms]);

  return (
    <div style={{
      opacity: visible ? 1 : 0,
      transform: visible ? "translateY(0)" : "translateY(15px)",
      transition: `opacity ${fadeMs || 1000}ms ease, transform ${fadeMs || 1000}ms ease`,
      textAlign: "center",
    }}>
      <p style={{ ...combinedStyle, margin: 0 }}>
        {parseHighlights(block.text)}
      </p>
    </div>
  );
}

// Для остальных режимов — с absolute позициями
function TextBlock({ block, combinedStyle, positionStyle, textVisible, fadeMs }) {
  const [visible, setVisible] = useState(false);

  useEffect(() => {
    if (!textVisible) {
      setVisible(false);
      return;
    }
    const timer = setTimeout(() => setVisible(true), block.delay_ms || 0);
    return () => clearTimeout(timer);
  }, [textVisible, block.delay_ms]);

  return (
    <div style={{
      ...positionStyle,
      maxWidth: "85%",
      padding: "8px 16px",
      zIndex: 10,
      opacity: visible ? 1 : 0,
      transform: visible ? "translateY(0)" : "translateY(15px)",
      transition: `opacity ${fadeMs || 1000}ms ease, transform ${fadeMs || 1000}ms ease`,
    }}>
      <p style={combinedStyle}>
        {parseHighlights(block.text)}
      </p>
    </div>
  );
}


/* ============================================================
   9. КОНСТАНТЫ
   ============================================================ */

const controlBtnStyle = {
  width: 36,
  height: 36,
  display: "flex",
  alignItems: "center",
  justifyContent: "center",
  background: "rgba(0,0,0,0.6)",
  border: "1px solid rgba(255,255,255,0.2)",
  borderRadius: "50%",
  color: "rgba(255,255,255,0.7)",
  fontSize: 14,
  cursor: "pointer",
  backdropFilter: "blur(8px)",
};


/* ============================================================
   ЭКСПОРТЫ
   ============================================================ */

export { PRESENTATIONS, TYPE_TO_PRESENTATION, TEXT_STYLES, POSITION_STYLES, parseHighlights };
