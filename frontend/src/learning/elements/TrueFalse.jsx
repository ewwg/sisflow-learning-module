import React from "react";
import RetryButton from "./RetryButton";
import HintBox from "./HintBox";
import ExerciseExplanation from "./ExerciseExplanation";
import useExerciseTelemetry from "./useExerciseTelemetry";

import { resolveExerciseBehavior, exerciseOptionsStyle } from "./behavior";
export default function TrueFalse({
    id,
    data,
    evaluation,
    behavior,
    attempts,
    onAction,
    telemetryContext = {},
}) {
    const prompt = data?.prompt ?? "";
    const trueLabel = data?.trueLabel ?? "Верно";
    const falseLabel = data?.falseLabel ?? "Неверно";
    const hint = data?.hint;

    const cfg = resolveExerciseBehavior(data, behavior);
    const telemetry = useExerciseTelemetry({ exerciseType: "true_false", elementId: id, data, behavior: cfg, attempts, evaluation, telemetryContext });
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

    function choose(value) {
        if (submitted || cfg.selectionEnabled === false) return;
        if (typeof onAction !== "function") return;
        telemetry.interact("option_select", value);
        const clientAttemptId = telemetry.submit(value);
        onAction("submit", { elementId: id, answer: value, clientAttemptId });
    }

    const options = [
        { value: "true", label: trueLabel },
        { value: "false", label: falseLabel },
    ];

    return (
        <section data-element-id={id} className="learning-single-choice">
            {showPrompt && prompt && (
                <div className="learning-single-choice__prompt">{prompt}</div>
            )}
            <div className="learning-single-choice__options" style={exerciseOptionsStyle(cfg, 2)}>
                {options.map((o) => {
                    const isChosen = submitted && evaluation.answer === o.value;
                    let className = "learning-single-choice__option";
                    if (isChosen) {
                        className += evaluation.correct
                            ? " is-correct"
                            : " is-wrong";
                    }
                    return (
                        <button
                            key={o.value}
                            type="button"
                            className={className}
                            disabled={submitted || cfg.selectionEnabled === false}
                            onClick={() => choose(o.value)}
                        >
                            <span className="learning-single-choice__marker">
                                {isChosen
                                    ? evaluation.correct
                                        ? "✓"
                                        : "✕"
                                    : ""}
                            </span>
                            <span>{o.label}</span>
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
