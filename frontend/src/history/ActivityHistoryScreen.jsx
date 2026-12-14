
import React, {
  useCallback,
  useEffect,
  useMemo,
  useRef,
  useState,
} from "react";
import { apiFetch } from "../lib/api";
import "./activity-history.css";

const EVENT_LABELS = {
  app_opened: "Открытие приложения",
  app_visible: "Возврат в приложение",
  app_hidden: "Приложение скрыто",
  page_opened: "Открытие страницы",
  page_navigation: "Переход между страницами",
  page_reloaded: "Перезагрузка страницы",
  course_opened: "Открытие курса",
  module_opened: "Открытие модуля",
  topic_opened: "Открытие темы курса",
  lesson_opened: "Открытие урока",
  learning_material_opened: "Открытие учебного материала",
  learning_exercise_opened: "Открытие упражнения",
  learning_step_opened: "Открытие учебного шага",
  learning_step_completed: "Завершение учебного шага",
  practice_topic_opened: "Открытие темы практики",
  practice_topic_completed: "Завершение темы практики",
  practice_exercise_opened: "Открытие упражнения практики",
  practice_exercise_completed: "Завершение упражнения практики",
  learning_attempt_started: "Начало попытки",
  learning_answer_submitted: "Ответ отправлен",
  learning_answer_evaluated: "Ответ оценён",
  learning_attempt_completed: "Попытка завершена",
  learning_hint_requested: "Запрос подсказки",
  learning_retry_used: "Повторная попытка",
  learning_skip_used: "Пропуск шага",
  learning_route_decided: "Решение адаптивного маршрута",
  learning_action: "Действие в обучении",
  learning_mentoring_generated: "Сообщение наставника",
  course_completed: "Курс завершён",
};

function formatDate(value) {
  if (!value) return "—";

  const date = new Date(value);

  return Number.isNaN(date.getTime())
    ? "—"
    : date.toLocaleString("ru-RU");
}

function shortSession(id) {
  return id ? `${id.slice(0, 8)}…${id.slice(-4)}` : "Сессия";
}

function eventSummary(event) {
  const p = event.payload || {};
  const parts = [];

  if (p.course_id) parts.push(`Курс: ${p.course_id}`);
  if (p.unit_id) parts.push(`Шаг: ${p.unit_id}`);

  if (p.exerciseId || p.exercise_id) {
    parts.push(`Упражнение: ${p.exerciseId || p.exercise_id}`);
  }

  if (p.correct === true) parts.push("Верно");
  if (p.correct === false) parts.push("Неверно");
  if (p.page) parts.push(`Страница: ${p.page}`);
  if (p.previous_page) parts.push(`Откуда: ${p.previous_page}`);

  return parts.join(" · ");
}

