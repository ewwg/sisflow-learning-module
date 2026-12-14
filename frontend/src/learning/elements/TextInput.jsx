import React from "react";
import RetryButton from "./RetryButton";
import HintBox from "./HintBox";
import ExerciseExplanation from "./ExerciseExplanation";
import useExerciseTelemetry from "./useExerciseTelemetry";
import { resolveExerciseBehavior } from "./behavior";
export default function TextInput({
    id,
    data,
    rows,
    evaluation,
    behavior,
    attempts,
    onAction,
    telemetryContext = {},
}) {
    const [value, setValue] = React.useState("");
    const prompt = data?.prompt ?? "";
    const placeholder = data?.placeholder ?? "";
    const rowCount = Number(rows ?? data?.rows) || 4;
    const hint = data?.hint;

    const cfg = resolveExerciseBehavior(data, behavior);
    const telemetry = useExerciseTelemetry({ exerciseType: "text_input", elementId: id, data, behavior: cfg, attempts, evaluation, telemetryContext });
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

    function submit() {
        if (submitted || cfg.selectionEnabled === false || value.trim() === "") return;
        if (typeof onAction !== "function") return;
        const clientAttemptId = telemetry.submit(value);
        onAction("submit", { elementId: id, answer: value, clientAttemptId });
    }

    return (
        <section data-element-id={id} className="learning-single-choice">
            {showPrompt && prompt && (
                <div className="learning-single-choice__prompt">{prompt}</div>
            )}
            <textarea
                rows={rowCount}
                value={value}
                onChange={(e) => { telemetry.interact("text_input", { length: e.target.value.length }); telemetry.change(value, e.target.value, { redact: true }); setValue(e.target.value); }}
                disabled={submitted || cfg.selectionEnabled === false}
                placeholder={placeholder}
                className="learning-textarea"
            />
            {!submitted && (
                <button
                    type="button"
                    className="learning-button learning-button--primary"
                    onClick={submit}
                    disabled={value.trim() === "" || cfg.selectionEnabled === false}
                >
                    Проверить
                </button>
            )}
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
