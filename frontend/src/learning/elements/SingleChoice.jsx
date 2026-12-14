import React from "react";
import RetryButton from "./RetryButton";
import HintBox from "./HintBox";
import ExerciseExplanation from "./ExerciseExplanation";
import useExerciseTelemetry from "./useExerciseTelemetry";

import { resolveExerciseBehavior, exerciseOptionsStyle } from "./behavior";
export default function SingleChoice({
    id,
    data,
    evaluation,
    behavior,
    attempts,
    onAction,
    telemetryContext = {},
}) {
    const prompt = data?.prompt ?? "";
    const options = Array.isArray(data?.options) ? data.options : [];
    const hint = data?.hint;
    const layout = data?.layout ?? "vertical";

    const cfg = resolveExerciseBehavior(data, behavior);
    const telemetry = useExerciseTelemetry({ exerciseType: "single_choice", elementId: id, data, behavior: cfg, attempts, evaluation, telemetryContext });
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

    function handleSelect(option) {
        if (submitted || cfg.selectionEnabled === false) return;
        if (typeof onAction !== "function") return;
        telemetry.interact("option_select", option.id);
        const clientAttemptId = telemetry.submit(option.id);
        onAction("submit", { elementId: id, optionId: option.id, clientAttemptId });
    }

    return (
        <section
            data-element-id={id}
            className={`learning-single-choice learning-single-choice--${layout}`}
        >
            {showPrompt && prompt && (
                <div className="learning-single-choice__prompt">{prompt}</div>
            )}
            <div className="learning-single-choice__options" style={exerciseOptionsStyle(cfg, 2)}>
                {options.map((option) => {
                    const isChosen = submitted && evaluation.answer === option.id;
                    let className = "learning-single-choice__option";
                    if (isChosen) {
                        className += evaluation.correct
                            ? " is-correct"
                            : " is-wrong";
                    }
                    return (
                        <button
                            key={option.id}
                            type="button"
                            className={className}
                            disabled={submitted || cfg.selectionEnabled === false}
                            onClick={() => handleSelect(option)}
                        >
                            <span className="learning-single-choice__marker">
                                {isChosen
                                    ? evaluation.correct
                                        ? "✓"
                                        : "✕"
                                    : ""}
                            </span>
                            <span>{option.label}</span>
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
