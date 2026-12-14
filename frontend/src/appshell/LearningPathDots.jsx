import React from "react";

export default function LearningPathDots({ index = 0, total = 10, done = 0 }) {
    if (total <= 0) return null;

    const dots = [];
    for (let i = 1; i <= total; i++) {
        let cls = "learning-path__dot";
        if (i <= done) cls += " is-done";
        else if (i === index) cls += " is-current";
        dots.push(<span key={i} className={cls} title={`Шаг ${i}`} />);
    }

    return (
        <div className="learning-path">
            <div className="learning-path__head">
                <Icon name="library" size={16} />
                <span className="learning-path__label">Learning path</span>
            </div>
            <div className="learning-path__dots">{dots}</div>
        </div>
    );
}

function Icon({ name, size = 16 }) {
    // локальная копия минимального Icon
    if (name === "library") {
        return (
            <svg
                width={size}
                height={size}
                viewBox="0 0 24 24"
                fill="none"
                stroke="currentColor"
                strokeWidth="2"
                strokeLinecap="round"
                strokeLinejoin="round"
                aria-hidden="true"
            >
                <path d="M2 3h6a4 4 0 0 1 4 4v14a3 3 0 0 0-3-3H2z" />
                <path d="M22 3h-6a4 4 0 0 0-4 4v14a3 3 0 0 1 3-3h7z" />
            </svg>
        );
    }
    return null;
}