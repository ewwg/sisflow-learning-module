import React from "react";
import RetryButton from "./RetryButton";
import HintBox from "./HintBox";
import ExerciseExplanation from "./ExerciseExplanation";
import useExerciseTelemetry from "./useExerciseTelemetry";
import { resolveExerciseBehavior, exerciseOptionsStyle } from "./behavior";
export default function MultiChoice({
    id,
    data,
    evaluation,
    behavior,
    attempts,
    onAction,
    telemetryContext = {},
}) {
    const [selected, setSelected] = React.useState([]);

    const prompt = data?.prompt ?? "";
    const options = Array.isArray(data?.options) ? data.options : [];
    const hint = data?.hint;
    const expectedCount = Number(data?.expectedCount) || 0;
    const submitted = Boolean(evaluation);

    const cfg = resolveExerciseBehavior(data, behavior);
    const telemetry = useExerciseTelemetry({ exerciseType: "multi_choice", elementId: id, data, behavior: cfg, attempts, evaluation, telemetryContext });
    const showPrompt = cfg.showPrompt !== false;
    const showFeedback = cfg.showFeedback !== false;
    const allowHint = cfg.allowHint !== false && cfg.showHint !== false;
    const allowRetry = cfg.allowRetry !== false;
    const maxAttempts = Number(cfg.maxAttempts) || 0;
    const showRetry =
        cfg.showRetry !== false &&
        submitted &&
        !evaluation.correct &&
        allowRetry &&
        (maxAttempts === 0 || attempts < maxAttempts);

    React.useEffect(() => {
        if (!evaluation) {
            setSelected([]);
        }
    }, [evaluation]);

    function toggle(optionId) {
        if (submitted || cfg.selectionEnabled === false) return;
        const next = selected.includes(optionId)
            ? selected.filter((x) => x !== optionId)
            : [...selected, optionId];
        telemetry.change(selected, next);
        telemetry.interact("option_toggle", optionId);
        setSelected(next);
    }

    function submit() {
        if (submitted) return;
        if (typeof onAction !== "function") return;
        const clientAttemptId = telemetry.submit(selected);
        onAction("submit", { elementId: id, answer: selected, clientAttemptId });
    }

    const canSubmit = submitted
        ? false
        : expectedCount > 0
          ? selected.length === expectedCount
          : selected.length > 0;

    return (
        <section data-element-id={id} className="learning-single-choice">
            {showPrompt && prompt && (
                <div className="learning-single-choice__prompt">{prompt}</div>
            )}
            <div className="learning-single-choice__options" style={exerciseOptionsStyle(cfg, 2)}>
                {options.map((option) => {
                    const isChosen = selected.includes(option.id);
                    const isSubmittedChosen =
                        submitted &&
                        Array.isArray(evaluation.answer) &&
                        evaluation.answer.includes(option.id);

                    let className = "learning-single-choice__option";
                    if (isChosen && !submitted) className += " is-active";
                    if (isSubmittedChosen) {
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
                            onClick={() => toggle(option.id)}
                        >
                            <span className="learning-single-choice__marker">
                                {isChosen ? "✓" : ""}
                            </span>
                            <span>{option.label}</span>
                        </button>
                    );
                })}
            </div>
            {!submitted && (
                <>
                    <button
                        type="button"
                        className="learning-button learning-button--primary"
                        onClick={submit}
                        disabled={!canSubmit || cfg.selectionEnabled === false}
                    >
                        Проверить
                    </button>
                    {expectedCount > 0 && (
                        <div className="learning-single-choice__hint">
                            Выбрано {selected.length} из {expectedCount}
                        </div>
                    )}
                </>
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
