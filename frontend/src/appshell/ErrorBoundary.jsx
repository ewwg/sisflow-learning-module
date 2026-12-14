/**
 * ErrorBoundary.jsx — граница ошибок React-компонента.
 *
 * Назначение: один упавший quiz/exercise не должен валить весь Practice-плеер.
 * Оборачиваем каждый `Component` (photo/text/flow-модуль) в <ErrorBoundary>,
 * при ошибке рендерим аккуратный fallback с кнопкой «пропустить упражнение»
 * (зовёт onSkip) и «попробовать снова» (рестарт boundary без потери state
 * родителя).
 *
 * Контракт:
 *   <ErrorBoundary onSkip={handleNext} resetKey={currentWrapper.id}>
 *     <Component exercise={exercise} onComplete={handleNext} />
 *   </ErrorBoundary>
 *
 *   onSkip: функция, вызывается при клике «Пропустить» в fallback.
 *   resetKey: любое значение; при изменении boundary сбрасывается в норму.
 *     Нужно, чтобы при переходе к следующему упражнению старая ошибка не
 *     залипала на экране.
 *
 * Источник паттерна: reactjs.org/docs/error-boundaries.html. Класс нужен,
 * потому что getDerivedStateFromError / componentDidCatch есть только у class.
 */

import React from "react";

export default class ErrorBoundary extends React.Component {
  constructor(props) {
    super(props);
    this.state = { hasError: false, error: null };
  }

  static getDerivedStateFromError(error) {
    return { hasError: true, error };
  }

  componentDidCatch(error, info) {
    // логируем в консоль и в телеметрию, если она доступна.
    // импорт trackActivityEvent делаем динамически, чтобы не тянуть лишнее
    // на верхний уровень модуля и избежать циклов.
    console.error("[ErrorBoundary] component crashed:", error, info);
    try {
      // eslint-disable-next-line global-require
      const { trackActivityEvent } = require("../lib/telemetry");
      trackActivityEvent("exercise_render_error", {
        message: error?.message || String(error),
        // componentStack может быть большим — обрезаем
        component_stack: String(info?.componentStack || "").slice(0, 2000),
      });
    } catch {
      /* телеметрия недоступна — не падаем */
    }
  }

  componentDidUpdate(prevProps) {
    // сброс ошибки при смене resetKey (например, переход к следующему заданию)
    if (this.state.hasError && prevProps.resetKey !== this.props.resetKey) {
      this.setState({ hasError: false, error: null });
    }
  }

  handleSkip = () => {
    // сначала сбрасываем границу, потом зовём onSkip родителя,
    // иначе при следующем монтировании компонента-в-ошибке состояние
    // всё ещё будет hasError=true.
    this.setState({ hasError: false, error: null });
    if (typeof this.props.onSkip === "function") {
      this.props.onSkip();
    }
  };

  handleRetry = () => {
    this.setState({ hasError: false, error: null });
  };

  render() {
    if (this.state.hasError) {
      return (
        <div
          role="alert"
          style={{
            padding: "32px 24px",
            maxWidth: "640px",
            margin: "0 auto",
            textAlign: "center",
            color: "#7f1d1d",
            background: "#fef2f2",
            border: "1px solid #fecaca",
            borderRadius: "16px",
            fontFamily: "inherit",
          }}
        >
          <h3 style={{ margin: "0 0 8px", fontSize: 18, fontWeight: 700 }}>
            Упражнение упало
          </h3>
          <p style={{ margin: "0 0 16px", fontSize: 14, color: "#991b1b" }}>
            Что-то сломалось при отрисовке этого модуля. Можно попробовать ещё
            раз или пропустить и перейти к следующему заданию.
          </p>
          {this.state.error ? (
            <pre
              style={{
                margin: "0 0 16px",
                padding: "12px",
                background: "#fff",
                border: "1px solid #fecaca",
                borderRadius: "8px",
                fontSize: 12,
                textAlign: "left",
                overflow: "auto",
                maxHeight: "120px",
                color: "#7f1d1d",
              }}
            >
              {String(this.state.error.message || this.state.error)}
            </pre>
          ) : null}
          <div style={{ display: "flex", gap: "12px", justifyContent: "center" }}>
            <button
              type="button"
              onClick={this.handleRetry}
              style={{
                padding: "10px 20px",
                border: "1px solid #fecaca",
                background: "#fff",
                color: "#991b1b",
                borderRadius: "10px",
                cursor: "pointer",
                fontWeight: 600,
                fontSize: 14,
              }}
            >
              Попробовать снова
            </button>
            <button
              type="button"
              onClick={this.handleSkip}
              style={{
                padding: "10px 20px",
                border: "none",
                background: "#991b1b",
                color: "#fff",
                borderRadius: "10px",
                cursor: "pointer",
                fontWeight: 600,
                fontSize: 14,
              }}
            >
              Пропустить →
            </button>
          </div>
        </div>
      );
    }
    return this.props.children;
  }
}
