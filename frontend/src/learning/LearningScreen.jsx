import React, { useEffect, useRef, useState } from "react";
import { useParams, useSearchParams } from "react-router-dom";


import ElementRenderer from "./ElementRenderer";
import FeedbackBanner from "./FeedbackBanner";
import { useLearning } from "../appshell/LearningContext";
import { apiFetch } from "../lib/api";
import { startActivitySession, flushActivityTelemetry, setTelemetryContext, trackActivityEvent } from "../lib/telemetry";
import "./styles/index.css";
import "./styles/report.css";


export default function LearningScreen() {
    const { id } = useParams();

    const [searchParams, setSearchParams] = useSearchParams();
    const currentUnitId = useRef(null);
    const jumpProcessed = useRef(null);   // ← добавить
    // Set before child exercise effects run: all component events are scoped to
    // the currently opened course, not merely to the longer-lived activity tab.
    setTelemetryContext({ course_id: id || null });

    const {
        setUnit: setGlobalUnit,
        setCourseID,
        setHeaderOverride,
    } = useLearning();

    const [screen, setScreen] = useState(null);
    const [evaluation, setEvaluation] = useState(null);
    const [behavior, setBehavior] = useState(null);
    const [feedback, setFeedback] = useState(null);
    const [attempts, setAttempts] = useState(0);
    const [assessment, setAssessment] = useState({ operations: [], totalAttempts: 0, totalCorrect: 0 });
    const [progress, setProgress] = useState({ units: [], completed: 0, skipped: 0, incomplete: 0, incorrect: 0, total: 0 });
    const [unit, setUnit] = useState(null);
    const [taskInstanceBinding, setTaskInstanceBinding] = useState(null);
    const [adaptivePending, setAdaptivePending] = useState(false);
    const [adaptiveChoice, setAdaptiveChoice] = useState(null);
    const [adaptiveNotice, setAdaptiveNotice] = useState(null);
    const [state, setState] = useState("active");
    const [loading, setLoading] = useState(true);
    const [error, setError] = useState(null);
    const [courseTree, setCourseTree] = useState(null);
    const [courseTreeLoaded, setCourseTreeLoaded] = useState(false);
    const trackedCourseRef = useRef(null);
    const trackedLearningLocationRef = useRef(null);
    const submittedExerciseAttemptRef = useRef(null);
    const completedExerciseAttemptsRef = useRef(new Set());

    const initialLoadDone = useRef(false);
    const targetUnit = searchParams.get("unit");
    // Governance launches the Runtime session before navigating here. Keep using
    // that exact session for reads/writes; activity telemetry keeps its own ID.
    const assignedRuntimeSessionID = searchParams.get("session_id");

    function applyResponse(data) {
        setScreen(data.screen ?? null);
        setEvaluation(data.evaluation ?? null);
        setBehavior(data.behavior ?? null);
        setFeedback(data.feedback ?? null);
        setAttempts(data.attempts ?? 0);
        setAssessment(data.assessment ?? { operations: [], totalAttempts: 0, totalCorrect: 0 });
        setProgress(data.progress ?? { units: [], completed: 0, skipped: 0, incomplete: 0, incorrect: 0, total: 0 });
        setUnit(data.unit ?? null);
        if (data.task_instance_id && data.unit?.id) {
            setTaskInstanceBinding({ id: data.task_instance_id, unitId: data.unit.id });
        }
        setState(data.state ?? "active");

        if (data.unit?.id && id) {
            localStorage.setItem(`sisflow_last_unit_${id}`, data.unit.id);
            currentUnitId.current = data.unit.id;
        }
    }

    // Общая телеметрия учебной навигации. События привязаны к activity-сессии,
    // а не к legacy learning session, используемой runtime для ответов.
    useEffect(() => {
        if (!id || trackedCourseRef.current === id) return;
        trackedCourseRef.current = id;
        trackedLearningLocationRef.current = null;
        trackActivityEvent("course_opened", {
            course_id: id,
            source: "learning_player",
            context: { course_id: id },
        });
    }, [id]);

    useEffect(() => {
        if (!id || !unit?.id || !screen?.id || !courseTreeLoaded) return;
        const locationKey = `${id}:${unit.id}:${screen.id}`;
        if (trackedLearningLocationRef.current === locationKey) return;
        trackedLearningLocationRef.current = locationKey;

        const treeUnit = courseTree?.units?.find((item) => item.id === unit.id) || {};
        const unitType = treeUnit.type || "unknown";
        const unitTitle = treeUnit.title || unit.title || unit.id;
        const common = {
            course_id: id,
            unit_id: unit.id,
            unit_type: unitType,
            unit_title: unitTitle,
            unit_index: unit.index ?? null,
            unit_total: unit.total ?? null,
            screen_id: screen.id,
            context: { course_id: id, unit_id: unit.id, screen_id: screen.id },
        };

        trackActivityEvent("learning_step_opened", common);
        if (unitType === "topic") trackActivityEvent("topic_opened", common);
        else if (unitType === "lesson") trackActivityEvent("lesson_opened", common);
        else if (unitType === "exercise") trackActivityEvent("learning_exercise_opened", common);
        else if (unitType === "module") trackActivityEvent("module_opened", common);

        const materials = Array.isArray(screen.materials) ? screen.materials : [];
        materials.forEach((material, index) => {
            trackActivityEvent("learning_material_opened", {
                ...common,
                material_id: material.id || null,
                material_type: material.type || null,
                material_title: material.title || null,
                material_asset: material.asset || null,
                material_index: index,
                context: { course_id: id, unit_id: unit.id, screen_id: screen.id, material_id: material.id || null },
            });
        });
    }, [id, unit, screen, courseTree, courseTreeLoaded]);

    // ─── 1. Загрузка / jump ──────────────────────────────────
    useEffect(() => {
        let cancelled = false;
        if (!id) return;

        // Если уже там — не прыгаем
        if (targetUnit && currentUnitId.current === targetUnit) return;
        if (targetUnit && jumpProcessed.current === targetUnit) return;

        setLoading(true);
        setError(null);

        const controller = new AbortController();
        const promise = startActivitySession().then((activitySessionId) => targetUnit
            ? apiFetch(`/api/v1/learning/${encodeURIComponent(id)}`, {
                method: "POST",
                headers: { "X-Session-Id": assignedRuntimeSessionID || activitySessionId },
                json: { action: "jump", elementId: "", answer: targetUnit },
                signal: controller.signal,
            })
            : apiFetch(`/api/v1/learning/${encodeURIComponent(id)}`, {
                headers: { "X-Session-Id": assignedRuntimeSessionID || activitySessionId },
                signal: controller.signal,
            }));

        promise
            .then((data) => {
                if (cancelled) return;
                applyResponse(data);
            })
            .catch((err) => {
                if (!cancelled) setError(err.message || "Не удалось загрузить урок");
            })
            .finally(() => {
                if (!cancelled) {
                    setLoading(false);
                    initialLoadDone.current = true;
                }
            });

        return () => {
            cancelled = true;
            controller.abort();
        };
        // eslint-disable-next-line react-hooks/exhaustive-deps
    }, [id, targetUnit, assignedRuntimeSessionID]);

    // ─── 2. Header override ──────────────────────────────────
    useEffect(() => {
        let cancelled = false;
        if (!id) return;
        setCourseID(id);
        setHeaderOverride(null);

        setCourseTreeLoaded(false);
        const controller = new AbortController();
        apiFetch(`/api/v1/course-tree/${encodeURIComponent(id)}`, {
            signal: controller.signal,
        })
            .then((tree) => {
                if (cancelled) return;
                setCourseTree(tree);
                setCourseTreeLoaded(true);
                setHeaderOverride({ title: tree?.title || id, badge: id });
            })
            .catch((err) => {
                if (cancelled || err?.name === "AbortError") return;
                setCourseTree(null);
                setCourseTreeLoaded(true);
                setHeaderOverride({ title: id, badge: id });
            });

        return () => {
            cancelled = true;
            controller.abort();
        };
    }, [id, setCourseID, setHeaderOverride]);

    // ─── 3. Прокидываем unit в контекст ──────────────────────
    useEffect(() => {
        if (unit) setGlobalUnit(unit);
    }, [unit, setGlobalUnit]);

    // ─── 4. Сброс при размонтировании ────────────────────────
    useEffect(() => {
        return () => {
            setGlobalUnit(null);
            setCourseID(null);
            setHeaderOverride(null);
        };
    }, [setGlobalUnit, setCourseID, setHeaderOverride]);

    async function launchAdaptiveTask(variantID = null, existingRequest = null) {
        const treeUnit = courseTree?.units?.find((item) => item.id === unit?.id);
        const conceptID = treeUnit?.learning?.concept_id;
        if (!conceptID || adaptivePending) return;

        setAdaptivePending(true);
        setAdaptiveNotice(null);
        setError(null);
        let adaptiveEventContext = null;
        try {
            const activitySessionId = await startActivitySession();
            await flushActivityTelemetry();
            const request = existingRequest || (() => {
                const id = globalThis.crypto?.randomUUID?.() || `sisflow-${Date.now()}-${Math.random().toString(16).slice(2)}`;
                const createdAt = new Date().toISOString();
                return {
                    event_id: `selection-${id}`,
                    task_event_id: `task-event-${id}`,
                    task_instance_id: `task-${id}`,
                    progression_mode: "ADVANCE",
                    seed: Math.floor(Math.random() * 4294967296),
                    created_at: createdAt,
                    now: createdAt,
                };
            })();
            const requestPayload = variantID ? { ...request, variant_id: variantID } : request;
            const eventContext = {
                course_id: id,
                unit_id: unit?.id ?? null,
                concept_id: conceptID,
                request_event_id: request.event_id,
                task_event_id: request.task_event_id,
                requested_task_instance_id: request.task_instance_id,
                selected_variant_id: variantID || null,
                progression_mode: request.progression_mode,
            };
            adaptiveEventContext = eventContext;
            trackActivityEvent("adaptive_task_requested", eventContext);
            void flushActivityTelemetry().catch((telemetryError) => {
                console.error("Could not flush adaptive task request telemetry:", telemetryError);
            });

            const data = await apiFetch(
                `/api/v1/learning-state/concepts/${encodeURIComponent(conceptID)}/next-task`,
                {
                    method: "POST",
                    headers: { "X-Session-Id": assignedRuntimeSessionID || activitySessionId },
                    json: requestPayload,
                }
            );

            if (data?.status === "variant_selection_required") {
                trackActivityEvent("adaptive_task_variant_selection_required", {
                    ...eventContext,
                    eligible_variant_ids: data.eligible_variant_ids || [],
                    selection_status: data.selection?.status ?? null,
                });
                void flushActivityTelemetry().catch((telemetryError) => {
                    console.error("Could not flush adaptive variant-selection telemetry:", telemetryError);
                });
                setAdaptiveChoice({ request, variantIDs: data.eligible_variant_ids || [] });
                setAdaptiveNotice("Для выбранного Evidence доступно несколько вариантов задания. Выбери один.");
                return;
            }
            if (data?.status !== "created" || !data.runtime) {
                trackActivityEvent("adaptive_task_not_created", {
                    ...eventContext,
                    response_status: data?.status || "unknown",
                    selection_status: data?.selection?.status ?? null,
                });
                void flushActivityTelemetry().catch((telemetryError) => {
                    console.error("Could not flush adaptive task response telemetry:", telemetryError);
                });
                setAdaptiveChoice(null);
                setAdaptiveNotice(`Адаптивное задание пока не создано: ${data?.status || "неизвестный статус"}.`);
                return;
            }

            const createdTaskInstanceID = data.task_instance?.id || data.runtime?.task_instance_id || null;
            trackActivityEvent("adaptive_task_created", {
                ...eventContext,
                selected_variant_id: data.variant?.id || variantID || null,
                task_instance_id: createdTaskInstanceID,
                course_id: data.course_id || id,
                exercise_id: data.exercise_id || data.runtime?.unit?.exerciseId || null,
                variant_id: data.variant?.id || variantID || null,
                runtime_unit_id: data.runtime?.unit?.id || null,
                history_sequence: data.history_record?.sequence ?? null,
            });
            applyResponse(data.runtime);
            void flushActivityTelemetry().catch((telemetryError) => {
                console.error("Could not flush adaptive task creation telemetry:", telemetryError);
            });
            setAdaptiveChoice(null);
            setAdaptiveNotice(null);
            if (data.runtime.unit?.id) {
                jumpProcessed.current = data.runtime.unit.id;
                const next = new URLSearchParams(searchParams);
                next.set("unit", data.runtime.unit.id);
                setSearchParams(next, { replace: true });
            }
        } catch (err) {
            trackActivityEvent("adaptive_task_failed", {
                ...(adaptiveEventContext || {}),
                course_id: id,
                unit_id: unit?.id ?? null,
                concept_id: courseTree?.units?.find((item) => item.id === unit?.id)?.learning?.concept_id ?? null,
                error: err?.message || "unknown error",
            });
            void flushActivityTelemetry().catch((telemetryError) => {
                console.error("Could not flush adaptive task failure telemetry:", telemetryError);
            });
            setAdaptiveNotice(err.message || "Не удалось запустить адаптивное задание");
        } finally {
            setAdaptivePending(false);
        }
    }

    async function handleAction(action, input = {}) {
        setError(null);
        // Snapshot the unit/evaluation before the Runtime response replaces them.
        const sourceUnit = unit;
        const sourceEvaluation = evaluation;
        const sourceScreen = screen;
        const sourceTaskInstanceId = taskInstanceBinding?.unitId === unit?.id ? taskInstanceBinding.id : null;
        try {
            const activitySessionId = await startActivitySession();
            await flushActivityTelemetry();
            const data = await apiFetch(
                `/api/v1/learning/${encodeURIComponent(id)}`,
                {
                    method: "POST",
                    headers: { "X-Session-Id": assignedRuntimeSessionID || activitySessionId },
                    json: {
                        action,
                        clientRequestId: input.clientRequestId || (globalThis.crypto?.randomUUID?.() ?? `req-${Date.now()}-${Math.random().toString(16).slice(2)}`),
                        clientAttemptId: input.clientAttemptId,
                        elementId: input.elementId,
                        optionId: input.optionId,
                        answer: input.answer,
                    },
                }
            );
            if (action === "submit" && input.clientAttemptId && sourceUnit?.id) {
                submittedExerciseAttemptRef.current = {
                    unitId: sourceUnit.id,
                    clientAttemptId: input.clientAttemptId,
                    attemptNumber: attempts + 1,
                };
            } else if ((action === "retry" || action === "skip") && submittedExerciseAttemptRef.current?.unitId === sourceUnit?.id) {
                submittedExerciseAttemptRef.current = null;
            }

            // An exercise is completed only when the learner successfully
            // advances from a correctly evaluated exercise. A correct answer
            // alone is not enough: the learner may still be reviewing feedback.
            const sourceUnitType = courseTree?.units?.find((item) => item.id === sourceUnit?.id)?.type ?? sourceUnit?.type;
            const submittedAttempt = submittedExerciseAttemptRef.current;
            if (
                (action === "next" || action === "finish_screen") &&
                sourceUnitType === "exercise" &&
                sourceEvaluation?.correct === true &&
                submittedAttempt?.unitId === sourceUnit.id
            ) {
                const completionKey = `${sourceUnit.id}:${submittedAttempt.clientAttemptId}`;
                if (!completedExerciseAttemptsRef.current.has(completionKey)) {
                    completedExerciseAttemptsRef.current.add(completionKey);
                    const exerciseElement = (sourceScreen?.elements ?? []).find((item) =>
                        ["single_choice", "multi_choice", "true_false", "text_input", "ordering", "matching", "image_choice", "image_hotspot"].includes(item?.type)
                    );
                    const exerciseId = sourceUnit.exerciseId ?? sourceUnit.id;
                    const taskInstanceId = sourceTaskInstanceId ?? `${id}:${sourceUnit.id}:${exerciseId}`;
                    trackActivityEvent("exercise_completed", {
                        course_id: id || null,
                        unit_id: sourceUnit.id,
                        exercise_id: exerciseId,
                        screen_id: sourceScreen?.id ?? sourceUnit.screenId ?? null,
                        task_id: String(exerciseElement?.properties?.data?.taskId ?? exerciseElement?.properties?.data?.exerciseId ?? exerciseId),
                        task_instance_id: taskInstanceId,
                        element_id: exerciseElement?.id ?? input.elementId ?? null,
                        exercise_type: exerciseElement?.properties?.data?.type ?? exerciseElement?.type ?? null,
                        client_attempt_id: submittedAttempt.clientAttemptId,
                        attempt_number: submittedAttempt.attemptNumber,
                        correct: true,
                        completion_trigger_action: action,
                        completed_at: new Date().toISOString(),
                        context: {
                            course_id: id || null,
                            unit_id: sourceUnit.id,
                            exercise_id: exerciseId,
                            screen_id: sourceScreen?.id ?? sourceUnit.screenId ?? null,
                        },
                    });
                    void flushActivityTelemetry().catch((telemetryError) => {
                        console.error("Could not flush exercise completion telemetry:", telemetryError);
                    });
                }
                submittedExerciseAttemptRef.current = null;
            }

            applyResponse(data);
            if (data.unit?.id) {
                jumpProcessed.current = data.unit.id;
            }
            // Синхронизируем URL с текущим unit
            if (data.unit?.id) {
                const current = searchParams.get("unit");
                if (current !== data.unit.id) {
                    const next = new URLSearchParams(searchParams);
                    next.set("unit", data.unit.id);
                    setSearchParams(next, { replace: true });
                }
            }
            return true;
        } catch (err) {
            setError(err.message || "Не удалось выполнить действие");
            return false;
        }
    }

    if (loading) {
        return <div className="learning-page__loading">Загрузка…</div>;
    }

    if (error) {
        return (
            <div className="learning-page">
                <div className="learning-page__error" role="alert">{error}</div>
            </div>
        );
    }

    if (state === "finished") {
        return (
            <div className="learning-page">
                <div className="learning-finished">
                    <div className="learning-finished__mark">✓</div>
                    <h1>Курс завершён</h1>
                    <p>Ты прошёл все задания курса.</p>
                    <LearningReportPanel courseId={id} sessionID={assignedRuntimeSessionID} />
                    {!assignedRuntimeSessionID && <button
                        type="button"
                        className="learning-button learning-button--primary"
                        onClick={() => handleAction("reset")}
                    >
                        Пройти заново
                    </button>}
                </div>
            </div>
        );
    }

    if (!screen) {
        return (
            <div className="learning-page">
                <div className="learning-page__error">Экран отсутствует.</div>
            </div>
        );
    }

    const layout = screen.layout ?? {};
    const elements = Array.isArray(screen.elements) ? screen.elements : [];
    const activeTreeUnit = courseTree?.units?.find((item) => item.id === unit?.id);
    const adaptiveLearningBinding = activeTreeUnit?.learning;
    const telemetryContext = {
        course_id: id || null,
        unit_id: unit?.id ?? null,
        exercise_id: unit?.exerciseId ?? null,
        content_id: unit?.contentId ?? null,
        screen_id: screen?.id ?? unit?.screenId ?? null,
        task_instance_id: taskInstanceBinding?.unitId === unit?.id ? taskInstanceBinding.id : null,
    };

    return (
        <div className="learning-page">
            {unit && unit.total > 0 && <ProgressBar unit={unit} />}
            <LearningReportPanel courseId={id} sessionID={assignedRuntimeSessionID} />
            <ProgressPanel progress={progress} />
            <AssessmentPanel assessment={assessment} />
            {adaptiveLearningBinding?.concept_id && (
                <section className="learning-adaptive-launch" aria-label="Адаптивное задание">
                    <button
                        type="button"
                        className="learning-button learning-button--secondary"
                        onClick={() => launchAdaptiveTask()}
                        disabled={adaptivePending}
                    >
                        {adaptivePending ? "Подбираю задание…" : "Подобрать адаптивное задание"}
                    </button>
                    {adaptiveNotice && <p role="status">{adaptiveNotice}</p>}
                    {adaptiveChoice?.variantIDs?.length > 0 && (
                        <div className="learning-adaptive-launch__choices">
                            {adaptiveChoice.variantIDs.map((variantID) => (
                                <button
                                    key={variantID}
                                    type="button"
                                    className="learning-button learning-button--secondary"
                                    onClick={() => launchAdaptiveTask(variantID, adaptiveChoice.request)}
                                    disabled={adaptivePending}
                                >
                                    {variantID}
                                </button>
                            ))}
                        </div>
                    )}
                </section>
            )}
            <div className="learning-page__inner">
                <FeedbackBanner feedback={feedback} onDismiss={() => setFeedback(null)} />
                <div className="learning-card" key={`${id ?? "course"}:${unit?.id ?? "unit"}:${screen?.id ?? "screen"}`}>
                    {shouldUseMediaSplit(layout, elements) ? (
                        <MediaSplitLayout
                            elements={elements}
                            evaluation={evaluation}
                            behavior={behavior}
                            attempts={attempts}
                            onAction={handleAction}
                            telemetryContext={telemetryContext}
                        />
                    ) : (
                        <div
                            className={getLayoutClassName(layout)}
                            style={getLayoutStyle(layout)}
                        >
                            <ElementRenderer
                                elements={elements}
                                evaluation={evaluation}
                                behavior={behavior}
                                attempts={attempts}
                                onAction={handleAction}
                                telemetryContext={telemetryContext}
                            />
                        </div>
                    )}
                </div>
            </div>
        </div>
    );
}


