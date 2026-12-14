import React, { useState, useEffect } from "react";
import { SlotPhoto } from "./photoSlotContext.jsx";
import QuizResult from "../QuizResult";
import { useStandaloneExerciseTelemetry } from "../useStandaloneExerciseTelemetry";
import CaptionPresentation, { selectPresentation } from "./CaptionPresentationV2.jsx";

/**
 * CinematicCaptionQuiz.jsx — V2
 * Курс SisFlow.
 *
 * Поддерживаемые режимы (поле mode в JSON):
 * - "two_phase" (по умолчанию): Фаза 1 (впитывание) → Фаза 2 (quiz)
 * - "absorb_only": Только впитывание (фото + текст), без теста
 * - "inline": Всё на одном экране (слева фото+текст, справа quiz)
 */
export default function CinematicCaptionQuiz({ exercise, onComplete, profile, telemetryExerciseType, telemetryExercise }) {
    const {
        id = 'sisflow-caption',
        type = 'identification',
        presentation: explicitPresentation,
        mode = 'two_phase', // <--- НОВОЕ ПОЛЕ
        photo,
        caption = {},
        quiz = {},
        behavior
    } = exercise || {};

    const { text: captionText, text_blocks, timing: customTiming } = caption;
    const { prompt, options = [], answer, explanation, wrong_explanation } = quiz;

    // Для absorb_only сразу завершаем упражнение после показа
    // Для inline показываем всё сразу
    const [phase, setPhase] = useState(mode === 'inline' ? 'inline' : 'absorb');
    const [selected, setSelected] = useState(null);
    const [submitted, setSubmitted] = useState(false);

    const { trackStart, trackChange, trackSubmit, trackRetry, trackEvaluation, trackComplete, getPayload } = useStandaloneExerciseTelemetry(telemetryExercise || exercise, telemetryExerciseType);
    const isDiagnostic = behavior?.mode === "diagnostic";

    const presentationName = selectPresentation(
        { ...caption, type, presentation: explicitPresentation },
        profile
    );

    useEffect(() => {
        setPhase(mode === 'inline' ? 'inline' : 'absorb');
        setSelected(null);
        setSubmitted(false);
    }, [id, mode]);

    useEffect(() => {
        if (phase === 'inline' || phase === 'quiz') trackStart();
    }, [phase, trackStart]);

    const handleSelect = (idx) => {
        setSelected(idx);
        trackChange(idx);
    };

    const handleSubmit = () => {
        if (selected === null) return;
        const isCorrect = selected === answer;
        trackSubmit(selected);
        trackEvaluation(isCorrect, selected);

        if (isDiagnostic) {
            trackComplete(getPayload(isCorrect));
            onComplete(getPayload(isCorrect));
        } else {
            setSubmitted(true);
            setPhase('result');
        }
    };

    const handleRetry = () => {
        trackRetry();
        setSubmitted(false);
        setSelected(null);
        setPhase(mode === 'inline' ? 'inline' : 'quiz');
    };

    const handleAbsorbComplete = () => {
        if (mode === 'absorb_only') {
            trackComplete(getPayload(true));
            onComplete(getPayload(true));
        } else if (mode === 'two_phase') {
            setPhase('quiz');
        }
        // Для inline CaptionPresentation не вызывает onAdvance (autoAdvance=false)
    };

    const isCorrect = selected === answer;
    const selectedOption = options[selected] || {};

    // --- РЕНДЕР ТЕСТА (для two_phase и inline) ---
    const renderQuiz = () => (
        <div style={{ display: "flex", flexDirection: "column", gap: "10px", marginTop: 16 }}>
            <h3 className="lf-prompt" style={{ marginTop: 0, marginBottom: 8, fontSize: 18 }}>
                {prompt}
            </h3>
            {options.map((opt, idx) => (
                <button
                    key={idx}
                    type="button"
                    onClick={() => handleSelect(idx)}
                    style={{
                        padding: "12px",
                        background: "var(--lf-card, #fff)",
                        border: selected === idx
                            ? "2px solid var(--lf-accent, #d4a373)"
                            : "1px solid var(--lf-border, #e0e0e0)",
                        borderRadius: 8,
                        textAlign: "left",
                        fontSize: 14,
                        cursor: 'pointer',
                    }}
                >
                    {opt.text}
                </button>
            ))}
            <button
                className="lf-btn lf-btn--primary"
                style={{ marginTop: 8, width: "100%" }}
                onClick={handleSubmit}
                disabled={selected === null}
            >
                {isDiagnostic ? "Следующий вопрос →" : "Проверить"}
            </button>
        </div>
    );

    // --- РЕНДЕР ОСНОВНОЙ ---

    // РЕЖИМ: INLINE (Всё на одном экране)
    if (mode === 'inline') {
        return (
            <section className="lf-describe" data-format="CAPTION" data-exercise-id={id}>
                <header className="lf-meta">
                    <span className="lf-badge">SisFlow · Caption</span>
                    <span className="lf-level">Впитывание + Деконструкция</span>
                </header>
                <div style={{ display: "flex", gap: 20, height: "calc(100vh - 120px)", maxHeight: 800 }}>
                    {/* Левая часть: Фото + Текст */}
                    <div style={{ flex: 1.5, overflow: "hidden", borderRadius: 16, position: "relative" }}>
                        <CaptionPresentation
                            caption={{
                                ...caption,
                                type: type,
                                presentation: explicitPresentation,
                            }}
                            profile={profile}
                            onAdvance={() => {}} // Ничего не делаем при авто-завершении
                            autoAdvance={false} // Без авто-перехода
                        >
                            <SlotPhoto slotRef={photo} style={{ width: '100%', height: '100%', objectFit: 'cover' }} />
                        </CaptionPresentation>
                    </div>

                    {/* Правая часть: Quiz */}
                    <div style={{ flex: 1, overflowY: "auto", paddingRight: 10 }}>
                        {!submitted ? renderQuiz() : (
                            <QuizResult
                                exerciseId={id}
                                isCorrect={isCorrect}
                                explanation={
                                    isCorrect ? selectedOption.feedback : (selectedOption.trap_feedback || wrong_explanation || explanation)
                                }
                                wrong_explanation={selectedOption.trap_feedback || wrong_explanation}
                                onRetry={handleRetry}
                                onComplete={(payload) => { trackComplete(payload); onComplete(payload); }}
                                behavior={behavior}
                                payload={getPayload(isCorrect)}
                            />
                        )}
                    </div>
                </div>
            </section>
        );
    }

    // РЕЖИМ: TWO_PHASE (По умолчанию) и ABSORB_ONLY
    return (
        <section className="lf-describe" data-format="CAPTION" data-exercise-id={id}>
            <header className="lf-meta">
                <span className="lf-badge">SisFlow · Caption</span>
                <span className="lf-level">
                    {phase === 'absorb' ? 'Впитывание' : phase === 'quiz' ? 'Деконструкция' : 'Результат'}
                </span>
                <span className="lf-presentation" style={{ opacity: 0.5, fontSize: 11 }}>
                    · {presentationName}
                </span>
            </header>

            {/* ФАЗА 1: ВПИТЫВАНИЕ */}
            {phase === 'absorb' && (
                <div style={{ height: "calc(100vh - 120px)", maxHeight: 800, overflow: "hidden", borderRadius: 16 }}>
                    <CaptionPresentation
                        caption={{
                            ...caption,
                            type: type,
                            presentation: explicitPresentation,
                        }}
                        profile={profile}
                        onAdvance={handleAbsorbComplete}
                        autoAdvance={true}
                    >
                        <SlotPhoto slotRef={photo} style={{ width: '100%', height: '100%', objectFit: 'cover' }} />
                    </CaptionPresentation>
                </div>
            )}

            {/* ФАЗА 2: ТЕСТ (только для two_phase) */}
            {phase === 'quiz' && (
                <div style={{ display: "flex", flexDirection: "column", height: "calc(100vh - 120px)", maxHeight: 800 }}>
                    <div style={{ flex: 1, display: "flex", justifyContent: "center", alignItems: "center", overflow: "hidden", borderRadius: 12, background: "var(--lf-card, #f9f9f9)", marginBottom: 16, opacity: 0.8 }}>
                        <SlotPhoto slotRef={photo} style={{ width: '100%', height: '100%', objectFit: 'contain' }} />
                    </div>
                    <div style={{ padding: "8px 16px", marginBottom: 16, textAlign: "center", fontStyle: "italic", fontFamily: "Georgia, serif", fontSize: 14, color: "var(--lf-ink, #1a1a1a)", opacity: 0.7, background: "var(--lf-card, #f9f9f9)", borderRadius: 8 }}>
                        «{captionText || (text_blocks?.map(b => b.text).join(" ")) || ""}»
                    </div>
                    {renderQuiz()}
                </div>
            )}

            {/* ФАЗА 3: РЕЗУЛЬТАТ */}
            {phase === 'result' && submitted && (
                <QuizResult
                    exerciseId={id}
                    isCorrect={isCorrect}
                    explanation={
                        isCorrect ? selectedOption.feedback : (selectedOption.trap_feedback || wrong_explanation || explanation)
                    }
                    wrong_explanation={selectedOption.trap_feedback || wrong_explanation}
                    onRetry={handleRetry}
                    onComplete={(payload) => { trackComplete(payload); onComplete(payload); }}
                    behavior={behavior}
                    payload={getPayload(isCorrect)}
                />
            )}
        </section>
    );
}
