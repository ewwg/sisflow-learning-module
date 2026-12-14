import React from "react";
import RetryButton from "./RetryButton";
import HintBox from "./HintBox";
import { trackActivityEvent } from "../../lib/telemetry";

function imageSource(value) {
    if (typeof value === "string") return value;
    if (!value || typeof value !== "object") return "";
    return value.src ?? value.url ?? value.image ?? "";
}

function shuffled(items) {
    const result = [...items];
    for (let i = result.length - 1; i > 0; i -= 1) {
        const j = Math.floor(Math.random() * (i + 1));
        [result[i], result[j]] = [result[j], result[i]];
    }
    return result;
}

/**
 * Photo-oriented single choice renderer for the main Learning Runtime.
 * The server remains authoritative: this component only submits a stable option ID.
 */
export default function PhotoSingleChoice({
    id,
    data = {},
    columns,
    evaluation,
    behavior,
    config = {},
    attempts = 0,
    onAction,
    telemetryContext = {},
}) {
    // Element-level properties provide the static defaults; server runtime
    // behavior has precedence and can change while the exercise is mounted.
    const cfg = { ...(config ?? {}), ...(behavior ?? {}) };
    const setting = (name, fallback) => cfg[name] ?? data[name] ?? fallback;
    const options = Array.isArray(data.options) ? data.options : [];
    const shuffleOptions = cfg.shuffleOptions ?? data.shuffleOptions ?? false;
    const optionsSignature = JSON.stringify(options);
    const stableOptions = React.useMemo(() => JSON.parse(optionsSignature), [optionsSignature]);
    const orderedOptions = React.useMemo(
        () => (shuffleOptions ? shuffled(stableOptions) : stableOptions),
        [stableOptions, shuffleOptions, data.taskId],
    );
    const [selectedOptionId, setSelectedOptionId] = React.useState(null);
    const [photoExpanded, setPhotoExpanded] = React.useState(false);
    const submitted = Boolean(evaluation);
    const mountIdRef = React.useRef(createAttemptId());
    const exerciseId = telemetryContext.exercise_id ?? data.exerciseId ?? null;
    const taskIdentity = telemetryContext.task_instance_id ?? [telemetryContext.course_id, telemetryContext.unit_id, exerciseId, id, mountIdRef.current].filter(Boolean).join(":");

    // Client telemetry supplements (does not duplicate) authoritative Learning Runtime events.
    const taskId = String(data.taskId ?? data.exerciseId ?? exerciseId ?? id);
    const behaviorVersion = cfg.behaviorVersion ?? data.behaviorVersion ?? null;
    const telemetryEnabled = cfg.trackMetrics !== false && data.trackMetrics !== false;
    const taskOpenedAtRef = React.useRef(Date.now());
    const taskOpenedPerfRef = React.useRef(typeof performance !== "undefined" ? performance.now() : Date.now());
    const attemptOpenedAtRef = React.useRef(Date.now());
    const attemptStartedPerfRef = React.useRef(typeof performance !== "undefined" ? performance.now() : Date.now());
    const firstInteractionAtRef = React.useRef(null);
    const firstInteractionPerfRef = React.useRef(null);
    const selectionSequenceRef = React.useRef([]);
    const answerChangesRef = React.useRef(0);
    const retryCountRef = React.useRef(0);
    const attemptIdRef = React.useRef(createAttemptId());
    const focusChangesRef = React.useRef(0);
    const renderedEventSentRef = React.useRef(false);
    const submissionInFlightRef = React.useRef(false);
    const [isSubmitting, setIsSubmitting] = React.useState(false);
    const taskIdentityRef = React.useRef(taskIdentity);

    const nowPerf = () => typeof performance !== "undefined" ? performance.now() : Date.now();
    const eventBase = () => ({
        task_id: taskId,
        task_instance_id: taskIdentity,
        course_id: telemetryContext.course_id ?? null,
        unit_id: telemetryContext.unit_id ?? null,
        exercise_id: exerciseId,
        content_id: telemetryContext.content_id ?? null,
        screen_id: telemetryContext.screen_id ?? null,
        context: {
            course_id: telemetryContext.course_id ?? null,
            unit_id: telemetryContext.unit_id ?? null,
            exercise_id: exerciseId,
            content_id: telemetryContext.content_id ?? null,
            screen_id: telemetryContext.screen_id ?? null,
        },
        element_id: id,
        client_attempt_id: attemptIdRef.current,
        behavior_version: behaviorVersion,
        component: "photo_single_choice",
        occurred_at: new Date().toISOString(),
    });
    const emit = (eventType, payload = {}) => {
        if (!telemetryEnabled) return;
        trackActivityEvent(eventType, { task_id: taskId, ...eventBase(), ...payload });
    };

    React.useEffect(() => {
        if (taskIdentityRef.current === taskIdentity) return;
        taskIdentityRef.current = taskIdentity;
        const openedAt = Date.now();
        const openedPerf = nowPerf();
        taskOpenedAtRef.current = openedAt;
        taskOpenedPerfRef.current = openedPerf;
        attemptOpenedAtRef.current = openedAt;
        attemptStartedPerfRef.current = openedPerf;
        firstInteractionAtRef.current = null;
        firstInteractionPerfRef.current = null;
        selectionSequenceRef.current = [];
        answerChangesRef.current = 0;
        retryCountRef.current = 0;
        attemptIdRef.current = createAttemptId();
        focusChangesRef.current = 0;
        renderedEventSentRef.current = false;
        submissionInFlightRef.current = false;
        setIsSubmitting(false);
        setSelectedOptionId(null);
    }, [taskIdentity]);

    // Runtime updates may replace the option set without changing task ID.
    // Keep a selection only while its stable option ID still exists.
    React.useEffect(() => {
        if (selectedOptionId == null) return;
        const stillExists = stableOptions.some((option) => String(option?.id) === String(selectedOptionId));
        if (!stillExists) {
            setSelectedOptionId(null);
        }
    }, [optionsSignature, selectedOptionId, stableOptions]);

    React.useEffect(() => {
        if (renderedEventSentRef.current) return;
        renderedEventSentRef.current = true;
        emit("photo_choice_rendered", {
            task_opened_at: new Date(taskOpenedAtRef.current).toISOString(),
        });
    }, [taskIdentity]);


    React.useEffect(() => {
        if (!telemetryEnabled || setting("trackFocusChanges", true) === false) return undefined;
        const handleFocusChange = (event) => {
            focusChangesRef.current += 1;
            emit("photo_choice_focus_changed", {
                focus_change_count: focusChangesRef.current,
                focus_state: event.type === "focus" ? "focused" : "blurred",
            });
        };
        window.addEventListener("blur", handleFocusChange);
        window.addEventListener("focus", handleFocusChange);
        return () => {
            window.removeEventListener("blur", handleFocusChange);
            window.removeEventListener("focus", handleFocusChange);
        };
    }, [taskIdentity, taskId, telemetryEnabled, setting("trackFocusChanges", true)]);

    const allowRetry = setting("allowRetry", true) !== false;
    const maxAttempts = Number(setting("maxAttempts", 0)) || 0;
    const showRetryButton = setting("showRetry", allowRetry) !== false && submitted && !evaluation.correct && allowRetry &&
        (maxAttempts === 0 || attempts < maxAttempts);
    // Photo choices use an explicit one-click check by default. Auto-submit is opt-in.
    const autoSubmit = setting("autoSubmit", false);
    const selectionEnabled = setting("selectionEnabled", true) !== false;
    const allowAnswerChange = setting("allowAnswerChange", true) !== false;
    const confirmationRequired = setting("confirmationRequired", false) === true;
    const showPhoto = setting("showPhoto", true) !== false;
    const showZoom = setting("showZoom", true) !== false;
    const zoomLabel = setting("zoomLabel", "Нажмите, чтобы увеличить");
    const zoomCloseLabel = setting("zoomCloseLabel", "Закрыть увеличенную фотографию");
    const configuredPhotoHeight = Number(setting("photoHeight", 0));
    const photoHeightStyle = Number.isFinite(configuredPhotoHeight) && configuredPhotoHeight > 0 && configuredPhotoHeight <= 1200
        ? { height: `${configuredPhotoHeight}px` } : undefined;
    const showPrompt = setting("showPrompt", true) !== false;
    const showOptionLabels = setting("showOptionLabels", true) !== false;
    const showOptionImages = setting("showOptionImages", true) !== false;
    const optionImageAspect = setting("optionImageAspect", "4 / 3");
    const optionImageFit = setting("optionImageFit", "contain");
    const requestedLayout = setting("layout", "grid");
    const layout = requestedLayout === "list" ? "list" : "grid";
    const columnCount = Math.max(1, Number(cfg.columns ?? columns ?? data.columns ?? 2) || 2);
    const photoAspect = setting("photoAspect", "4 / 3");
    const photoFit = setting("photoFit", "contain");
    const photoSrc = imageSource(data.photo);
    const photoAlt = data.photo?.alt ?? data.photoAlt ?? "";

    React.useEffect(() => {
        if (!photoExpanded) return undefined;
        const previousOverflow = document.body.style.overflow;
        document.body.style.overflow = "hidden";
        const onKeyDown = (event) => {
            if (event.key === "Escape") setPhotoExpanded(false);
        };
        window.addEventListener("keydown", onKeyDown);
        return () => {
            document.body.style.overflow = previousOverflow;
            window.removeEventListener("keydown", onKeyDown);
        };
    }, [photoExpanded]);
    const showFeedback = setting("showFeedback", true) !== false;
    const showExplanation = setting("showExplanation", false) === true;
    const showWrongExplanation = setting("showWrongExplanation", false) === true || setting("showWhyWrong", false) === true;
    const explanation = evaluation?.correct ? data.explanation : data.wrongExplanation ?? data.wrong_explanation;
    const showExplanationNow = submitted && (evaluation.correct ? showExplanation : showWrongExplanation);

    // Record the effective configuration each time the runtime changes it.
    // This makes server-driven behavior updates observable in the same activity
    // session as the attempt lifecycle and interaction telemetry.
    const effectiveBehaviorSignature = JSON.stringify({
        behavior_version: behaviorVersion,
        track_metrics: telemetryEnabled,
        auto_submit: autoSubmit,
        confirmation_required: confirmationRequired,
        layout,
        columns: columnCount,
        show_photo: showPhoto,
        show_zoom: showZoom,
        photo_height: configuredPhotoHeight || null,
        show_prompt: showPrompt,
        show_option_images: showOptionImages,
        show_option_labels: showOptionLabels,
        selection_enabled: selectionEnabled,
        allow_answer_change: allowAnswerChange,
        allow_retry: allowRetry,
        max_attempts: maxAttempts,
        attempt_limit_reached: maxAttempts > 0 && attempts >= maxAttempts,
        allow_hint: setting("allowHint", true) !== false && setting("showHint", true) !== false,
        show_feedback: showFeedback,
        show_explanation: showExplanation,
        show_wrong_explanation: showWrongExplanation,
        shuffle_options: shuffleOptions,
    });
    const previousBehaviorSignatureRef = React.useRef(null);
    React.useEffect(() => {
        if (previousBehaviorSignatureRef.current === effectiveBehaviorSignature) return;
        previousBehaviorSignatureRef.current = effectiveBehaviorSignature;
        emit("photo_choice_behavior_applied", {
            effective_behavior: JSON.parse(effectiveBehaviorSignature),
        });
    }, [taskIdentity, effectiveBehaviorSignature]);


    function registerInteraction() {
        if (firstInteractionAtRef.current !== null) return;
        const timestamp = Date.now();
        firstInteractionAtRef.current = timestamp;
        firstInteractionPerfRef.current = nowPerf();
        if (setting("trackFirstResponse", true) !== false) {
            emit("photo_choice_first_interaction", {
                first_interaction_at: new Date(timestamp).toISOString(),
                first_response_time_ms: Math.max(0, nowPerf() - attemptStartedPerfRef.current),
            });
        }
    }

    function submit(optionId) {
        if (submitted || submissionInFlightRef.current || typeof onAction !== "function" || optionId == null || optionId === "") return;
        submissionInFlightRef.current = true;
        setIsSubmitting(true);
        registerInteraction();
        const submittedAt = Date.now();
        const attemptDurationMs = Math.max(0, nowPerf() - attemptStartedPerfRef.current);
        const totalDurationMs = Math.max(0, nowPerf() - taskOpenedPerfRef.current);
        emit("photo_choice_response_submitted", {
            submitted_at: new Date(submittedAt).toISOString(),
            submission_delay_after_first_interaction_ms: firstInteractionPerfRef.current === null
                ? null : Math.max(0, nowPerf() - firstInteractionPerfRef.current),
            attempt_duration_ms: setting("trackAttemptTime", true) === false ? null : attemptDurationMs,
            total_duration_ms: setting("trackAttemptTime", true) === false ? null : totalDurationMs,
            attempt_number: retryCountRef.current + 1,
            retry_count: retryCountRef.current,
            answer_changes: setting("trackAnswerChanges", true) === false ? null : answerChangesRef.current,
            selection_sequence: setting("trackSelectionSequence", true) === false ? undefined : [...selectionSequenceRef.current],
            focus_change_count: setting("trackFocusChanges", true) === false ? null : focusChangesRef.current,
            selected_option_id: optionId,
        });
        try {
            Promise.resolve(onAction("submit", { elementId: id, answer: optionId, optionId, clientAttemptId: attemptIdRef.current }))
                .then((result) => {
                    if (result === false) {
                        submissionInFlightRef.current = false;
                        setIsSubmitting(false);
                    }
                })
                .catch(() => {
                    submissionInFlightRef.current = false;
                    setIsSubmitting(false);
                });
        } catch {
            submissionInFlightRef.current = false;
            setIsSubmitting(false);
        }
    }

    function choose(optionId) {
        if (submitted || !selectionEnabled || (selectedOptionId != null && !allowAnswerChange)) return;
        registerInteraction();
        if (selectionSequenceRef.current.length > 0 && selectionSequenceRef.current.at(-1) !== optionId) {
            answerChangesRef.current += 1;
            if (setting("trackAnswerChanges", true) !== false) {
                emit("photo_choice_answer_changed", {
                    answer_changes: answerChangesRef.current,
                    previous_option_id: selectionSequenceRef.current.at(-1),
                    selected_option_id: optionId,
                });
            }
        }
        selectionSequenceRef.current.push(optionId);
        setSelectedOptionId(optionId);
        if (autoSubmit && !confirmationRequired) submit(optionId);
    }

    function confirmSelection() {
        if (selectedOptionId == null || selectedOptionId === "" || submitted) return;
        // confirmationRequired means that selection must be explicitly submitted;
        // it is not a second confirmation step. One click performs one submission.
        submit(selectedOptionId);
    }

    const needsSubmitButton = !autoSubmit || confirmationRequired;

    return (
        <section data-element-id={id} className={`learning-single-choice learning-photo-single-choice learning-photo-single-choice--${layout}`} aria-busy={isSubmitting}>
            {showPrompt && data.prompt && (
                <div className="learning-single-choice__prompt">{data.prompt}</div>
            )}

            {showPhoto && photoSrc && (
                <figure className="learning-photo-single-choice__photo">
                    {showZoom ? (
                        <button
                            type="button"
                            className="learning-photo-single-choice__zoom"
                            onClick={() => setPhotoExpanded(true)}
                            aria-label={zoomLabel}
                            title={zoomLabel}
                        >
                            <img src={photoSrc} alt={photoAlt} style={{ aspectRatio: photoAspect, objectFit: photoFit, ...(photoHeightStyle ?? {}) }} />
                            <span className="learning-photo-single-choice__zoom-label">{zoomLabel}</span>
                        </button>
                    ) : (
                        <img className="learning-photo-single-choice__static-photo" src={photoSrc} alt={photoAlt} style={{ aspectRatio: photoAspect, objectFit: photoFit, ...(photoHeightStyle ?? {}) }} />
                    )}
                    {data.photoCaption && <figcaption>{data.photoCaption}</figcaption>}
                </figure>
            )}

            <div
                className="learning-image-choice learning-photo-single-choice__options"
                style={layout === "list" ? { gridTemplateColumns: "1fr" } : { gridTemplateColumns: `repeat(${columnCount}, minmax(0, 1fr))` }}
            >
                {orderedOptions.map((option) => {
                    const optionId = option?.id;
                    if (optionId == null || option.hidden === true) return null;
                    const optionImage = imageSource(option.image ?? option.src);
                    const isSelected = selectedOptionId === optionId || (submitted && evaluation.answer === optionId);
                    let className = "learning-image-choice__item";
                    if (isSelected) {
                        className += submitted
                            ? evaluation.correct ? " is-correct" : " is-wrong"
                            : " is-selected";
                    }
                    return (
                        <button
                            key={optionId}
                            type="button"
                            className={className}
                            onClick={() => choose(optionId)}
                            disabled={submitted || isSubmitting || option.disabled === true || !selectionEnabled || (selectedOptionId != null && !allowAnswerChange)}
                            aria-pressed={isSelected}
                            aria-label={option.ariaLabel ?? option.label ?? `Вариант ${String(optionId)}`}
                        >
                            {showOptionImages && optionImage && <img src={optionImage} alt={option.image?.alt ?? option.label ?? ""} style={{ aspectRatio: optionImageAspect, objectFit: optionImageFit }} />}
                            {showOptionLabels && option.label && <span>{option.label}</span>}
                        </button>
                    );
                })}
            </div>

            {needsSubmitButton && !submitted && (
                <button
                    type="button"
                    className="learning-button learning-button--primary"
                    onClick={confirmSelection}
                    disabled={selectedOptionId == null || selectedOptionId === "" || isSubmitting}
                >
                    {isSubmitting ? setting("submittingLabel", "Отправка…") : (confirmationRequired ? setting("confirmLabel", setting("submitLabel", "Проверить")) : setting("submitLabel", "Проверить"))}
                </button>
            )}

            {submitted && showFeedback && (
                <div className={`learning-single-choice__feedback ${evaluation.correct ? "is-correct" : "is-wrong"}`} role="status">
                    {evaluation.correct ? setting("correctLabel", "Правильно") : setting("incorrectLabel", "Неверно")}
                </div>
            )}
            {showExplanationNow && explanation && (
                <div className="learning-photo-single-choice__explanation" role="note">{explanation}</div>
            )}
            {submitted && !evaluation.correct && allowRetry && maxAttempts > 0 && attempts >= maxAttempts && (
                <div className="learning-single-choice__attempt-limit" role="status" aria-live="polite">
                    <strong>Попытки закончились</strong>
                    <span>{setting("attemptLimitLabel", `Ответ не засчитан: правильный вариант не был выбран за ${maxAttempts} ${maxAttempts === 1 ? "попытку" : maxAttempts < 5 ? "попытки" : "попыток"}. Можно перейти дальше и посмотреть разбор.`)}</span>
                </div>
            )}
            {showRetryButton && (
                <RetryButton
                    id={id}
                    label={setting("retryLabel", undefined)}
                    onAction={async (action, payload) => {
                        // Reset client attempt state only after the server accepts retry.
                        const result = await onAction?.(action, payload);
                        if (result === false) return;
                        retryCountRef.current += 1;
                        attemptIdRef.current = createAttemptId();
                        attemptOpenedAtRef.current = Date.now();
                        attemptStartedPerfRef.current = nowPerf();
                        submissionInFlightRef.current = false;
                        setIsSubmitting(false);
                        firstInteractionAtRef.current = null;
                        firstInteractionPerfRef.current = null;
                        selectionSequenceRef.current = [];
                        answerChangesRef.current = 0;
                        setSelectedOptionId(null);
                                    }}
                />
            )}
            {setting("allowHint", true) !== false && setting("showHint", true) !== false && <HintBox key={attemptIdRef.current} hint={data.hint} submitted={submitted} elementId={id} clientAttemptId={attemptIdRef.current} onAction={onAction} />}
            {photoExpanded && photoSrc && (
                <div
                    className="learning-photo-single-choice__lightbox"
                    role="dialog"
                    aria-modal="true"
                    aria-label="Увеличенная фотография"
                    onClick={() => setPhotoExpanded(false)}
                >
                    <button
                        type="button"
                        className="learning-photo-single-choice__lightbox-close"
                        onClick={() => setPhotoExpanded(false)}
                        aria-label={zoomCloseLabel}
                    >
                        ×
                    </button>
                    <img src={photoSrc} alt={photoAlt} onClick={(event) => event.stopPropagation()} />
                </div>
            )}
        </section>
    );
}


function createAttemptId() {
    if (typeof crypto !== "undefined" && typeof crypto.randomUUID === "function") {
        return crypto.randomUUID();
    }
    return `attempt-${Date.now()}-${Math.random().toString(16).slice(2)}`;
}
