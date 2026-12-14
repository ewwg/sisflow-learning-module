import React from "react";
import RetryButton from "./RetryButton";
import HintBox from "./HintBox";
import ExerciseExplanation from "./ExerciseExplanation";
import useExerciseTelemetry from "./useExerciseTelemetry";
import { resolveExerciseBehavior, exerciseOptionsStyle } from "./behavior";
export default function ImageHotspot({
    id,
    data,
    evaluation,
    behavior,
    attempts,
    onAction,
    telemetryContext = {},
}) {
    const [clicks, setClicks] = React.useState([]);
    const [selected, setSelected] = React.useState(null);
    const [showAnswer, setShowAnswer] = React.useState(false);
    const [hintLevel, setHintLevel] = React.useState(0);

    const prompt = data?.prompt ?? "";
    const src = data?.src;
    const alt = data?.alt ?? "";
    const hint = data?.hint;
    const highlights = Array.isArray(data?.highlights)
        ? data.highlights
        : data?.highlight
          ? [data.highlight]
          : [];
    const reasoning = Array.isArray(data?.reasoning) ? data.reasoning : [];
    const options = Array.isArray(data?.options) ? data.options : [];

    const cfg = resolveExerciseBehavior(data, behavior);
    const telemetry = useExerciseTelemetry({ exerciseType: "image_hotspot", elementId: id, data, behavior: cfg, attempts, evaluation, telemetryContext });
    const allowHint = cfg.allowHint !== false && cfg.showHint !== false;
    const allowSkip = cfg.allowSkip !== false;
    const allowRetry = cfg.allowRetry !== false;
    const maxAttempts = Number(cfg.maxAttempts) || 0;
    const showWhyWrong = cfg.showWhyWrong !== false;
    const showBasis = cfg.showBasis !== false;
    const successMessage = cfg.successMessage || "Молодец. Верно!";
    const showPrompt = cfg.showPrompt !== false;
    const showFeedback = cfg.showFeedback !== false;

    const hasOptions = options.length > 0;
    const submitted = Boolean(evaluation);
    const wrong = submitted && !evaluation.correct;
    const isMulti = !hasOptions && highlights.length > 1;

    const showRetry =
        cfg.showRetry !== false &&
        wrong && allowRetry && (maxAttempts === 0 || attempts < maxAttempts);

    React.useEffect(() => {
        if (!evaluation) {
            setClicks([]);
            setShowAnswer(false);
        }
    }, [evaluation]);

    function handlePhotoClick(e) {
        if (cfg.selectionEnabled === false) return;
        if (submitted || cfg.selectionEnabled === false || hasOptions) return;
        const rect = e.currentTarget.getBoundingClientRect();
        telemetry.interact("image_click", { x: (e.clientX - rect.left) / rect.width, y: (e.clientY - rect.top) / rect.height });
        const x = (e.clientX - rect.left) / rect.width;
        const y = (e.clientY - rect.top) / rect.height;

        if (isMulti) {
            const next = [...clicks, { x, y }];
            telemetry.change(clicks, next);
            setClicks(next);
        } else {
            const next = [{ x, y }];
            telemetry.change(clicks, next);
            setClicks(next);
        }
    }

    function removeClick(index) {
        if (submitted || cfg.selectionEnabled === false || hasOptions) return;
        const next = clicks.filter((_, i) => i !== index);
        telemetry.change(clicks, next);
        setClicks(next);
    }

    function clearClicks() {
        if (submitted || cfg.selectionEnabled === false) return;
        telemetry.change(clicks, []);
        setClicks([]);
    }

    function submit() {
        if (submitted) return;
        if (typeof onAction !== "function") return;

        if (hasOptions) {
            if (!selected) return;
            const clientAttemptId = telemetry.submit(selected);
            onAction("submit", { elementId: id, answer: selected, clientAttemptId });
        } else {
            if (clicks.length === 0) return;
            const answer = isMulti ? clicks : clicks[0];
            const clientAttemptId = telemetry.submit(answer);
            onAction("submit", { elementId: id, answer, clientAttemptId });
        }
    }

    function skip() {
        if (cfg.allowSkip === false || typeof onAction !== "function") return;
        telemetry.interact("skip", null);
        onAction("skip", { elementId: id });
    }

    function nextHint() {
        if (cfg.allowHint !== false && cfg.showHint !== false && hintLevel < reasoning.length) {
            telemetry.interact("hint_requested", hintLevel + 1);
            const nextLevel = hintLevel + 1;
            setHintLevel(nextLevel);
            if (typeof onAction === "function") {
                onAction("hint", { elementId: id, answer: nextLevel });
            }
        }
    }

    if (!src) {
        return (
            <section data-element-id={id} className="learning-single-choice">
                <div className="learning-single-choice__prompt">
                    Фото не загружено
                </div>
            </section>
        );
    }

    const canSubmit = hasOptions ? Boolean(selected) : clicks.length > 0;

    const showHighlights =
        highlights.length > 0 &&
        (hasOptions || (submitted && evaluation.correct) || showAnswer);

    return (
        <section data-element-id={id}>
            <div className="learning-hotspot-layout">
                <div className="learning-hotspot-layout__photo">
                    <div className="learning-hotspot">
                        <img
                            src={src}
                            alt={alt}
                            className="learning-hotspot__img"
                            onClick={handlePhotoClick}
                            draggable={false}
                        />

                        {showHighlights &&
                            highlights.map((h, idx) => (
                                <span
                                    key={`hl-${idx}`}
                                    className="learning-hotspot__highlight"
                                    style={{
                                        left: `${h.x * 100}%`,
                                        top: `${h.y * 100}%`,
                                        width: `${(h.w || 0) * 100}%`,
                                        height: `${(h.h || 0) * 100}%`,
                                    }}
                                />
                            ))}

                        {!hasOptions &&
                            clicks.map((c, idx) => (
                                <span
                                    key={`ck-${idx}`}
                                    className={`learning-hotspot__marker ${
                                        submitted
                                            ? evaluation.correct
                                                ? "is-correct"
                                                : "is-wrong"
                                            : "is-pending"
                                    }`}
                                    style={{
                                        left: `${c.x * 100}%`,
                                        top: `${c.y * 100}%`,
                                    }}
                                    onClick={(e) => {
                                        e.stopPropagation();
                                        removeClick(idx);
                                    }}
                                />
                            ))}
                    </div>
                </div>

                <div className="learning-hotspot-layout__side">
                    {showPrompt && prompt && (
                        <div className="learning-single-choice__prompt">
                            {prompt}
                        </div>
                    )}

                    {isMulti && !submitted && clicks.length > 0 && (
                        <div className="learning-hotspot__counter">
                            Отмечено: {clicks.length}
                        </div>
                    )}

                    {hasOptions && (
                        <div className="learning-single-choice__options" style={exerciseOptionsStyle(cfg, 2)}>
                            {options.map((option) => {
                                const isChosen = selected === option.id;
                                const isSubmittedChosen =
                                    submitted &&
                                    evaluation.answer === option.id;

                                let className = "learning-single-choice__option";
                                if (isChosen && !submitted)
                                    className += " is-active";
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
                                        onClick={() => { telemetry.interact("option_select", option.id); setSelected(option.id); }}
                                    >
                                        <span className="learning-single-choice__marker">
                                            {isChosen ? "✓" : ""}
                                        </span>
                                        <span>{option.label}</span>
                                    </button>
                                );
                            })}
                        </div>
                    )}

                    {submitted && showFeedback && evaluation.correct && (
                        <div
                            className="learning-single-choice__feedback is-correct"
                            role="status"
                        >
                            {successMessage}
                            {showBasis && evaluation.basis && (
                                <div className="learning-hotspot__basis">
                                    {evaluation.basis}
                                </div>
                            )}
                        </div>
                    )}

                    {submitted && showFeedback && !evaluation.correct && (
                        <div
                            className="learning-single-choice__feedback is-wrong"
                            role="status"
                        >
                            Неверно
                            {showWhyWrong && evaluation.whyWrong && (
                                <div className="learning-hotspot__why">
                                    {evaluation.whyWrong}
                                </div>
                            )}
                        </div>
                    )}

                    {allowHint && reasoning.length > 0 && (
                        <div className="learning-hotspot__hints">
                            {hintLevel > 0 && (
                                <ol className="learning-hotspot__hint-list">
                                    {reasoning
                                        .slice(0, hintLevel)
                                        .map((step, idx) => (
                                            <li key={idx}>{step}</li>
                                        ))}
                                </ol>
                            )}
                            {hintLevel < reasoning.length && (
                                <button
                                    type="button"
                                    className="learning-button learning-button--secondary"
                                    onClick={nextHint}
                                >
                                    {hintLevel === 0
                                        ? "Подсказка"
                                        : `Подсказка ${hintLevel + 1} из ${reasoning.length}`}
                                </button>
                            )}
                        </div>
                    )}

{allowHint && <HintBox hint={data?.hint} submitted={submitted} elementId={id} onAction={onAction} />}

                    <ExerciseExplanation evaluation={evaluation} data={data} behavior={cfg} />

                    {!submitted && (
                        <div className="learning-hotspot__actions">
                            <button
                                type="button"
                                className="learning-button learning-button--primary"
                                onClick={submit}
                                disabled={!canSubmit || cfg.selectionEnabled === false}
                            >
                                Проверить
                            </button>
                            {!hasOptions && clicks.length > 0 && (
                                <button
                                    type="button"
                                    className="learning-button learning-button--secondary"
                                    onClick={clearClicks}
                                >
                                    Очистить
                                </button>
                            )}
                        </div>
                    )}

                    {showRetry && <RetryButton id={id} onAction={onAction} />}

                    {wrong && (
                        <div className="learning-hotspot__wrong-actions">
                            {!showAnswer && highlights.length > 0 && (
                                <button
                                    type="button"
                                    className="learning-button learning-button--secondary"
                                    onClick={() => setShowAnswer(true)}
                                >
                                    Показать правильный ответ
                                </button>
                            )}
                            {allowSkip && (
                                <button
                                    type="button"
                                    className="learning-hotspot__skip-link"
                                    onClick={skip}
                                >
                                    Пропустить задание
                                </button>
                            )}
                        </div>
                    )}
                </div>
            </div>
        </section>
    );
}
