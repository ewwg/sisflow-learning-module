import { useCallback } from "react";
import { Link } from "react-router-dom";

import { apiFetch } from "../lib/api";
import { useFetch } from "../lib/useFetch";
import LoadingState from "../components/LoadingState";
import ErrorState from "../components/ErrorState";

import "./learning-list.css";

export default function LearningListScreen() {
    const loadCourses = useCallback(
        (signal) => apiFetch("/api/v1/courses", { signal }),
        []
    );

    const {
        data,
        loading,
        error,
        refetch,
    } = useFetch(loadCourses);

    const courses = Array.isArray(data?.courses) ? data.courses : [];

    if (loading) {
        return <LoadingState message="Загружаем курсы…" />;
    }

    if (error) {
        return (
            <ErrorState
                title="Не удалось загрузить курсы"
                message={error.message || "Проверьте подключение к серверу."}
                onRetry={refetch}
            />
        );
    }

    return (
        <div className="learning-list">
            <header className="learning-list__head">
                <h1 className="learning-list__title">Обучение</h1>
                <p className="learning-list__sub">
                    Выберите курс, чтобы продолжить или начать обучение.
                </p>
            </header>

            <div className="learning-list__grid">
                {courses.map((c) => {
                    const id = c.id || c.courseId;
                    const lastUnit = localStorage.getItem(
                        `sisflow_last_unit_${id}`
                    );

                    return (
                        <div key={id} className="learning-list__card">
                            <h3 className="learning-list__card-title">
                                {c.title || id}
                            </h3>

                            {c.description && (
                                <p className="learning-list__card-desc">
                                    {c.description}
                                </p>
                            )}

                            <Link
                                to={`/learning/${id}`}
                                className="learning-list__card-btn"
                            >
                                {lastUnit ? "Продолжить" : "Начать"}
                            </Link>
                        </div>
                    );
                })}
            </div>

            {courses.length === 0 && (
                <div className="learning-list__empty">
                    Курсов пока нет
                </div>
            )}
        </div>
    );
}