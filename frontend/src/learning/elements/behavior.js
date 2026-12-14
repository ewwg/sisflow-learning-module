/**
 * Resolve the common exercise behavior contract.
 * Authored element settings are defaults; backend runtime behavior always wins.
 * Only behavior fields are copied: task content and answer keys must never be
 * included in behavior-application telemetry.
 */
const BEHAVIOR_KEYS = [
    "layout", "columns", "selectionEnabled", "allowAnswerChange", "allowRetry",
    "allowHint", "allowSkip", "showRetry", "showHint", "showPrompt",
    "showFeedback", "showExplanation", "showWrongExplanation", "showBasis",
    "showWhyWrong", "showOptionLabels", "showOptionImages", "showPhoto",
    "showZoom", "autoSubmit", "confirmationRequired", "shuffleOptions",
    "maxAttempts", "maxHints", "prompt", "submitLabel", "confirmLabel",
    "retryLabel", "hintLabel", "attemptLimitLabel", "successMessage",
    "failureMessage", "trackMetrics", "trackFirstResponse", "trackAttemptTime",
    "trackAnswerChanges", "trackSelectionSequence", "trackFocusChanges",
    "photoHeight", "behaviorVersion",
];

export function resolveExerciseBehavior(data = {}, runtimeBehavior = {}) {
    const authored = data && typeof data.behavior === "object" && data.behavior !== null
        ? data.behavior
        : {};
    const result = {};
    for (const key of BEHAVIOR_KEYS) {
        if (authored[key] !== undefined) result[key] = authored[key];
        if (key !== "prompt" && data?.[key] !== undefined) result[key] = data[key];
        if (runtimeBehavior?.[key] !== undefined) result[key] = runtimeBehavior[key];
    }
    return result;
}

export function exerciseOptionsStyle(behavior, fallbackColumns = 2) {
    if (behavior?.layout !== "grid" && behavior?.layout !== "list" && behavior?.columns === undefined) {
        return undefined;
    }
    const raw = Number(behavior?.columns ?? fallbackColumns);
    const columns = Number.isFinite(raw) ? Math.max(1, Math.min(6, Math.trunc(raw))) : fallbackColumns;
    return {
        display: "grid",
        gridTemplateColumns: behavior?.layout === "list" ? "minmax(0, 1fr)" : `repeat(${columns}, minmax(0, 1fr))`,
    };
}
