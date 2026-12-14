import React from "react";
import RetryButton from "./RetryButton";
import HintBox from "./HintBox";
import ExerciseExplanation from "./ExerciseExplanation";
import useExerciseTelemetry from "./useExerciseTelemetry";
import { resolveExerciseBehavior } from "./behavior";
export default function Ordering({
    id,
    data,
    evaluation,
    behavior,
    attempts,
    onAction,
    telemetryContext = {},
}) {
    const prompt = data?.prompt ?? "";
    const items = Array.isArray(data?.items) ? data.items : [];
    const hint = data?.hint;

    const cfg = resolveExerciseBehavior(data, behavior);
    const telemetry = useExerciseTelemetry({ exerciseType: "ordering", elementId: id, data, behavior: cfg, attempts, evaluation, telemetryContext });
    const showPrompt = cfg.showPrompt !== false;
    const showFeedback = cfg.showFeedback !== false;
    const allowHint = cfg.allowHint !== false && cfg.showHint !== false;
    const allowRetry = cfg.allowRetry !== false;
    const maxAttempts = Number(cfg.maxAttempts) || 0;

    const [order, setOrder] = React.useState(() => shuffle([...items]));
    const submitted = Boolean(evaluation);
    const showRetry =
        cfg.showRetry !== false &&
        submitted &&
        !evaluation.correct &&
        allowRetry &&
        (maxAttempts === 0 || attempts < maxAttempts);

    function move(from, to) {
        if (submitted || cfg.selectionEnabled === false || to < 0 || to >= order.length) return;
        const next = [...order];
        const [item] = next.splice(from, 1);
        next.splice(to, 0, item);
        telemetry.change(order.map((x) => x.id), next.map((x) => x.id));
        telemetry.interact("reorder", { from, to });
        setOrder(next);
    }

    function submit() {
        if (submitted) return;
        if (typeof onAction !== "function") return;
        const clientAttemptId = telemetry.submit(order.map((x) => x.id));
        onAction("submit", {
            elementId: id,
            answer: order.map((x) => x.id),
            clientAttemptId,
        });
    }

    return (
        <section data-element-id={id} className="learning-single-choice">
            {showPrompt && prompt && (
                <div className="learning-single-choice__prompt">{prompt}</div>
            )}
            <ol className="learning-ordering">
                {order.map((item, idx) => (
                    <li key={item.id} className="learning-ordering__item">
                        {item.src && (
                            <img
                                src={item.src}
                                alt=""
                                className="learning-ordering__img"
                            />
                        )}
                        <span className="learning-ordering__handle">⋮⋮</span>
                        <span className="learning-ordering__label">
                            {item.label}
                        </span>
                        {!submitted && (
                            <span className="learning-ordering__buttons">
                                <button
                                    type="button"
                                    onClick={() => move(idx, idx - 1)}
                                    disabled={cfg.selectionEnabled === false || idx === 0}
                                >
                                    ↑
                                </button>
                                <button
                                    type="button"
                                    onClick={() => move(idx, idx + 1)}
                                    disabled={cfg.selectionEnabled === false || idx === order.length - 1}
                                >
                                    ↓
                                </button>
                            </span>
                        )}
                    </li>
                ))}
            </ol>
            {!submitted && (
                <button
                    type="button"
                    className="learning-button learning-button--primary"
                    onClick={submit}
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

function shuffle(arr) {
    for (let i = arr.length - 1; i > 0; i--) {
        const j = Math.floor(Math.random() * (i + 1));
        [arr[i], arr[j]] = [arr[j], arr[i]];
    }
    return arr;
}
