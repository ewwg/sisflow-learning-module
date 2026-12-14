import React from "react";
import { trackActivityEvent } from "../../lib/telemetry";

function makeId() {
    if (typeof crypto !== "undefined" && typeof crypto.randomUUID === "function") return crypto.randomUUID();
    return `ex-${Date.now()}-${Math.random().toString(16).slice(2)}`;
}

function summarizeAnswer(answer) {
    if (typeof answer === "string") return { type: "string", length: answer.length };
    if (Array.isArray(answer)) return { type: "array", count: answer.length };
    if (answer && typeof answer === "object") return { type: "object", count: Object.keys(answer).length };
    return { type: typeof answer };
}

/** Shared, descriptive interaction telemetry for server-evaluated exercises. */
export default function useExerciseTelemetry({ exerciseType, elementId, data = {}, behavior = {}, attempts = 0, evaluation = null, telemetryContext = {} }) {
    const enabled = behavior.trackMetrics !== false && data.trackMetrics !== false;
    const courseId = telemetryContext.course_id ?? null;
    const unitId = telemetryContext.unit_id ?? null;
    const exerciseId = telemetryContext.exercise_id ?? data.exerciseId ?? null;
    const contentId = telemetryContext.content_id ?? null;
    const screenId = telemetryContext.screen_id ?? null;
    const taskId = String(data.taskId ?? data.exerciseId ?? exerciseId ?? elementId);
    // A task element ID is often intentionally reused by a course template.
    // A mount-scoped token makes every rendered instance unambiguous.
    const mountId = React.useRef(makeId()).current;
    const taskInstanceId = telemetryContext.task_instance_id ?? [courseId, unitId, exerciseId, elementId, mountId].filter(Boolean).join(":");
    const startedAt = React.useRef(Date.now());
    const taskOpenedPerf = React.useRef(typeof performance !== "undefined" ? performance.now() : Date.now());
    const startedPerf = React.useRef(taskOpenedPerf.current);
    const firstInteraction = React.useRef(null);
    const interactionCount = React.useRef(0);
    const answerChanges = React.useRef(0);
    const focusChanges = React.useRef(0);
    const attemptId = React.useRef(makeId());
    const submitted = React.useRef(false);
    const hadEvaluation = React.useRef(Boolean(evaluation));
    const attemptStarted = React.useRef(false);
    const renderedTask = React.useRef(null);
    const behaviorVersionRef = React.useRef(behavior.behaviorVersion ?? null);
    behaviorVersionRef.current = behavior.behaviorVersion ?? null;
    const appliedBehaviorVersionRef = React.useRef(null);

    const emit = React.useCallback((type, payload = {}) => {
        if (!enabled) return;
        trackActivityEvent(type, {
            task_id: taskId,
            task_instance_id: taskInstanceId,
            course_id: courseId,
            unit_id: unitId,
            exercise_id: exerciseId,
            content_id: contentId,
            screen_id: screenId,
            context: {
                course_id: courseId,
                unit_id: unitId,
                exercise_id: exerciseId,
                content_id: contentId,
                screen_id: screenId,
            },
            element_id: elementId,
            exercise_type: exerciseType,
            behavior_version: behaviorVersionRef.current,
            client_attempt_id: attemptId.current,
            ...payload,
        });
    }, [enabled, taskId, taskInstanceId, elementId, exerciseType, courseId, unitId, exerciseId, contentId, screenId]);

    React.useEffect(() => {
        if (renderedTask.current === taskInstanceId) return;
        renderedTask.current = taskInstanceId;
        emit("exercise_rendered", { task_opened_at: new Date(startedAt.current).toISOString() });
    }, [emit, taskInstanceId]);

    // Record whether the browser tab containing the exercise is foregrounded.
    // This is deliberately not called viewport visibility: the hook has no
    // guaranteed DOM root and must not claim that pixels were actually seen.
    React.useEffect(() => {
        if (!enabled || typeof document === "undefined") return undefined;
        let lastVisible = null;
        const reportVisibility = () => {
            const visible = document.visibilityState === "visible";
            if (lastVisible === visible) return;
            lastVisible = visible;
            emit("exercise_tab_visibility_changed", {
                tab_visible: visible,
                document_visibility: document.visibilityState,
                observed_at: new Date().toISOString(),
            });
        };
        reportVisibility();
        document.addEventListener("visibilitychange", reportVisibility);
        return () => document.removeEventListener("visibilitychange", reportVisibility);
    }, [enabled, emit, taskInstanceId]);

    React.useEffect(() => {
        const version = behavior.behaviorVersion ?? null;
        const applicationKey = version ? `${taskInstanceId}:${version}` : null;
        if (!applicationKey || appliedBehaviorVersionRef.current === applicationKey) return;
        appliedBehaviorVersionRef.current = applicationKey;
        emit("exercise_behavior_applied", {
            behavior_version: version,
            effective_behavior: behavior,
            applied_at: new Date().toISOString(),
        });
    }, [behavior.behaviorVersion, behavior, emit, taskInstanceId]);

    React.useEffect(() => {
        const hasEvaluation = Boolean(evaluation);

        if (hasEvaluation) {
            hadEvaluation.current = true;
            attemptStarted.current = false;
            return;
        }

        // The first attempt must be represented just like every retry. The ref
        // also prevents duplicate events when StrictMode replays effects.
        if (!attemptStarted.current) {
            if (hadEvaluation.current) {
                submitted.current = false;
                firstInteraction.current = null;
                interactionCount.current = 0;
                answerChanges.current = 0;
                focusChanges.current = 0;
                attemptId.current = makeId();
                startedPerf.current = typeof performance !== "undefined" ? performance.now() : Date.now();
            }
            attemptStarted.current = true;
            emit("exercise_attempt_started", { attempt_number: attempts + 1 });
        }

        hadEvaluation.current = false;
    }, [evaluation, attempts, emit]);

    const interact = React.useCallback((interactionType, value) => {
        if (!enabled || submitted.current) return;
        const now = Date.now();
        const perfNow = typeof performance !== "undefined" ? performance.now() : now;
        interactionCount.current += 1;
        if (firstInteraction.current === null) {
            firstInteraction.current = perfNow;
            if (behavior.trackFirstResponse !== false) {
                emit("exercise_first_interaction", {
                    interaction_type: interactionType,
                    first_response_time_ms: Math.max(0, perfNow - startedPerf.current),
                });
            }
        }
        emit("exercise_interaction", {
            interaction_type: interactionType,
            interaction_index: interactionCount.current,
            value: value ?? null,
        });
    }, [enabled, emit, behavior.trackFirstResponse]);

    const change = React.useCallback((previous, next, { redact = false } = {}) => {
        if (previous !== undefined && previous !== next) {
            answerChanges.current += 1;
            if (behavior.trackAnswerChanges !== false) {
                emit("exercise_answer_changed", {
                    answer_changes: behavior.trackAnswerChanges === false ? null : answerChanges.current,
                    previous_value: redact ? summarizeAnswer(previous) : previous,
                    next_value: redact ? summarizeAnswer(next) : next,
                });
            }
        }
    }, [behavior.trackAnswerChanges, emit]);

    const submit = React.useCallback((answer) => {
        if (submitted.current) return attemptId.current;
        if (!enabled) {
            submitted.current = true;
            return attemptId.current;
        }
        interact("submit", summarizeAnswer(answer));
        submitted.current = true;
        const now = typeof performance !== "undefined" ? performance.now() : Date.now();
        emit("exercise_response_submitted", {
            answer_summary: summarizeAnswer(answer),
            attempt_number: attempts + 1,
            interaction_count: interactionCount.current,
            answer_changes: behavior.trackAnswerChanges === false ? null : answerChanges.current,
            first_response_time_ms: behavior.trackFirstResponse === false || firstInteraction.current === null ? null : Math.round(firstInteraction.current - startedPerf.current),
            attempt_duration_ms: behavior.trackAttemptTime === false ? null : Math.round(Math.max(0, now - startedPerf.current)),
            total_duration_ms: behavior.trackAttemptTime === false ? null : Math.round(Math.max(0, now - taskOpenedPerf.current)),
            submitted_at: new Date().toISOString(),
        });
        return attemptId.current;
    }, [enabled, emit, interact, attempts, behavior.trackFirstResponse, behavior.trackAttemptTime]);

    React.useEffect(() => {
        if (!enabled || behavior.trackFocusChanges === false || typeof window === "undefined") return undefined;
        const onFocus = (event) => {
            focusChanges.current += 1;
            emit("exercise_focus_changed", { focus_change_count: focusChanges.current, focus_state: event.type === "focus" ? "focused" : "blurred" });
        };
        window.addEventListener("blur", onFocus);
        window.addEventListener("focus", onFocus);
        return () => {
            window.removeEventListener("blur", onFocus);
            window.removeEventListener("focus", onFocus);
        };
    }, [enabled, behavior.trackFocusChanges, emit]);

    return { interact, change, submit };
}
