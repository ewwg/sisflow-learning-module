import React from "react";
import RetryButton from "./RetryButton";
import HintBox from "./HintBox";
import ExerciseExplanation from "./ExerciseExplanation";
import useExerciseTelemetry from "./useExerciseTelemetry";
import { resolveExerciseBehavior, exerciseOptionsStyle } from "./behavior";
export default function ImageChoice({
    id,
    data,
    columns,
    evaluation,
    behavior,
    attempts,
    onAction,
    telemetryContext = {},
}) {
    const prompt = data?.prompt ?? "";
    const options = Array.isArray(data?.options) ? data.options : [];
    const cols = Number(columns ?? data?.columns) || 2;
    const hint = data?.hint;

    const cfg = resolveExerciseBehavior(data, behavior);
    const telemetry = useExerciseTelemetry({ exerciseType: "image_choice", elementId: id, data, behavior: cfg, attempts, evaluation, telemetryContext });
    const showPrompt = cfg.showPrompt !== false;
    const showFeedback = cfg.showFeedback !== false;
    const allowHint = cfg.allowHint !== false && cfg.showHint !== false;
    const allowRetry = cfg.allowRetry !== false;
    const maxAttempts = Number(cfg.maxAttempts) || 0;

    const submitted = Boolean(evaluation);
    const showRetry =
        cfg.showRetry !== false &&
        submitted &&
        !evaluation.correct &&
        allowRetry &&
        (maxAttempts === 0 || attempts < maxAttempts);

    function choose(optionId) {
        if (submitted || cfg.selectionEnabled === false) return;
        if (typeof onAction !== "function") return;
        telemetry.interact("option_select", optionId);
        const clientAttemptId = telemetry.submit(optionId);
        onAction("submit", { elementId: id, answer: optionId, clientAttemptId });
    }

    return (
        <section data-element-id={id} className="learning-single-choice">
            {showPrompt && prompt && (
                <div className="learning-single-choice__prompt">{prompt}</div>
            )}
            <div
                className="learning-image-choice"
                style={exerciseOptionsStyle({ ...cfg, layout: cfg.layout ?? "grid", columns: cfg.layout === "list" ? 1 : cols }, cols)}
            >
                {options.map((o) => {
                    const isChosen = submitted && evaluation.answer === o.id;
                    let className = "learning-image-choice__item";
                    if (isChosen) {
                        className += evaluation.correct
                            ? " is-correct"
                            : " is-wrong";
                    }
                    return (
                        <button
                            key={o.id}
                            type="button"
                            className={className}
                            onClick={() => choose(o.id)}
                            disabled={submitted}
                        >
                            <img src={o.src} alt={o.label ?? ""} />
                            {o.label && <span>{o.label}</span>}
                        </button>
                    );
                })}
            </div>
            {submitted && showFeedback && (
                <div
                    className={`learning-single-choice__feedback ${
                        evaluation.correct ? "is-correct" : "is-wrong"
                    }`}
                    role="status"
                >
                    {evaluation.correct ? "Правильно" : "Неверно"}
                </div>
            )}
            <ExerciseExplanation evaluation={evaluation} data={data} behavior={cfg} />
            {showRetry && <RetryButton id={id} onAction={onAction} />}
{allowHint && <HintBox hint={data?.hint} submitted={submitted} elementId={id} onAction={onAction} />}
        </section>
    );
}
