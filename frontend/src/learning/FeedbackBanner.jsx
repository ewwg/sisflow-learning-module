import React, { useEffect, useState } from "react";

export default function FeedbackBanner({ feedback, onDismiss }) {
    const [visible, setVisible] = useState(false);

    useEffect(() => {
        if (!feedback) {
            setVisible(false);
            return;
        }
        setVisible(true);
    }, [feedback?.id, feedback]);

    if (!feedback || !visible) return null;

    function dismiss() {
        setVisible(false);
        if (typeof onDismiss === "function") {
            onDismiss(feedback.id);
        }
    }

    return (
        <div
            className={`learning-feedback learning-feedback--${feedback.severity}`}
            role="status"
        >
            <div className="learning-feedback__text">{feedback.text}</div>
            <button
                type="button"
                className="learning-feedback__close"
                onClick={dismiss}
                aria-label="Закрыть"
            >
                ✕
            </button>
        </div>
    );
}