function LearningReportPanel({ courseId, sessionID }) {
    const [report, setReport] = useState(null);
    const [loadingReport, setLoadingReport] = useState(false);
    const [reportError, setReportError] = useState(null);

    async function loadReport() {
        setLoadingReport(true);
        setReportError(null);
        try {
            const activitySessionId = await startActivitySession();
            await flushActivityTelemetry();
            setReport(await apiFetch(
                `/api/v1/learning/${encodeURIComponent(courseId)}/report`,
                { headers: { "X-Session-Id": sessionID || activitySessionId } }
            ));
        } catch (error) {
            setReportError(error.message || "Не удалось сформировать отчёт");
        } finally {
            setLoadingReport(false);
        }
    }

    const taskStageLabels = {
        requested: "Запрошено",
        created_not_rendered: "Создано, но не показано",
        rendered_tab_not_foreground: "Отрендерено при неактивной вкладке",
        rendered_visibility_unobserved: "Видимость вкладки не измерена",
        tab_foreground_no_interaction: "Вкладка активна, взаимодействия нет",
        rendered: "Показано, попытка не начата",
        started: "Попытка начата, ответ не отправлен",
        submitted_waiting_evaluation: "Ответ отправлен, оценка не найдена",
        evaluated: "Оценено сервером",
        adaptive_task_failed: "Ошибка создания",
        adaptive_task_not_created: "Не создано",
        adaptive_task_variant_selection_required: "Ожидает выбора варианта",
    };

    const eventLabels = {
        screen_opened: "Открыт учебный экран",
        unit_context: "Контекст учебного шага",
        answer_submitted: "Ответ Евгении",
        mentoring_generated: "Реакция наставника",
        route_decided: "Решение о следующем шаге",
        screen_completed: "Шаг завершён",
        learner_action: "Действие Евгении",
        retry_used: "Повторная попытка",
        hint_used: "Подсказка",
        skip_used: "Пропуск шага",
        session_reset: "Начато повторное прохождение",
    };

    return (
        <section className="learning-report" aria-label="Отчёт прохождения">
            <button type="button" className="learning-button learning-button--secondary" onClick={loadReport} disabled={loadingReport}>
                {loadingReport ? "Формирую отчёт…" : report ? "Обновить отчёт прохождения" : "Отчёт прохождения"}
            </button>
            {reportError && <p className="learning-report__error" role="alert">{reportError}</p>}
            {report && (
                <div className="learning-report__body">
                    <h2>Полная траектория обучения</h2>
                    <div className={`learning-report__outcome ${report.passed ? "is-passed" : "is-not-passed"}`} role="status">
                        <strong>{report.passed ? "Критерии прохождения выполнены" : "Курс завершён, но критерии прохождения не выполнены"}</strong>
                        {report.passReason && <span>{report.passReason}</span>}
                    </div>
                    <div className="learning-report__summary">
                        <span>Событий: <strong>{report.summary.events}</strong></span>
                        <span>Шагов: <strong>{report.summary.unitsVisited}</strong></span>
                        <span>Ответов: <strong>{report.summary.answers}</strong></span>
                        <span>Верно: <strong>{report.summary.correctAnswers}</strong></span>
                        <span>Ошибок: <strong>{report.summary.incorrectAnswers}</strong></span>
                        <span>Переходов: <strong>{report.summary.routeDecisions}</strong></span>
                        <span>Событий упражнений: <strong>{report.summary.componentEvents ?? 0}</strong></span>
                        <span>Замеров попыток PhotoSingleChoice: <strong>{report.summary.photoChoiceAttempts ?? 0}</strong></span>
                    </div>
                    {report.telemetryIntegrity && (
                        <section className="learning-report__integrity">
                            <h3>Контроль качества телеметрии</h3>
                            <div className="learning-report__integrity-summary">
                                <span>Принято событий: <strong>{report.telemetryIntegrity.accepted_events ?? 0}</strong></span>
                                <span>Некорректных: <strong>{report.telemetryIntegrity.invalid_events ?? 0}</strong></span>
                                <span>Конфликтов: <strong>{report.telemetryIntegrity.conflicting_events ?? 0}</strong></span>
                                <span>Дубликатов: <strong>{report.telemetryIntegrity.duplicate_events ?? 0}</strong></span>
                            </div>
                            {report.telemetryIntegrity.by_reason && Object.keys(report.telemetryIntegrity.by_reason).length > 0 && (
                                <ul>{Object.entries(report.telemetryIntegrity.by_reason).map(([reason, count]) => <li key={reason}>{reason}: <strong>{count}</strong></li>)}</ul>
                            )}
                            {report.telemetryIntegrity.exercise_visibility && (
                                <div className="learning-report__visibility">
                                    <h4>Активность во время упражнений</h4>
                                    <div className="learning-report__integrity-summary">
                                        <span>Переключений состояния: <strong>{report.telemetryIntegrity.exercise_visibility.transitions ?? 0}</strong></span>
                                        <span>Завершённых видимых интервалов: <strong>{report.telemetryIntegrity.exercise_visibility.completed_visible_intervals ?? 0}</strong></span>
                                        <span>Видимых событий: <strong>{report.telemetryIntegrity.exercise_visibility.visible_events ?? 0}</strong></span>
                                        <span>Скрытых событий: <strong>{report.telemetryIntegrity.exercise_visibility.hidden_events ?? 0}</strong></span>
                                        <span>Активное время: <strong>{Math.round((report.telemetryIntegrity.exercise_visibility.completed_active_time_ms ?? 0) / 1000)} сек.</strong></span>
                                        <span>Некорректных событий видимости: <strong>{report.telemetryIntegrity.exercise_visibility.invalid_events ?? 0}</strong></span>
                                    </div>
                                    <p>Активное время считается только по закрытым интервалам «вкладка видима → вкладка скрыта»; незавершённый интервал не добавляется.</p>
                                </div>
                            )}
                        </section>
                    )}
                    {report.diagnostics?.length > 0 && (
                        <div className="learning-report__diagnostics">
                            <strong>Замечания системы</strong>
                            {report.diagnostics.map((item, index) => <p key={`${item.code}-${index}`}>{item.message}</p>)}
                        </div>
                    )}
                    {Array.isArray(report.taskLifecycle) && report.taskLifecycle.length > 0 && (
                        <section className="learning-report__task-lifecycle" aria-label="Жизненный цикл заданий">
                            <h3>Жизненный цикл заданий</h3>
                            <p>Рендер и активность вкладки фиксируются клиентом раздельно; факт оценки подтверждается серверным журналом. Запрос и создание показываются только при наличии событий адаптивного генератора.</p>
                            <div className="learning-report__task-stages">
                                {Object.entries(taskStageLabels).map(([stage, label]) => {
                                    const count = report.taskLifecycle.filter((task) => task.stage === stage).length;
                                    return count > 0 ? <span key={stage}>{label}: <strong>{count}</strong></span> : null;
                                })}
                            </div>
                            <div className="learning-report__task-list">
                                {report.taskLifecycle.map((task, index) => (
                                    <article key={`${task.task_key || task.task_instance_id || "task"}-${index}`}>
                                        <strong>{task.exercise_id || task.task_instance_id || task.task_key || `Задание ${index + 1}`}</strong>
                                        <span className={`learning-report__task-status is-${String(task.stage || "unknown").replace(/[^a-z0-9_-]/gi, "-")}`}>
                                            {taskStageLabels[task.stage] || task.stage || "Статус неизвестен"}
                                        </span>
                                        <small>{[task.course_id, task.unit_id, task.task_id, task.task_event_id].filter(Boolean).join(" · ")}</small>
                                        {task.adaptive_generation_status === "not_observed"
                                            ? <small>События адаптивного запроса/создания не зарегистрированы</small>
                                            : <small>Адаптивная генерация: {task.adaptive_generation_status}</small>}
                                        {task.failure_reason && <small>Причина: {task.failure_reason}</small>}
                                        {Array.isArray(task.client_attempt_ids) && task.client_attempt_ids.length > 0 && (
                                            <small>Попытки: {task.client_attempt_ids.join(", ")}</small>
                                        )}
                                    </article>
                                ))}
                            </div>
                        </section>
                    )}
                    <ol className="learning-report__timeline">
                        {(report.timeline ?? []).map((event) => (
                            <li key={`${event.index}-${event.type}`}>
                                <time>{event.at ? new Date(event.at).toLocaleString() : ""}</time>
                                <strong>{eventLabels[event.type] || event.type}</strong>
                                {event.unitTitle && <span>{event.unitTitle}</span>}
                                {event.type === "answer_submitted" && (
                                    <span>{event.payload?.correct ? "Правильно" : "Ошибка"} · {event.payload?.operation || "операция не указана"} · ответ: {JSON.stringify(event.payload?.answer ?? event.payload?.optionId ?? null)}</span>
                                )}
                                {event.type === "route_decided" && (
                                    <span>{event.payload?.fromUnitId} → {event.payload?.toUnitId || "завершение"} · {event.payload?.reason}</span>
                                )}
                                {event.type === "mentoring_generated" && <span>{event.payload?.kind}: {event.payload?.message}</span>}
                            </li>
                        ))}
                    </ol>
                    {(report.componentTelemetry?.length > 0 || report.photoChoiceAttempts?.length > 0) && (
                        <section className="learning-report__component-telemetry">
                            <h3>Телеметрия компонентов упражнений</h3>
                            <p>Наблюдения интерфейса и времени реакции. Метрики PhotoSingleChoice агрегируются отдельно; правильность ответа по-прежнему определяется сервером.</p>
                            <ul>
                                {(report.componentTelemetry ?? []).map((event) => (
                                    <li key={`${event.index}-${event.type}-${event.at}`}>
                                        <time>{event.at ? new Date(event.at).toLocaleTimeString() : ""}</time>
                                        <strong>{event.type}</strong>
                                        <span>{event.payload?.exercise_type || "photo_single_choice"} · {event.payload?.task_id || event.payload?.task_instance_id || ""} · {event.payload?.interaction_type || event.payload?.selected_option_id || ""}</span>
                                    </li>
                                ))}
                            </ul>
                            <h4>Агрегированные метрики попыток PhotoSingleChoice</h4>
                            <pre>{JSON.stringify(report.photoChoiceAttempts ?? [], null, 2)}</pre>
                        </section>
                    )}
                    <details className="learning-report__raw">
                        <summary>Полные данные отчёта (JSON)</summary>
                        <pre>{JSON.stringify(report, null, 2)}</pre>
                    </details>
                </div>
            )}
        </section>
    );
}

