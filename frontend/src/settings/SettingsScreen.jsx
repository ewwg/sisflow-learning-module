import React, { useEffect, useState } from "react";
import DocumentsTab from "./DocumentsTab";
import PracticeTab from "./PracticeTab";
import { apiFetch } from "../lib/api";
import "./settings.css";

const ACTIONS = [
    {
        id: "validate-course", section: "Курсы",
        title: "Проверить курс",
        description: "Запускает валидатор для выбранного курса.",
        needs: ["course_id"], icon: "✓",
    },
    {
        id: "validate-all", section: "Курсы",
        title: "Проверить все курсы",
        description: "Валидатор пройдёт по всем курсам в learning/courses/.",
        needs: [], icon: "✓✓",
    },
    {
        id: "build-course", section: "Курсы",
        title: "Сгенерировать курс",
        description: "Собирает default.json из спецификации. Спецификации лежат в learning/specs/.",
        needs: ["spec"], icon: "⚙",
    },
    {
        id: "new-course-spec", section: "Курсы",
        title: "Черновик спецификации",
        description: "Создаёт learning/specs/{id}.json со всеми значениями концептов и пустыми текстами. Дальше правь в «Документах».",
        needs: ["course_id", "spec_title", "spec_concepts"],
        icon: "✎",
    },
    {
        id: "build-concept-index", section: "Данные",
        title: "Пересобрать concept-index",
        description: "Индекс концептов из размеченных фото. По умолчанию — ./tmp/all_files/.",
        needs: ["dir"], icon: "🗂",
    },
    {
        id: "dump-photos", section: "Данные",
        title: "Статистика БД",
        description: "Фото, теги, роли. Читает БД.",
        needs: [], icon: "📊",
    },
];

export default function SettingsScreen() {
    const [tab, setTab] = useState("actions");

    return (
        <div className="settings">
            <header className="settings__head">
                <h1 className="settings__title">Администрирование</h1>
                <p className="settings__sub">
                    Команды и файлы проекта. Действия — то, что раньше запускалось из терминала.
                </p>
            </header>

            <div className="settings__tabs">
                <button
                    type="button"
                    className={"settings__tab" + (tab === "actions" ? " is-active" : "")}
                    onClick={() => setTab("actions")}
                >Действия</button>
                <button
                    type="button"
                    className={"settings__tab" + (tab === "documents" ? " is-active" : "")}
                    onClick={() => setTab("documents")}
                >Документы</button>
                <button
                    type="button"
                    className={"settings__tab" + (tab === "practice" ? " is-active" : "")}
                    onClick={() => setTab("practice")}
                >Практика</button>
            </div>

            {tab === "actions" && <ActionsTab />}
            {tab === "documents" && <DocumentsTab />}
            {tab === "practice" && <PracticeTab />}
        </div>
    );
}

// ─── Действия ─────────────────────────────────────────

