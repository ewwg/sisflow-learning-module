import React from "react";

export default function RetryButton({ id, onAction, label = "Попробовать снова" }) {
    if (typeof onAction !== "function") return null;

    return (
        <button
            type="button"
            className="learning-button learning-button--secondary"
            onClick={() => onAction("retry", { elementId: id })}
        >
            {label}
        </button>
    );
}