function ProgressPanel({ progress }) {
    const units = (progress?.units ?? []).filter((item) => item.status !== "not_started");
    const total = progress?.total ?? 0;
    if (total === 0) return null;

const statusLabels = {
    in_progress: "В процессе",
    completed: "Выполнено",
    skipped: "Пропущен",
    incomplete: "Без ответа",
    incorrect: "Есть ошибка",
};
    const pct = total > 0 ? Math.round(((progress.completed ?? 0) / total) * 100) : 0;

    return (
        <section className="learning-route" aria-label="Маршрут обучения">
            <div className="learning-route__heading">
                <strong>Маршрут обучения</strong>
              <span>{progress.completed ?? 0} из {total} этапов выполнено</span>
            </div>

{(progress.incomplete > 0 ||
  progress.incorrect > 0 ||
  progress.skipped > 0) && (
    <div className="learning-route__outcomes" aria-live="polite">
        {progress.incomplete > 0 && (
            <span>Без ответа: {progress.incomplete}</span>
        )}
        {progress.incorrect > 0 && (
            <span>С ошибкой: {progress.incorrect}</span>
        )}
        {progress.skipped > 0 && (
            <span>Пропущено: {progress.skipped}</span>
        )}
    </div>
)}





            <div className="learning-route__track">
                <div className="learning-route__fill" style={{ width: `${pct}%` }} />
            </div>
            {units.length > 0 && (
                <div className="learning-route__items">
                    {units.map((item) => (
                        <div className="learning-route__item" key={item.unitId}>
                            <span>{item.title || item.unitId}</span>
                            <span>{statusLabels[item.status] || item.status}</span>
                            {item.attempts > 0 && <small>{item.correct} верно / {item.attempts} попыток</small>}
                        </div>
                    ))}
                </div>
            )}
            {progress.lastDecision && (
                <p className="learning-route__decision">
                    Последний переход: {progress.lastDecision.reason === "answer_correct" ? "правильный ответ" : progress.lastDecision.reason === "answer_incorrect" ? "ответ с ошибкой" : progress.lastDecision.reason === "forced_next" ? "пропуск этапа" : progress.lastDecision.reason === "course_finished" ? "завершение курса" : "переход по маршруту"}
                </p>
            )}
        </section>
    );
}

