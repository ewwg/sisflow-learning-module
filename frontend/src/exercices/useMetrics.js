import { useRef, useState, useEffect, useCallback } from 'react';
import { trackEvent, trackActivityEvent } from '../lib/telemetry';

function makeId() {
  if (typeof crypto !== 'undefined' && typeof crypto.randomUUID === 'function') {
    return crypto.randomUUID();
  }
  return `legacy-ex-${Date.now()}-${Math.random().toString(16).slice(2)}`;
}

/**
 * Compatibility telemetry for the older exercise renderers.
 * Keeps legacy event names during migration while also emitting the shared
 * exercise_* contract used by attempt reports.
 */
export function useMetrics(exercise) {
  const startTime = useRef(Date.now());
  const attemptsRef = useRef(0);
  const startedRef = useRef(false);
  const openedExerciseIdRef = useRef(null);
  const renderedInstanceRef = useRef(null);
  const attemptIdRef = useRef(makeId());
  const taskInstanceIdRef = useRef(makeId());
  const [attempts, setAttempts] = useState(0);

  const exerciseId = exercise?.id ?? null;
  const courseId = exercise?.course_id ?? exercise?.courseId ?? null;
  const unitId = exercise?.unit_id ?? exercise?.unitId ?? null;
  const exerciseType = exercise?.type ?? exercise?.exercise_type ?? 'legacy';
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
    attemptsRef.current = 0;
    startedRef.current = false;
    attemptIdRef.current = makeId();
    setAttempts(0);

    // Keep the old open/render events for existing history consumers.
    if (openedExerciseIdRef.current !== exerciseId) {
      openedExerciseIdRef.current = exerciseId;
      trackEvent('exercise_opened', exerciseId);
    }

    emit('exercise_rendered', { task_opened_at: new Date().toISOString() });
  }, [exerciseId, taskInstanceId, emit]); // One open event per rendered exercise instance.

  const trackStart = useCallback(() => {
    if (startedRef.current) return;
    startedRef.current = true;
    emit('exercise_attempt_started', { attempt_number: attemptsRef.current + 1 });
    trackEvent('exercise_started', exerciseId);
  }, [emit, exerciseId]);

  const trackChange = useCallback((newValue) => {
    trackStart();
    emit('exercise_interaction', {
      interaction_type: 'answer_change',
      value: newValue ?? null,
    });
    emit('exercise_answer_changed', { next_value: newValue ?? null });
    trackEvent('answer_changed', exerciseId, { value: newValue });
  }, [trackStart, emit, exerciseId]);

  const trackSubmit = useCallback((answer) => {
    trackStart();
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
      submitted_at: new Date().toISOString(),
    });
    trackEvent('answer_submitted', exerciseId, { answer, attempt });
    return attempt;
  }, [trackStart, emit, exerciseId]);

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
    trackEvent('answer_evaluated', exerciseId, {
      correct: isCorrect,
      answer,
    });
  }, [emit, exerciseId]);

  const trackSkip = useCallback(() => {
    emit('exercise_skipped');
    trackEvent('exercise_skipped', exerciseId);
  }, [emit, exerciseId]);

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
    };
  }, [exercise]);

  const trackRetry = useCallback(() => {
    trackEvent('answer_revised', exerciseId);
    startedRef.current = false;
    attemptIdRef.current = makeId();
  }, [exerciseId]);

  const trackComplete = useCallback((payload = {}) => {
    emit('exercise_completed', payload);
  }, [emit, exerciseId]);

  return {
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
