import React, { useState } from "react";

export default function HintBox({ hint, submitted, elementId, clientAttemptId, onAction }) {
    const [open, setOpen] = useState(false);
    if (!hint || submitted) return null;

    function toggleOpen() {
        const nextOpen = !open;
        setOpen(nextOpen);
        if (nextOpen && typeof onAction === "function") {
            onAction("hint", { elementId, clientAttemptId });
        }
    }

    return (
        <div className="learning-hint">
            <button
                type="button"
                className="learning-hint__toggle"
                onClick={toggleOpen}
            >
                <span className="learning-hint__icon">💡</span>
                <span>{open ? "Скрыть подсказку" : "Подсказка"}</span>
            </button>
            {open && (
                <div className="learning-hint__body">{hint}</div>
            )}
        </div>
    );
}