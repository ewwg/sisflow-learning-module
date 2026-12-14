import "./async-state.css";

export default function ErrorState({
    title = "Не удалось загрузить данные",
    message = "Проверьте подключение и попробуйте ещё раз.",
    onRetry,
}) {
    return (
        <div className="async-state" role="alert">
            <h2 className="async-state__title">{title}</h2>
            <p className="async-state__message">{message}</p>

            {onRetry && (
                <button
                    type="button"
                    className="async-state__retry"
                    onClick={onRetry}
                >
                    Повторить
                </button>
            )}
        </div>
    );
}