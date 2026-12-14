import React, { useState } from "react";
import { SlotPhoto } from "./photoSlotContext.jsx";

export default function HotspotQuiz({ exercise, onComplete }) {
  // Берем данные из exercise (которые ты ввел в админке)
  const { id, prompt, photo, hotspots = [] } = exercise || {};
  const [clicked, setClicked] = useState(null);

  const handleImageClick = (e) => {
    const rect = e.currentTarget.getBoundingClientRect();
    const x = (e.clientX - rect.left) / rect.width;
    const y = (e.clientY - rect.top) / rect.height;
    
    // Ищем, попал ли клик в правильную зону (для простоты берем первую правильную)
    const hit = hotspots.find((h) => 
      x >= h.x && x <= (h.x + (h.w || 0)) && 
      y >= h.y && y <= (h.y + (h.h || 0))
    );
    
    setClicked({ x, y, hit });
  };

  return (
    <section className="hotspot-quiz" data-exercise-id={id}>
      <div className="hotspot-quiz__header" style={{ textAlign: "center", marginBottom: 20 }}>
        <div style={{ fontSize: 12, color: "var(--accent)", letterSpacing: 2, textTransform: "uppercase", marginBottom: 8 }}>
          ✦ Hotspot Quiz
        </div>
        <h2 style={{ fontFamily: "var(--font-serif)", fontSize: 28, margin: 0 }}>{prompt}</h2>
      </div>

      <div style={{ position: "relative", borderRadius: 20, overflow: "hidden", cursor: "crosshair" }} onClick={handleImageClick}>
        <SlotPhoto slotRef={photo} className="hotspot-quiz__image" />
        
        {/* Показываем точку, куда кликнул юзер */}
        {clicked && (
          <div style={{
            position: "absolute",
            left: `${clicked.x * 100}%`,
            top: `${clicked.y * 100}%`,
            width: 24, height: 24,
            marginLeft: -12, marginTop: -12,
            borderRadius: "50%",
            backgroundColor: clicked.hit ? "#4e7a5a" : "#a85c5c",
            border: "3px solid #fff",
            boxShadow: "0 2px 8px rgba(0,0,0,0.3)",
            pointerEvents: "none"
          }} />
        )}
      </div>

      {clicked && (
        <div style={{ marginTop: 24, textAlign: "center" }}>
          <div style={{ 
            padding: 16, borderRadius: 12, 
            backgroundColor: clicked.hit ? "var(--lf-ok-soft)" : "var(--lf-bad-soft)",
            color: clicked.hit ? "#4e7a5a" : "#a85c5c",
            marginBottom: 16
          }}>
            {clicked.hit ? "Верно! Вы попали в цель." : "Мимо. Попробуйте еще раз."}
          </div>
          <button 
            className="learning-button learning-button--primary" 
            onClick={() => onComplete({ passed: clicked.hit })}
          >
            Дальше →
          </button>
        </div>
      )}
    </section>
  );
}