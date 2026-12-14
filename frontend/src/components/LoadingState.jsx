import "./async-state.css";

export default function LoadingState({ message = "Загрузка…" }) {
    return (
        <div className="async-state" role="status" aria-live="polite">
            <span className="async-state__message">{message}</span>
        </div>
    );
}