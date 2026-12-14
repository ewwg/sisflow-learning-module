import test from "node:test";
import assert from "node:assert/strict";
import { shouldShowLearningButton } from "./buttonVisibility.js";

test("next remains hidden before evaluation", () => {
    assert.equal(shouldShowLearningButton({ action: "next", requiresCorrectEvaluation: true }, null), false);
});

test("next remains hidden after incorrect evaluation", () => {
    assert.equal(shouldShowLearningButton({ action: "next", requiresCorrectEvaluation: true }, { correct: false }), false);
});

test("next appears after correct evaluation", () => {
    assert.equal(shouldShowLearningButton({ action: "next", requiresCorrectEvaluation: true }, { correct: true }), true);
});

test("skip remains visible after incorrect evaluation", () => {
    assert.equal(shouldShowLearningButton({ action: "skip" }, { correct: false }), true);
});

test("legacy buttons remain visible", () => {
    assert.equal(shouldShowLearningButton({ action: "next" }, { correct: false }), true);
});