function AssessmentPanel({ assessment }) {
    const operations = assessment?.operations ?? [];
    if (operations.length === 0) return null;

    const labels = {
        identify_features: "Выделение признаков",
        recognize: "Распознавание",
        differentiate: "Различение",
        compare: "Сравнение",
        classify: "Классификация",
        explain: "Объяснение",
        describe: "Описание",
        transfer: "Перенос навыка",
    };
    const levels = {
        introduced: "Первые свидетельства",
        developing: "В развитии",
        proficient: "Уверенное выполнение",
        not_assessed: "Не оценивалось",
    };

    return (
        <section className="learning-assessment" aria-label="Оценка освоения операций">
            <div className="learning-assessment__heading">
                <strong>Освоение операций</strong>
                <span>{assessment.totalCorrect} / {assessment.totalAttempts} верных ответов</span>
            </div>
            <div className="learning-assessment__items">
                {operations.map((item) => (
                    <div className="learning-assessment__item" key={item.operation}>
                        <div className="learning-assessment__row">
                            <span>{labels[item.operation] || item.operation}</span>
                            <strong>{levels[item.level] || item.level}</strong>
                        </div>
                        <div className="learning-assessment__meta">
                            {item.correct} верно из {item.attempts}; упражнений: {item.exerciseCount}
                        </div>
                        <div className="learning-assessment__track">
                            <div className="learning-assessment__fill" style={{ width: `${Math.round(item.accuracy * 100)}%` }} />
                        </div>
                    </div>
                ))}
            </div>
            <p className="learning-assessment__note">
                Уровень оценивается по попыткам на разных упражнениях. «Освоено» пока не присваивается: для этого ещё нужны проверки самостоятельности и переноса навыка.
            </p>
        </section>
    );
}

