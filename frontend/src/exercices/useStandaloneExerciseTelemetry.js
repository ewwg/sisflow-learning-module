import { useRef, useState, useEffect, useCallback } from 'react';
import { trackActivityEvent } from '../lib/telemetry';

function makeId() {
  if (typeof crypto !== 'undefined' && typeof crypto.randomUUID === 'function') {
    return crypto.randomUUID();
  }
  return `standalone-ex-${Date.now()}-${Math.random().toString(16).slice(2)}`;
}

/** Shared exercise telemetry adapter for standalone Practice exercises. */
export function useStandaloneExerciseTelemetry(exercise, exerciseTypeOverride = null) {
  const startTime = useRef(Date.now());
  const attemptStartedAt = useRef(Date.now());
  const firstInteractionAt = useRef(null);
  const interactionCount = useRef(0);
  const answerChanges = useRef(0);
  const attemptsRef = useRef(0);
  const startedRef = useRef(false);
  const submittedRef = useRef(false);
  const renderedInstanceRef = useRef(null);
  const attemptIdRef = useRef(makeId());
  const taskInstanceIdRef = useRef(makeId());
  const [attempts, setAttempts] = useState(0);

  const exerciseId = exercise?.id ?? null;
  const courseId = exercise?.course_id ?? exercise?.courseId ?? null;
  const unitId = exercise?.unit_id ?? exercise?.unitId ?? null;
  const exerciseType = exerciseTypeOverride ?? exercise?.type ?? exercise?.exercise_type ?? 'legacy';
  const taskInstanceId = exercise?.task_instance_id ?? [courseId, unitId, exerciseId, taskInstanceIdRef.current].filter(Boolean).join(':');

  const emit = useCallback((eventType, payload = {}) => {
    trackActivityEvent(eventType, {
      task_id: exerciseId,
      task_instance_id: taskInstanceId,
      course_id: courseId,
      unit_id: unitId,
      exercise_id: exerciseId,
      exercise_type: exerciseType,
      client_attempt_id: attemptIdRef.current,
      context: {
        course_id: courseId,
        unit_id: unitId,
        exercise_id: exerciseId,
      },
      ...payload,
    });
  }, [exerciseId, taskInstanceId, courseId, unitId, exerciseType]);

  useEffect(() => {
    if (!exerciseId) return;

    const renderKey = `${exerciseId}:${taskInstanceId}`;
    if (renderedInstanceRef.current === renderKey) return;
    renderedInstanceRef.current = renderKey;

    startTime.current = Date.now();
    attemptStartedAt.current = Date.now();
    firstInteractionAt.current = null;
    interactionCount.current = 0;
    answerChanges.current = 0;
    attemptsRef.current = 0;
    startedRef.current = false;
    submittedRef.current = false;
    attemptIdRef.current = makeId();
    setAttempts(0);

    emit('exercise_rendered', { task_opened_at: new Date().toISOString() });
  }, [exerciseId, taskInstanceId, emit]); // One open event per rendered exercise instance.

  const trackStart = useCallback(() => {
    if (startedRef.current) return;
    startedRef.current = true;
    attemptStartedAt.current = Date.now();
    firstInteractionAt.current = null;
    interactionCount.current = 0;
    answerChanges.current = 0;
    submittedRef.current = false;
    emit('exercise_attempt_started', { attempt_number: attemptsRef.current + 1 });
  }, [emit]);

  const trackChange = useCallback((newValue) => {
    trackStart();
    interactionCount.current += 1;
    if (firstInteractionAt.current === null) firstInteractionAt.current = Date.now();
    emit('exercise_interaction', {
      interaction_type: 'answer_change',
      interaction_index: interactionCount.current,
      value: newValue ?? null,
    });
    answerChanges.current += 1;
    emit('exercise_answer_changed', {
      answer_changes: answerChanges.current,
      next_value: newValue ?? null,
    });
  }, [trackStart, emit]);

  const trackSubmit = useCallback((answer) => {
    if (submittedRef.current) return attemptsRef.current;
    trackStart();
    submittedRef.current = true;
    const attempt = attemptsRef.current + 1;
    attemptsRef.current = attempt;
    setAttempts(attempt);

    emit('exercise_response_submitted', {
      attempt_number: attempt,
      answer_summary: Array.isArray(answer)
        ? { type: 'array', count: answer.length }
        : answer && typeof answer === 'object'
          ? { type: 'object', count: Object.keys(answer).length }
          : { type: typeof answer },
      interaction_count: interactionCount.current,
      answer_changes: answerChanges.current,
      first_response_time_ms: firstInteractionAt.current === null ? null : Math.max(0, firstInteractionAt.current - attemptStartedAt.current),
      attempt_duration_ms: Math.max(0, Date.now() - attemptStartedAt.current),
      total_duration_ms: Math.max(0, Date.now() - startTime.current),
      submitted_at: new Date().toISOString(),
    });
    return attempt;
  }, [trackStart, emit]);

  const trackEvaluation = useCallback((isCorrect, answer) => {
    emit('exercise_answer_evaluated', {
      correct: Boolean(isCorrect),
      answer_summary: Array.isArray(answer)
        ? { type: 'array', count: answer.length }
        : answer && typeof answer === 'object'
          ? { type: 'object', count: Object.keys(answer).length }
          : { type: typeof answer },
      evaluated_at: new Date().toISOString(),
    });
  }, [emit]);

  const trackSkip = useCallback(() => {
    emit('exercise_skipped');
  }, [emit]);

  const getPayload = useCallback((passed) => {
    const behavior = exercise?.behavior || {};
    return {
      passed,
      time_spent_sec:
        behavior.track_time !== false
          ? Math.round((Date.now() - startTime.current) / 1000)
          : null,
      attempts:
        behavior.track_attempts !== false ? attemptsRef.current : null,
      client_attempt_id: attemptIdRef.current,
      task_instance_id: taskInstanceId,
      attempt_number: attemptsRef.current,
    };
  }, [exercise, taskInstanceId]);

  const trackRetry = useCallback(({ startAttempt = true } = {}) => {
    emit('exercise_retry_requested', { attempt_number: attemptsRef.current });
    startedRef.current = false;
    submittedRef.current = false;
    attemptIdRef.current = makeId();
    // Composite exercises that create a fresh task instance on retry let that
    // instance lifecycle emit exercise_attempt_started; don't start the old one.
    if (startAttempt) trackStart();
  }, [emit, trackStart]);

  const trackComplete = useCallback((payload = {}) => {
    emit('exercise_completed', payload);
  }, [emit]);

  return {
    trackStart,
    trackChange,
    trackSubmit,
    trackRetry,
    trackEvaluation,
    trackComplete,
    trackSkip,
    getPayload,
    attempts,
  };
}
