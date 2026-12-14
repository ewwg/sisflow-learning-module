import React from "react";
import RetryButton from "./RetryButton";
import HintBox from "./HintBox";
import ExerciseExplanation from "./ExerciseExplanation";
import useExerciseTelemetry from "./useExerciseTelemetry";
import { resolveExerciseBehavior } from "./behavior";
export default function Matching({
    id,
    data,
    evaluation,
    behavior,
    attempts,
    onAction,
    telemetryContext = {},
}) {
    const prompt = data?.prompt ?? "";
    const left = Array.isArray(data?.left) ? data.left : [];
    const right = Array.isArray(data?.right) ? data.right : [];
    const hint = data?.hint;

    const cfg = resolveExerciseBehavior(data, behavior);
    const telemetry = useExerciseTelemetry({ exerciseType: "matching", elementId: id, data, behavior: cfg, attempts, evaluation, telemetryContext });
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

    const [selectedLeft, setSelectedLeft] = React.useState(null);
    const [pairs, setPairs] = React.useState({});

    function pickLeft(leftId) {
        if (submitted || cfg.selectionEnabled === false) return;
        telemetry.interact("match_left", leftId);
        if (pairs[leftId]) {
            const next = { ...pairs };
            delete next[leftId];
            telemetry.change(pairs, next);
            setPairs(next);
            return;
        }
        setSelectedLeft(leftId);
    }

    function pickRight(rightId) {
        if (submitted || cfg.selectionEnabled === false || !selectedLeft) return;
        const nextPairs = { ...pairs, [selectedLeft]: rightId };
        telemetry.change(pairs, nextPairs);
        telemetry.interact("match_pair", { left: selectedLeft, right: rightId });
        setPairs(nextPairs);
        setSelectedLeft(null);
    }

    function submit() {
        if (submitted || cfg.selectionEnabled === false) return;
        if (typeof onAction !== "function") return;
        const clientAttemptId = telemetry.submit(pairs);
        onAction("submit", { elementId: id, answer: pairs, clientAttemptId });
    }

    return (
        <section data-element-id={id} className="learning-single-choice">
            {showPrompt && prompt && (
                <div className="learning-single-choice__prompt">{prompt}</div>
            )}
            <div className="learning-matching">
                <div className="learning-matching__col">
                    {left.map((item) => {
                        const paired = pairs[item.id];
                        const active = selectedLeft === item.id;
                        return (
                            <button
                                key={item.id}
                                type="button"
                                className={`learning-matching__item ${
                                    active ? "is-active" : ""
                                } ${paired ? "is-paired" : ""}`}
                                onClick={() => pickLeft(item.id)}
                                disabled={submitted || cfg.selectionEnabled === false}
                            >
                                {item.label}
                                {paired && (
                                    <span className="learning-matching__link">
                                        →
                                    </span>
                                )}
                            </button>
                        );
                    })}
                </div>
                <div className="learning-matching__col">
                    {right.map((item) => {
                        const usedBy = Object.entries(pairs).find(
                            ([, r]) => r === item.id
                        );
                        return (
                            <button
                                key={item.id}
                                type="button"
                                className={`learning-matching__item ${
                                    usedBy ? "is-paired" : ""
                                }`}
                                onClick={() => pickRight(item.id)}
                                disabled={submitted || cfg.selectionEnabled === false || !selectedLeft}
                            >
                                {item.label}
                            </button>
                        );
                    })}
                </div>
            </div>
            {!submitted && (
                <button
                    type="button"
                    className="learning-button learning-button--primary"
                    onClick={submit}
                    disabled={Object.keys(pairs).length !== left.length || cfg.selectionEnabled === false}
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
                    {evaluation.correct
                        ? "Правильно"
                        : `Верно на ${Math.round(
                              (evaluation.partialCredit || 0) * 100
                          )}%`}
                </div>
            )}
            <ExerciseExplanation evaluation={evaluation} data={data} behavior={cfg} />
            {showRetry && <RetryButton id={id} onAction={onAction} />}
{allowHint && <HintBox hint={data?.hint} submitted={submitted} elementId={id} onAction={onAction} />}
        </section>
    );
}
