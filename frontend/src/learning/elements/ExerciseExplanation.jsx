import React from "react";

// Shared explanation renderer for every server-evaluated exercise type.
// The backend may toggle these flags while the current task remains mounted.
export default function ExerciseExplanation({ evaluation, data = {}, behavior = {} }) {
    if (!evaluation) return null;
    const enabled = evaluation.correct
        ? behavior.showExplanation === true
        : behavior.showWrongExplanation === true || behavior.showWhyWrong === true;
    if (!enabled) return null;

    const explanation = evaluation.correct
        ? data.explanation
        : data.wrongExplanation ?? data.wrong_explanation ?? evaluation.whyWrong;
    if (typeof explanation !== "string" || explanation.trim() === "") return null;

    return <div className="learning-exercise-explanation">{explanation}</div>;
}
