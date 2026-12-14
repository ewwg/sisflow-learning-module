import React, { useCallback, useMemo } from "react";
import { Link } from "react-router-dom";
import { apiFetch } from "../lib/api";
import { useFetch } from "../lib/useFetch";
import LoadingState from "../components/LoadingState";
import ErrorState from "../components/ErrorState";
import "./progress.css";

const number = (value) => Number.isFinite(Number(value)) ? Number(value) : 0;
const date = (value) => value ? new Date(value).toLocaleString("ru-RU") : "—";

export default function ProgressScreen() {
    const fetchProgress = useCallback(async (signal) => {
        // Отчёт обязателен: его ошибка должна отображаться пользователю.
        const report = await apiFetch("/api/v1/progress/overview", { signal });

        // Каталог вспомогательный: при его недоступности используем ID курсов.
        let catalog = [];
        try {
            const courses = await apiFetch("/api/v1/courses", { signal });
            catalog = Array.isArray(courses?.courses) ? courses.courses : [];
        } catch (err) {
            if (signal.aborted || err?.name === "AbortError") throw err;
        }

        return { report, catalog };
    }, []);

    const {
        data,
        loading,
        error,
        refetch,
    } = useFetch(fetchProgress, { initialData: null });

    const report = data?.report ?? null;
    const catalog = data?.catalog ?? [];

    const courseNames = useMemo(
        () => Object.fromEntries(
            catalog.map((course) => [
                course.id || course.courseId,
                course.title || course.name || course.id,
            ])
        ),
        [catalog]
    );

    if (loading) {
        return <LoadingState message="Загрузка прогресса…" />;
    }

    if (error) {
        return (
            <ErrorState
                title="Не удалось загрузить прогресс"
                message={error.message || "Попробуйте повторить загрузку."}
                onRetry={refetch}
            />
        );
    }


    const s = report?.summary || {};
    const accuracy = number(s.accuracy);
    const stats = [
        ["Активных дней", s.active_days], ["Сессий", s.sessions], ["Событий", s.total_events], ["Посещено страниц", s.pages_visited],
        ["Курсов завершено", `${number(s.courses_completed)} / ${number(s.courses_started)}`],
        ["Шагов завершено", `${number(s.steps_completed)} / ${number(s.steps_opened)}`],
        ["Практических упражнений", `${number(s.practice_exercises_completed)} / ${number(s.practice_exercises_opened)}`],
        ["Точность ответов", `${accuracy}%`],
    ];

    return (
        <div className="progress">
            <header className="progress__head">
                <h1 className="progress__title">Общая активность</h1>
                <p className="progress__sub">Сводный результат по всей активности SisFlow. Данные рассчитаны по сохранённым событиям, а не по состоянию браузера.</p>
                <p className="progress__last">Последняя активность: {date(s.last_activity_at)}</p>
            </header>

            <section className="progress__stats" aria-label="Общая статистика">
                {stats.map(([label, value]) => <div className="progress__stat" key={label}><strong>{value ?? 0}</strong><span>{label}</span></div>)}
            </section>

            <section className="progress__section">
                <h2>Обучающие курсы</h2>
                {(report?.courses || []).length === 0 ? <p className="progress__muted">Пока нет событий прохождения курсов.</p> : (
                    <div className="progress__list">
                        {report.courses.map((course) => {
                            const pct = course.steps_opened > 0 ? Math.min(100, Math.round(course.steps_completed * 100 / course.steps_opened)) : 0;
                            return <article className="progress__card" key={course.course_id}>
                                <div className="progress__card-info"><h3 className="progress__card-title">{courseNames[course.course_id] || course.course_id}</h3><span className="progress__status">{course.completed ? "Завершён" : "В процессе"}</span></div>
                                <div className="progress__card-meta">Шаги: {course.steps_completed} завершено из {course.steps_opened} открытых · Модули: {course.modules_opened} · Темы: {course.topics_opened} · Уроки: {course.lessons_opened} · Материалы: {course.materials_opened}</div>
                                <div className="progress__card-meta">Упражнений: {course.exercises_opened} · Ответов: {course.answers} · Подсказок: {course.hints} · Повторов: {course.retries}</div>
                                <div className="progress__card-bar"><div className="progress__card-bar-fill" style={{ width: `${pct}%` }} /></div>
                                <div className="progress__card-actions"><span className="progress__card-pct">{pct}% шагов завершено</span><Link to={`/learning/${course.course_id}`} className="progress__card-btn">Открыть курс</Link></div>
                            </article>;
                        })}
                    </div>
                )}
            </section>

            <section className="progress__section">
                <h2>Практика по темам</h2>
                {(report?.practice_topics || []).length === 0 ? <p className="progress__muted">Пока нет событий практики.</p> : <div className="progress__topic-grid">
                    {report.practice_topics.map((topic) => <article className="progress__topic" key={topic.topic_id}>
                        <h3>{topic.title || topic.topic_id}</h3>
                        <p>Открытий темы: {topic.opened} · Завершений: {topic.completed}</p>
                        <p>Упражнений: {topic.exercises_completed} / {topic.exercises_opened}</p>
                        <p>Результаты: {topic.correct} верно · {topic.incorrect} неверно</p>
                    </article>)}
                </div>}
            </section>

            <section className="progress__section">
                <h2>Карта навыков</h2>
                <p className="progress__muted">Навыки и обязательные операции загружаются из таблиц modules, module_topics, skills, operations и module_skill_operations. Непроверенные операции не считаются освоенными.</p>
                {(report?.skill_map || []).length === 0 ? <p className="progress__muted">В базе пока нет связей темы, навыка и операции.</p> : (report.skill_map || []).map((topic) => (
                    <article className="progress__card progress__competency-topic" key={topic.topic_id}>
                        <div className="progress__card-info"><h3 className="progress__card-title">{topic.topic_code} · {topic.topic_title}</h3><span className="progress__status">{topic.module_title || `Модуль ${topic.module_id}`}</span></div>
                        {(topic.skills || []).map((skill) => (
                            <div className="progress__competency-skill" key={`${topic.topic_id}:${skill.skill_id}`}>
                                <div className="progress__card-info"><div><h4>{skill.name}</h4><p className="progress__muted">{skill.description}</p></div><span className={`progress__mastery progress__mastery--${skill.level}`}>{({not_assessed:"Не оценён",introduced:"Начальный",developing:"Развивается",proficient:"Уверенный",mastered:"Освоен"})[skill.level] || skill.level}</span></div>
                                <div className="progress__card-meta">Попыток: {skill.attempts} · Верно: {skill.correct} · Точность: {skill.accuracy}%</div>
                                <div className="progress__operation-list">
                                    {(skill.operations || []).map((op) => <div className="progress__operation" key={op.operation_id}>
                                        <span>{op.name}</span><span>{({not_assessed:"Не проверялась",introduced:"Начальный",developing:"Развивается",proficient:"Уверенно",mastered:"Освоена"})[op.level] || op.level}</span>
                                        <small>{op.attempts ? `${op.correct}/${op.attempts} · ${op.accuracy}% · ${op.exercise_count} упр.` : "Нет результатов"}</small>
                                    </div>)}
                                </div>
                            </div>
                        ))}
                    </article>
                ))}
            </section>

            <section className="progress__section progress__details">
                <h2>Учебная активность</h2>
                <p>Модули: {number(s.modules_opened)} · Темы внутри курсов: {number(s.course_topics_opened)} · Уроки: {number(s.lessons_opened)} · Учебные материалы: {number(s.materials_opened)}</p>
                <p>Учебные упражнения открыты: {number(s.learning_exercises_opened)} · Практические упражнения: {number(s.practice_exercises_completed)} выполнено из {number(s.practice_exercises_opened)} открытых</p>
                <p>Открытия и завершения шагов: {number(s.steps_opened)} / {number(s.steps_completed)}</p>
                <p>Ответы: {number(s.answers)} · Верные: {number(s.correct_answers)} · Ошибки: {number(s.incorrect_answers)}</p>
                <p>Попытки: {number(s.attempts_completed)} завершено из {number(s.attempts_started)} начатых · Подсказки: {number(s.hints)} · Повторы: {number(s.retries)} · Пропуски: {number(s.skipped_steps)}</p>
                <p>Решения адаптивного маршрута: {number(s.route_decisions)} · Сообщения наставника: {number(s.mentoring_messages)}</p>
                <p>Темы практики: {number(s.topics_completed)} завершено из {number(s.topics_opened)} открытых</p>
                <p>Первое событие: {date(s.first_activity_at)}</p>
                <Link to="/history" className="progress__history-link">Открыть полную историю активности →</Link>
            </section>
        </div>
    );
}
