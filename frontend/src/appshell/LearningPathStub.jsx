import React from "react";

export default function LearningPathStub() {
    const total = 10;
    const done = 3;

    return (
        <div className="learning-path">
            <div className="learning-path__title">Learning path</div>
            <div className="learning-path__dots">
                {Array.from({ length: total }).map((_, i) => (
                    <span
                        key={i}
                        className={
                            "learning-path__dot" +
                            (i < done ? " is-done" : "")
                        }
                    />
                ))}
            </div>
        </div>
    );
}