function ProgressBar({ unit }) {
    const pct = Math.min(100, (unit.index / unit.total) * 100);
    return (
        <div className="learning-progress">
            <div className="learning-progress__inner">
                <div className="learning-progress__row">
                    <span className="learning-progress__module">
                        {unit.title || `Шаг ${unit.index}`}
                    </span>
                    <span className="learning-progress__counter">
                        {unit.index} / {unit.total}
                    </span>
                </div>
                <div className="learning-progress__track">
                    <div
                        className="learning-progress__fill"
                        style={{ width: `${pct}%` }}
                        title={`${unit.index} из ${unit.total}`}
                    />
                </div>
            </div>
        </div>
    );
}

function shouldUseMediaSplit(layout, elements) {
    if (!elements || elements.length === 0) return false;
    if (layout?.type === "media-split") return true;

    const imageEl = elements.find((el) => el.type === "image");
    if (!imageEl) return false;

    const imgSrc =
        imageEl.props?.src ||
        imageEl.src ||
        imageEl.data?.src ||
        (typeof imageEl.props === "string" ? imageEl.props : null);

    if (!imgSrc || typeof imgSrc !== "string" || imgSrc.length < 3) {
        return false;
    }

    const textBlocks = elements.filter(
        (el) => el.type === "text" || el.type === "heading"
    );
    if (textBlocks.length < 2) return false;

    const hasContent = textBlocks.some((el) => {
        const t =
            el.props?.text ||
            el.props?.markdown ||
            el.text ||
            el.markdown ||
            el.data?.text;
        return typeof t === "string" && t.trim().length > 0;
    });

    return hasContent;
}

