import React, { useState, useEffect } from "react";
import { SlotPhoto } from "./photoSlotContext.jsx";
import QuizResult from "../QuizResult";
import { useMetrics } from "../useMetrics";

/**
 * CinematicCaptionQuiz.jsx — формат CAPTION «Кинематографический капшен».
 * Курс SisFlow.
 * 
 * Фаза 1: Раздельное отображение фото и текста (впитывание).
 * Фаза 2: Тест на глубинное понимание с ловушками для "Евгения" (на базе PhotoSingleChoice).
 * 
 * Схема JSON упражнения:
 * {
 *   id: 'sisflow-caption-01',
 *   format: 'cinematic_caption',
 *   caption: {
 *     text: "Ты не он. Ты — она. Всегда была.",
 *     timing: { image_first_ms: 2000, text_fade_ms: 1000 }
 *   },
 *   quiz: {
 *     prompt: "Какой глубинный смысл несет этот образ?",
 *     options: [
 *       { text: "Ты должна изменить внешность", trap_type: "appearance", trap_feedback: "Евгений сфокусировался на оболочке..." },
 *       { text: "Ты всегда была женщиной внутри", correct: true, feedback: "Верно. Суть в идентичности..." }
 *     ],
 *     answer: 1 // индекс правильного
 *   }
 * }
 */
export default function CinematicCaptionQuiz({ exercise, onComplete }) {
    const {
        id = 'sisflow-caption',
        caption = {},
        quiz = {},
        behavior
    } = exercise || {};

    const { text: captionText, timing = { image_first_ms: 2000, text_fade_ms: 1000 } } = caption;
    const { prompt, options = [], answer, explanation, wrong_explanation } = quiz;

    const [phase, setPhase] = useState('absorb'); // 'absorb' | 'quiz' | 'result'
    const [showText, setShowText] = useState(false);
    const [selected, setSelected] = useState(null);
    const [submitted, setSubmitted] = useState(false);

    const { trackChange, trackSubmit, trackEvaluation, trackComplete, getPayload } = useMetrics(exercise);
    const isDiagnostic = behavior?.mode === "diagnostic";

    // Тайминг появления текста (Фаза 1)
    useEffect(() => {
        if (phase === 'absorb') {
            const timer = setTimeout(() => setShowText(true), timing.image_first_ms);
            return () => clearTimeout(timer);
        }
    }, [phase, timing.image_first_ms]);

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
        setSubmitted(false);
        setSelected(null);
        setPhase('quiz');
    };

    const isCorrect = selected === answer;
    const selectedOption = options[selected] || {};

    // --- РЕНДЕРИНГ ---

    return (
        <section className="lf-describe" data-format="CAPTION" data-exercise-id={id}>
            <header className="lf-meta">
                <span className="lf-badge">SisFlow · Caption</span>
                <span className="lf-level">{phase === 'absorb' ? 'Впитывание' : phase === 'quiz' ? 'Деконструкция' : 'Результат'}</span>
            </header>

            {/* ФАЗА 1: КИНЕМАТОГРАФИЧЕСКОЕ ВПИТЫВАНИЕ */}
            {phase === 'absorb' && (
                <div style={{ display: 'flex', flexDirection: 'column', height: 'calc(100vh - 120px)', maxHeight: 800 }}>
                    {/* Зона фото (65%) */}
                    <div style={{
                        flex: 1.8,
                        display: 'flex',
                        justifyContent: 'center',
                        alignItems: 'center',
                        overflow: 'hidden',
                        borderRadius: 16,
                        background: 'var(--lf-card, #f9f9f9)'
                    }}>
                        <SlotPhoto
                            slotRef={exercise.photo}
                            style={{ width: '100%', height: '100%', objectFit: 'contain' }}
                        />
                    </div>

                    {/* Зона текста (35%) */}
                    <div style={{
                        flex: 1,
                        display: 'flex',
                        flexDirection: 'column',
                        justifyContent: 'center',
                        alignItems: 'center',
                        padding: '24px',
                        textAlign: 'center',
                        background: 'var(--lf-bg, #ffffff)',
                        transition: 'all 0.5s ease'
                    }}>
                        <div style={{
                            opacity: showText ? 1 : 0,
                            transform: showText ? 'translateY(0)' : 'translateY(10px)',
                            transition: `opacity ${timing.text_fade_ms}ms ease, transform ${timing.text_fade_ms}ms ease`
                        }}>
                            <p style={{
                                fontFamily: 'Georgia, serif',
                                fontSize: 22,
                                fontStyle: 'italic',
                                color: 'var(--lf-ink, #1a1a1a)',
                                lineHeight: 1.5,
                                margin: 0
                            }}>
                                "{captionText}"
                            </p>
                        </div>

                        {showText && (
                            <button
                                className="lf-btn lf-btn--primary"
                                style={{ marginTop: 24, padding: '12px 32px' }}
                                onClick={() => setPhase('quiz')}
                            >
                                Принять и перейти к сути →
                            </button>
                        )}
                    </div>
                </div>
            )}

            {/* ФАЗА 2 И 3: ТЕСТ И РЕЗУЛЬТАТ (Логика PhotoSingleChoice) */}
            {phase !== 'absorb' && (
                <>
                    <h3 className="lf-prompt" style={{ marginTop: 16 }}>{prompt}</h3>

                    {!submitted ? (
                        <div style={{ display: "flex", flexDirection: "column", gap: "10px", marginTop: "16px" }}>
                            {options.map((opt, idx) => (
                                <button
                                    key={idx}
                                    type="button"
                                    onClick={() => handleSelect(idx)}
                                    style={{
                                        padding: "14px",
                                        background: "var(--lf-card, #fff)",
                                        border: selected === idx ? "2px solid var(--lf-accent, #d4a373)" : "1px solid var(--lf-border, #e0e0e0)",
                                        borderRadius: 10,
                                        textAlign: "left",
                                        fontSize: 15,
                                        cursor: 'pointer'
                                    }}
                                >
                                    {opt.text}
                                </button>
                            ))}
                        </div>
                    ) : null}

                    {!submitted ? (
                        <button
                            className="lf-btn lf-btn--primary"
                            style={{ marginTop: 16, width: "100%" }}
                            onClick={handleSubmit}
                            disabled={selected === null}
                        >
                            {isDiagnostic ? "Следующий вопрос →" : "Проверить"}
                        </button>
                    ) : (
                        <QuizResult
                            exerciseId={id}
                            isCorrect={isCorrect}
                            // Если попали в ловушку, показываем trap_feedback, иначе стандартный
                            explanation={isCorrect ? selectedOption.feedback : (selectedOption.trap_feedback || wrong_explanation || explanation)}
                            wrong_explanation={selectedOption.trap_feedback || wrong_explanation}
                            onRetry={handleRetry}
                            onComplete={(payload) => { trackComplete(payload); onComplete(payload); }}
                            behavior={behavior}
                            payload={getPayload(isCorrect)}
                        />
                    )}
                </>
            )}
        </section>
    );
}