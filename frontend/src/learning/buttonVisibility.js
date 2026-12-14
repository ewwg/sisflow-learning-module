export function shouldShowLearningButton(data, evaluation) {
    if (!data || typeof data !== "object") return true;
    if (data.requiresEvaluation && !evaluation) return false;
    if (data.requiresCorrectEvaluation && evaluation?.correct !== true) return false;
    if (data.hideAfterCorrectEvaluation && evaluation?.correct === true) return false;
    return true;
}
