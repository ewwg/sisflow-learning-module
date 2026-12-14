import React, { useState } from "react";
import { resolveExerciseBehavior } from "../elements/behavior";
import useExerciseTelemetry from "../elements/useExerciseTelemetry";

export default function FillintheBlank({ id, data, behavior, attempts = 0, onAction, telemetryContext = {} }) {
    const cfg = resolveExerciseBehavior(data, behavior);
    const blanks = data?.blanks || {};
    const [values, setValues] = useState({});
    const [submitted, setSubmitted] = useState(false);
    const [results, setResults] = useState({});
    const elementId = id;
    const telemetry = useExerciseTelemetry({ exerciseType: "fill_in_the_blank", elementId, data: data ?? {}, behavior: cfg, attempts, evaluation: submitted ? { correct: Object.values(results).every(Boolean) } : null, telemetryContext });
    if (!data) return null;
    const maxAttempts = Number(cfg.maxAttempts) || 0;
    const canRetry = cfg.allowRetry !== false && cfg.showRetry !== false && (maxAttempts === 0 || attempts < maxAttempts);

    function setValue(id, value) {
        if (submitted || cfg.selectionEnabled === false) return;
        telemetry.change(values[id] ?? "", value, { redact: true });
        setValues((prev) => ({ ...prev, [id]: value }));
    }

    function submit() {
        if (submitted || cfg.selectionEnabled === false) return;
        const res = {};
        let allOk = true;
        Object.keys(blanks).forEach((id) => {
            const got = (values[id] || "").trim().toLowerCase();
            const want = (blanks[id].answer || "").toLowerCase();
            const ok = got === want;
            res[id] = ok;
            if (!ok) allOk = false;
        });
        setResults(res);
        setSubmitted(true);
        const clientAttemptId = telemetry.submit(values);
        if (typeof onAction === "function") {
            onAction("submit", { elementId, answer: values, clientAttemptId });
        }
    }

    function reset() {
        setValues({});
        setResults({});
        setSubmitted(false);
        if (typeof onAction === "function") onAction("retry", { elementId });
    }

    const isFilled = Object.keys(blanks).every((id) => (values[id] || "").trim().length > 0);

    return (
        <div style={{ background: "#1e293b", color: "#f8fafc", borderRadius: "24px", padding: "32px", boxShadow: "0 20px 25px -5px rgba(0, 0, 0, 0.3)", border: "1px solid #334155" }}>
            <div style={{ display: "flex", justifyContent: "space-between", fontSize: "11px", color: "#94a3b8", marginBottom: "12px", textTransform: "uppercase", letterSpacing: "1px" }}>
                <span>{data.category || "Заполнение пропусков"}</span>
                <span style={{ color: "#818cf8" }}>Практика</span>
            </div>

            {cfg.showPrompt !== false && <><h2 style={{ fontSize: "18px", fontWeight: "bold", marginBottom: "8px", lineHeight: "1.4" }}>{data.title}</h2>
            <p style={{ fontSize: "13px", color: "#94a3b8", marginBottom: "20px" }}>{data.description}</p></>}

            <div style={{ backgroundColor: "#0b0f19", border: "1px solid #334155", borderRadius: "16px", padding: "16px", fontFamily: "monospace", fontSize: "13px", color: "#cbd5e1", marginBottom: "20px", whiteSpace: "pre-wrap", lineHeight: "1.7" }}>
                {(data.codeParts || []).map((part, i) => {
                    if (typeof part === "string") {
                        const segments = part.split(/__BLANK_(\d+)__/);
                        return segments.map((seg, j) => {
                            if (j % 2 === 1) {
                                const id = "BLANK_" + seg;
                                const isCorrect = results[id];
                                const showResult = submitted && cfg.showFeedback !== false;
                                const borderColor = !showResult ? "#334155" : isCorrect ? "#10b981" : "#f43f5e";
                                const bg = !showResult ? "#1e293b" : isCorrect ? "rgba(16, 185, 129, 0.1)" : "rgba(244, 63, 94, 0.1)";
                                const color = !showResult ? "#38bdf8" : isCorrect ? "#34d399" : "#fb7185";
                                return (
                                    <input key={`${i}-${j}`} type="text" value={values[id] || ""} disabled={submitted || cfg.selectionEnabled === false} onChange={(e) => setValue(id, e.target.value)}
                                        style={{ backgroundColor: bg, border: `1px solid ${borderColor}`, borderRadius: "8px", color, padding: "4px 8px", fontSize: "13px", fontFamily: "monospace", outline: "none", width: "110px", textAlign: "center", display: "inline-block", margin: "0 4px" }} />
                                );
                            }
                            return <span key={`${i}-${j}`}>{seg}</span>;
                        });
                    }
                    return null;
                })}
            </div>

            {!submitted && (
                <div style={{ display: "flex", flexDirection: "column", gap: "6px", marginBottom: "20px" }}>
                    {cfg.allowHint !== false && cfg.showHint !== false && <span style={{ fontSize: "12px", color: "#64748b", fontWeight: "bold" }}>💡 Подсказки:</span>}
                    {cfg.allowHint !== false && cfg.showHint !== false && Object.keys(blanks).map((k) => (
                        <span key={k} style={{ fontSize: "12px", color: "#94a3b8" }}>
                            • <strong style={{ color: "#cbd5e1" }}>{k}:</strong> {blanks[k].hint}
                        </span>
                    ))}
                </div>
            )}

            {!submitted ? (
                <button onClick={submit} disabled={!isFilled || cfg.selectionEnabled === false} style={{ width: "100%", padding: "16px", backgroundColor: isFilled ? "#6366f1" : "#334155", color: isFilled ? "#fff" : "#94a3b8", border: "none", borderRadius: "14px", fontSize: "15px", fontWeight: "bold", cursor: isFilled ? "pointer" : "not-allowed" }}>
                    Проверить код
                </button>
            ) : canRetry ? (
                <button onClick={reset} style={{ width: "100%", padding: "16px", backgroundColor: "#6366f1", color: "#fff", border: "none", borderRadius: "14px", fontSize: "15px", fontWeight: "bold", cursor: "pointer" }}>
                    Пройти заново
                </button>
            ) : null}
        </div>
    );
}