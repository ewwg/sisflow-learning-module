import React, { useState } from "react";
import { resolveExerciseBehavior, exerciseOptionsStyle } from "../elements/behavior";
import useExerciseTelemetry from "../elements/useExerciseTelemetry";

export default function ColorPaletteQuiz({ id, data, behavior, attempts = 0, onAction, telemetryContext = {} }) {
    const cfg = resolveExerciseBehavior(data, behavior);
    const [selected, setSelected] = useState([]);
    const [submitted, setSubmitted] = useState(false);
    const items = data?.items || [];
    const elementId = id;
    const telemetry = useExerciseTelemetry({ exerciseType: "photo_color_palette", elementId, data: data ?? {}, behavior: cfg, attempts, evaluation: submitted ? { correct: true } : null, telemetryContext });
    if (!data) return null;
    const maxAttempts = Number(cfg.maxAttempts) || 0;
    const canRetry = cfg.allowRetry !== false && cfg.showRetry !== false && (maxAttempts === 0 || attempts < maxAttempts);

    function toggle(id) {
        if (submitted || cfg.selectionEnabled === false) return;
        telemetry.interact("palette_item_toggle", id);
        setSelected((prev) =>
            prev.includes(id) ? prev.filter((x) => x !== id) : [...prev, id]
        );
    }

    function submit() {
        if (submitted || cfg.selectionEnabled === false) return;
        setSubmitted(true);
        const clientAttemptId = telemetry.submit(selected);
        if (typeof onAction === "function") {
            onAction("submit", { elementId, answer: selected, clientAttemptId });
        }
    }

    function reset() {
        setSelected([]);
        setSubmitted(false);
        if (typeof onAction === "function") onAction("retry", { elementId });
    }

    return (
        <div style={{ background: "#fff", borderRadius: "32px", padding: "40px", border: "1px solid #f2e6e1", boxShadow: "0 25px 50px rgba(199, 163, 153, 0.15)" }}>
            <div style={{ display: "flex", justifyContent: "space-between", fontSize: "11px", color: "#b08d83", marginBottom: "16px", textTransform: "uppercase", letterSpacing: "2.5px", fontWeight: "600" }}>
                <span>{data.category || "Палитра"}</span>
                <span style={{ color: "#bc7c6c" }}>✦ Color Harmony</span>
            </div>
            {cfg.showPrompt !== false && <><h2 style={{ fontFamily: '"Playfair Display", Georgia, serif', fontSize: "21px", fontWeight: "600", marginBottom: "8px", color: "#2a211d" }}>{data.title}</h2>
            <p style={{ fontSize: "13px", color: "#8c7870", marginBottom: "20px", lineHeight: "1.5" }}>{data.subtitle}</p></>}

            <div style={{ ...exerciseOptionsStyle({ ...cfg, layout: cfg.layout ?? "grid" }, 2), gap: "14px", marginBottom: "24px" }}>
                {items.map((item) => {
                    const isSelected = selected.includes(item.id);
                    const isMatch = item.match;
                    let border = "2px solid #f0e1dc";
                    if (submitted && cfg.showFeedback !== false) {
                        border = isMatch ? "2px solid #9cb39c" : isSelected ? "2px solid #d99696" : "2px solid #f0e1dc";
                    } else if (isSelected) {
                        border = "2px solid #bc7c6c";
                    }
                    return (
                        <div key={item.id} onClick={() => toggle(item.id)} style={{ background: "#fffaf8", border, borderRadius: "20px", overflow: "hidden", cursor: submitted || cfg.selectionEnabled === false ? "default" : "pointer", transition: "all 0.2s ease", position: "relative" }}>
                            <img src={item.image} alt={item.label} style={{ width: "100%", height: "140px", objectFit: "cover" }} />
                            <div style={{ padding: "12px", fontSize: "12px", color: "#5c4a43", fontWeight: "500" }}>{item.label}</div>
                            {isSelected && <div style={{ position: "absolute", top: "10px", right: "10px", backgroundColor: "#bc7c6c", color: "#fff", borderRadius: "50%", width: "22px", height: "22px", display: "flex", alignItems: "center", justifyContent: "center", fontSize: "11px" }}>✓</div>}
                        </div>
                    );
                })}
            </div>

            {!submitted ? (
                <button onClick={submit} disabled={selected.length === 0 || cfg.selectionEnabled === false} style={{ width: "100%", padding: "18px", background: selected.length === 0 ? "#f0e6e1" : "linear-gradient(135deg, #d4a395 0%, #b88273 100%)", color: selected.length === 0 ? "#b5a6a0" : "#fff", border: "none", borderRadius: "18px", fontSize: "15px", fontWeight: "600", cursor: selected.length === 0 ? "not-allowed" : "pointer" }}>
                    Утвердить палитру
                </button>
            ) : canRetry ? (
                <button onClick={reset} style={{ width: "100%", padding: "18px", background: "linear-gradient(135deg, #d4a395 0%, #b88273 100%)", color: "#fff", border: "none", borderRadius: "18px", fontSize: "15px", fontWeight: "600", cursor: "pointer" }}>
                    Подобрать заново
                </button>
            ) : null}
        </div>
    );
}