function MediaSplitLayout({ elements, evaluation, behavior, attempts, onAction, telemetryContext }) {
    const imageIndex = elements.findIndex((el) => el.type === "image");
    const media = imageIndex >= 0 ? [elements[imageIndex]] : [];
    const content = elements.filter((_, i) => i !== imageIndex);

    const passProps = { evaluation, behavior, attempts, onAction, telemetryContext };

    return (
        <div className="learning-media-split">
            {media.length > 0 && (
                <div className="learning-media-split__media">
                    <ElementRenderer elements={media} {...passProps} />
                </div>
            )}
            <div className="learning-media-split__content">
                <ElementRenderer elements={content} {...passProps} />
            </div>
        </div>
    );
}

function getLayoutClassName(layout) {
    const type = layout.type ?? "stack";
    const classes = ["learning-layout", `learning-layout--${type}`];
    if (layout.direction) classes.push(`learning-layout--${layout.direction}`);
    if (layout.align) classes.push(`learning-layout--align-${layout.align}`);
    if (layout.justify) classes.push(`learning-layout--justify-${layout.justify}`);
    return classes.join(" ");
}

function getLayoutStyle(layout) {
    const style = {};
    if (layout.gap) style.gap = layout.gap;
    if (layout.padding) style.padding = layout.padding;
    return style;
}