export default function ActivityHistoryScreen() {
  const [sessions, setSessions] = useState([]);
  const [selectedSession, setSelectedSession] = useState("");
  const [events, setEvents] = useState([]);
  const [loadingSessions, setLoadingSessions] = useState(true);
  const [loadingEvents, setLoadingEvents] = useState(false);
  const [error, setError] = useState("");
  const [offset, setOffset] = useState(0);
  const [hasMore, setHasMore] = useState(false);

  // A response may update the screen only if it belongs to the latest request.
  const eventsRequestId = useRef(0);
  const eventsController = useRef(null);

  useEffect(() => {
    const controller = new AbortController();
    let cancelled = false;

    apiFetch("/api/v1/activity-history?sessions_limit=100&limit=1", {
      signal: controller.signal,
    })
      .then((data) => {
        if (cancelled) return;

        const list = data.sessions || [];

        setSessions(list);

        if (list.length) {
          setSelectedSession(list[0].id);
        }
      })
      .catch((err) => {
        if (!cancelled && err?.name !== "AbortError") {
          setError(err.message || "Не удалось загрузить историю");
        }
      })
      .finally(() => {
        if (!cancelled) {
          setLoadingSessions(false);
        }
      });

    return () => {
      cancelled = true;
      controller.abort();
    };
  }, []);

  const loadEvents = useCallback(
    async (sessionID, nextOffset = 0, append = false) => {
      const requestId = ++eventsRequestId.current;
      eventsController.current?.abort();
      const controller = new AbortController();
      eventsController.current = controller;

      if (!sessionID) {
        setEvents([]);
        setOffset(0);
        setHasMore(false);
        setLoadingEvents(false);
        return;
      }

      setLoadingEvents(true);
      setError("");

      try {
        const params = new URLSearchParams({
          session_id: sessionID,
          limit: "300",
          offset: String(nextOffset),
        });

        const data = await apiFetch(
          `/api/v1/activity-history?${params}`,
          { signal: controller.signal }
        );

        // Ignore a response if the user has already selected another session
        // or started a newer pagination request.
        if (requestId !== eventsRequestId.current) return;

        const receivedEvents = data.events || [];

        setEvents((current) =>
          append
            ? [...current, ...receivedEvents]
            : receivedEvents
        );

        setOffset(nextOffset + receivedEvents.length);
        setHasMore(Boolean(data.has_more));
      } catch (err) {
        if (requestId !== eventsRequestId.current || err?.name === "AbortError") return;

        setError(err.message || "Не удалось загрузить события");
      } finally {
        if (requestId === eventsRequestId.current) {
          setLoadingEvents(false);
        }
      }
    },
    []
  );

  useEffect(() => {
    void loadEvents(selectedSession);

    return () => {
      // Invalidate any outstanding request for the previous selection.
      eventsRequestId.current += 1;
      eventsController.current?.abort();
    };
  }, [selectedSession, loadEvents]);

  const selected = useMemo(
    () => sessions.find((item) => item.id === selectedSession),
    [sessions, selectedSession]
  );

  if (loadingSessions) {
    return (
      <div className="activity-history__state">
        Загрузка истории…
      </div>
    );
  }

  return (
    <section className="activity-history">
      <header className="activity-history__header">
        <div>
          <h1>История активности</h1>
          <p>
            Единая хронология действий в приложении и учебном процессе.
          </p>
        </div>

        <button
          type="button"
          className="activity-history__refresh"
          onClick={() => window.location.reload()}
        >
          Обновить
        </button>
      </header>

      {error && (
        <div className="activity-history__error">
          {error}
        </div>
      )}

      {sessions.length === 0 ? (
        <div className="activity-history__empty">
          Активность пока не записана.
        </div>
      ) : (
        <div className="activity-history__layout">
          <aside className="activity-history__sessions">
            <h2>Сессии</h2>

            {sessions.map((session) => (
              <button
                type="button"
                key={session.id}
                className={`activity-history__session${
                  selectedSession === session.id
                    ? " is-selected"
                    : ""
                }`}
                onClick={() => setSelectedSession(session.id)}
              >
                <span className="activity-history__session-top">
                  <strong>
                    {formatDate(session.last_event_at)}
                  </strong>
                  <span>{session.event_count} событий</span>
                </span>

                <span className="activity-history__session-id">
                  {shortSession(session.id)}
                </span>

                <span className="activity-history__session-status">
                  {session.status || "—"}
                </span>
              </button>
            ))}
          </aside>

          <main className="activity-history__timeline">
            <div className="activity-history__timeline-head">
              <div>
                <h2>Хронология</h2>
                <p>
                  {selected
                    ? `${formatDate(selected.first_event_at)} — ${formatDate(selected.last_event_at)}`
                    : "Выберите сессию"}
                </p>
              </div>

              {selected && (
                <span className="activity-history__count">
                  {selected.event_count} событий
                </span>
              )}
            </div>

            {loadingEvents && events.length === 0 ? (
              <div className="activity-history__state">
                Загрузка событий…
              </div>
            ) : events.length === 0 ? (
              <div className="activity-history__empty">
                В этой сессии нет событий.
              </div>
            ) : (
              <div className="activity-history__events">
                {events.map((event, index) => (
                  <details
                    className="activity-history__event"
                    key={`${event.session_id}-${event.created_at}-${index}`}
                  >
                    <summary>
                      <span className="activity-history__event-marker" />

                      <span className="activity-history__event-main">
                        <strong>
                          {EVENT_LABELS[event.event_type] ||
                            event.event_type}
                        </strong>

                        <small>
                          {formatDate(event.created_at)}
                        </small>

                        {eventSummary(event) && (
                          <span className="activity-history__event-summary">
                            {eventSummary(event)}
                          </span>
                        )}
                      </span>

                      <span className="activity-history__event-type">
                        {event.event_type}
                      </span>
                    </summary>

                    <pre>
                      {JSON.stringify(event.payload || {}, null, 2)}
                    </pre>
                  </details>
                ))}
              </div>
            )}

            {hasMore && (
              <button
                type="button"
                className="activity-history__more"
                disabled={loadingEvents}
                onClick={() =>
                  void loadEvents(selectedSession, offset, true)
                }
              >
                {loadingEvents ? "Загрузка…" : "Загрузить ещё"}
              </button>
            )}
          </main>
        </div>
      )}
    </section>
  );
}
