import React from "react";

export default function Button({ id, data, variant, disabled, onAction }) {
    // label может прийти из data (объект или строка) или напрямую
    const label =
        typeof data === "string"
            ? data
            : data?.label ?? "";

    if (!label.trim()) return null;

    const action = data?.action ?? "next";
    const isDisabled = Boolean(data?.disabled ?? disabled);
    const finalVariant = variant ?? data?.variant ?? "primary";

    function handleClick() {
        if (typeof onAction !== "function") return;
        onAction(action, { elementId: id });
    }

    return (
        <button
            type="button"
            data-element-id={id}
            className={`learning-button learning-button--${finalVariant}`}
            disabled={isDisabled}
            onClick={handleClick}
        >
            {label}
        </button>
    );
}