function ActionsTab() {
    const [params, setParams] = useState({});
    const [running, setRunning] = useState(null);
    const [result, setResult] = useState(null);
    const [error, setError] = useState(null);
    const [courses, setCourses] = useState([]);
    const [specs, setSpecs] = useState([]);

    useEffect(() => {
        const controller = new AbortController();

        apiFetch("/api/v1/courses", { signal: controller.signal })
            .then((d) => {
                if (!controller.signal.aborted) setCourses(d.courses || []);
            })
            .catch((err) => {
                if (err?.name !== "AbortError") setCourses([]);
            });

        apiFetch("/api/v1/admin/docs", { signal: controller.signal })
            .then((d) => {
                if (controller.signal.aborted) return;
                const specDocs = (d.documents || []).filter((x) => x.group === "specs");
                setSpecs(specDocs);
            })
            .catch((err) => {
                if (err?.name !== "AbortError") setSpecs([]);
            });

        return () => controller.abort();
    }, []);

    async function run(action) {
        setRunning(action.id);
        setResult(null);
        setError(null);

        const body = {
            action: action.id,
            course_id: params["course_id"] || "",
            spec: params["spec"] || "",
            extra: {
                dir: params["dir"] || "",
                title: params["spec_title"] || "",
                concepts: params["spec_concepts"] || "",
            },
        };

        try {
            setResult(await apiFetch("/api/v1/admin/run", {
                method: "POST",
                json: body,
            }));
        } catch (e) {
            setError(e.message);
        } finally {
            setRunning(null);
        }
    }

    const sections = [...new Set(ACTIONS.map((a) => a.section))];

    return (
        <>
            {sections.map((sec) => (
                <section key={sec} className="settings__section">
                    <h2 className="settings__section-title">{sec}</h2>
                    <div className="settings__grid">
                        {ACTIONS.filter((a) => a.section === sec).map((a) => (
                            <div key={a.id} className="settings__card">
                                <div className="settings__card-head">
                                    <span className="settings__card-icon">{a.icon}</span>
                                    <h3 className="settings__card-title">{a.title}</h3>
                                </div>
                                <p className="settings__card-desc">{a.description}</p>

                                {a.needs.includes("course_id") && (
                                    <select
                                        className="settings__select"
                                        value={params.course_id || ""}
                                        onChange={(e) =>
                                            setParams((p) => ({ ...p, course_id: e.target.value }))
                                        }
                                    >
                                        <option value="">— выберите или введите id курса —</option>
                                        {courses.map((c) => {
                                            const id = c.id || c.courseId;
                                            return (
                                                <option key={id} value={id}>
                                                    {c.title || id} ({id})
                                                </option>
                                            );
                                        })}
                                    </select>
                                )}

                                {a.id === "new-course-spec" && (
                                    <input
                                        className="settings__input"
                                        placeholder="id новой спецификации, напр. womens-swimwear"
                                        value={params.course_id || ""}
                                        onChange={(e) =>
                                            setParams((p) => ({ ...p, course_id: e.target.value }))
                                        }
                                    />
                                )}

                                {a.needs.includes("spec_title") && (
                                    <input
                                        className="settings__input"
                                        placeholder="Название курса, напр. Купальники"
                                        value={params.spec_title || ""}
                                        onChange={(e) =>
                                            setParams((p) => ({ ...p, spec_title: e.target.value }))
                                        }
                                    />
                                )}

                                {a.needs.includes("spec_concepts") && (
                                    <input
                                        className="settings__input"
                                        placeholder="концепты через запятую (пусто = все)"
                                        value={params.spec_concepts || ""}
                                        onChange={(e) =>
                                            setParams((p) => ({ ...p, spec_concepts: e.target.value }))
                                        }
                                    />
                                )}

                                {a.needs.includes("spec") && (
                                    <select
                                        className="settings__select"
                                        value={params.spec || ""}
                                        onChange={(e) =>
                                            setParams((p) => ({ ...p, spec: e.target.value }))
                                        }
                                    >
                                        <option value="">— выберите спецификацию —</option>
                                        {specs.map((s) => (
                                            <option key={s.id} value={s.path}>
                                                {s.title} ({s.path})
                                            </option>
                                        ))}
                                    </select>
                                )}

                                {a.needs.includes("dir") && (
                                    <input
                                        className="settings__input"
                                        placeholder="./tmp/all_files/"
                                        value={params.dir || ""}
                                        onChange={(e) =>
                                            setParams((p) => ({ ...p, dir: e.target.value }))
                                        }
                                    />
                                )}

                                <button
                                    type="button"
                                    className="settings__btn"
                                    disabled={running === a.id}
                                    onClick={() => run(a)}
                                >
                                    {running === a.id ? "Выполняется…" : "Запустить"}
                                </button>
                            </div>
                        ))}
                    </div>
                </section>
            ))}

            {error && (
                <div className="settings__output settings__output--error">
                    <div className="settings__output-head"><span>Ошибка</span></div>
                    <pre className="settings__output-body">{error}</pre>
                </div>
            )}

            {result && (
                <div className={"settings__output" + (result.ok ? "" : " settings__output--error")}>
                    <div className="settings__output-head">
                        <span className="settings__output-status">
                            {result.ok ? "✓ OK" : `✕ exit ${result.exit_code}`}
                        </span>
                        <span className="settings__output-cmd">{result.command}</span>
                        <span className="settings__output-time">{result.duration_ms} ms</span>
                    </div>
                    <pre className="settings__output-body">
                        {result.output?.join("\n") || "(пусто)"}
                    </pre>
                </div>
            )}
        </>
    );
}