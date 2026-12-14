import React, { useCallback } from "react";
import { Link } from "react-router-dom";
import { apiFetch } from "../lib/api";
import { useFetch } from "../lib/useFetch";
import LoadingState from "../components/LoadingState";
import ErrorState from "../components/ErrorState";
import "./lessons.css";

export default function LessonsScreen() {
    const fetchCourses = useCallback(async (signal) => {
        let data;

        try {
            data = await apiFetch("/api/v1/courses", { signal });
        } catch (err) {
            // Отмена запроса не должна запускать резервную загрузку.
            if (signal.aborted || err?.name === "AbortError") throw err;

            data = await apiFetch("/courses.index.json", { signal });
        }

        const items = normalizeCatalog(data);

        // Если в ответе каталога нет title — обогащаем через course-tree.
        const needEnrich = items.some((c) => !c.title || c.title === c.id);
        if (!needEnrich) return items;

        return Promise.all(items.map(async (course) => {
            if (course.title && course.title !== course.id) return course;

            const meta = await fetchCourseTreeMeta(course.id, signal);
            return { ...course, ...meta };
        }));
    }, []);

    const {
        data: courses,
        loading,
        error,
        refetch,
    } = useFetch(fetchCourses, { initialData: null });

    if (loading) return <LoadingState message="Загрузка курсов…" />;

    if (error) {
        return (
            <ErrorState
                title="Не удалось загрузить курсы"
                message={error.message || "Попробуйте повторить загрузку."}
                onRetry={refetch}
            />
        );
    }

    const list = courses ?? [];
    if (list.length === 0) {
        return <div className="lessons__empty">Активных курсов пока нет.</div>;
    }

    return (
        <div className="lessons">
            <header className="lessons__head">
                <h1 className="lessons__head-title">Каталог уроков и теорий</h1>
                <p className="lessons__head-sub">
                    Все курсы академии: анатомия кроя, силуэты, ткани
                    и практические тренажёры.
                </p>
            </header>

            <div className="lessons__grid">
                {list.map((course, i) => (
                    <LessonCard key={course.id} course={course} index={i + 1} />
                ))}
            </div>
        </div>
    );
}



function LessonCard({ course, index }) {
    const status = course.status ?? "available";
    const statusLabel = {
        done:        "Пройдено",
        in_progress: "В процессе",
        locked:      "Заблокировано",
        available:   "Доступно",
    }[status] ?? "Доступно";
    const statusClass = `lessons__card-status is-${status}`;

    const meta = [
        course.unitsCount ? `${course.unitsCount} шагов` : null,
        course.exerciseCount ? `${course.exerciseCount} упражнений` : null,
    ].filter(Boolean).join(" · ");

    return (
        <Link to={`/learning/${course.id}`} className="lessons__card">
            <span className="lessons__card-pill">Урок {index}</span>
            <h3 className="lessons__card-title">{course.title}</h3>
            {course.description && (
                <p className="lessons__card-sub">{course.description}</p>
            )}
            <div className="lessons__card-foot">
                <span className="lessons__card-meta">
                    {meta || course.id}
                </span>
                <span className={statusClass}>{statusLabel}</span>
            </div>
        </Link>
    );
}

// ─── Нормализация ответа /api/v1/courses ────────────

function normalizeCatalog(data) {
    if (!data) return [];

    let raw = [];

    // Вариант 1: { courses: [ {id, title, description}, ... ] }
    if (Array.isArray(data.courses)) {
        raw = data.courses.map((c) => ({
            id: c.id ?? c.courseId ?? c.slug,
            title: c.title ?? c.name ?? null,
            description: c.description ?? c.subtitle ?? "",
            unitsCount: c.unitsCount ?? c.units_count ?? c.totalUnits ?? 0,
            exerciseCount: c.exerciseCount ?? c.exercise_count ?? 0,
            status: c.status ?? "available",
        }));
    }
    // Вариант 2: { courses: { id: {...} } }
    else if (data.courses && typeof data.courses === "object") {
        raw = Object.entries(data.courses).map(([id, v]) => ({
            id,
            title: v.title ?? v.name ?? null,
            description: v.description ?? v.subtitle ?? "",
            unitsCount: v.unitsCount ?? v.units_count ?? v.totalUnits ?? 0,
            exerciseCount: v.exerciseCount ?? v.exercise_count ?? 0,
            status: v.status ?? "available",
        }));
    }
    // Вариант 3: верхний уровень — массив
    else if (Array.isArray(data)) {
        raw = data.map((c) => ({
            id: c.id ?? c.courseId ?? c.slug,
            title: c.title ?? c.name ?? null,
            description: c.description ?? c.subtitle ?? "",
            unitsCount: c.unitsCount ?? c.units_count ?? c.totalUnits ?? 0,
            exerciseCount: c.exerciseCount ?? c.exercise_count ?? 0,
            status: c.status ?? "available",
        }));
    }
    // Вариант 4: корневой объект-словарь (courses.index.json напрямую)
    else if (typeof data === "object") {
        raw = Object.entries(data)
            .filter(([, v]) => v.active !== false)
            .map(([id, v]) => ({
                id,
                title: v.title ?? v.name ?? null,
                description: v.description ?? v.subtitle ?? "",
                unitsCount: v.unitsCount ?? v.units_count ?? 0,
                exerciseCount: v.exerciseCount ?? v.exercise_count ?? 0,
                status: v.status ?? "available",
            }));
    }

    // Фильтр неактивных
    return raw.filter((c) => c.id && c.status !== "inactive");
}


async function fetchCourseTreeMeta(id, signal) {
    try {
        const tree = await apiFetch(
            `/api/v1/course-tree/${encodeURIComponent(id)}`,
            { signal }
        );

        const units = Array.isArray(tree.units) ? tree.units : [];
        const exercises = units.filter((u) => u.type === "exercise");

        return {
            title: tree.title || id,
            description: tree.description
                || tree.subtitle
                || (units.length
                    ? `${units.length} шагов, из них ${exercises.length} упражнений`
                    : ""),
            unitsCount: units.length,
            exerciseCount: exercises.length,
        };
    } catch (err) {
        // Ошибки отдельных course-tree не должны ломать весь каталог,
        // но отмена общего запроса должна корректно прерывать загрузку.
        if (signal?.aborted || err?.name === "AbortError") throw err;
        return {};
    }
}

