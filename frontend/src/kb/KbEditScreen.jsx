import React, { useCallback, useEffect, useMemo, useState } from "react";
import { Link, useNavigate, useParams } from "react-router-dom";
import { useFetch } from "../lib/useFetch";
import { kbApi, TYPE_LABELS, STATUS_LABELS } from "./api";
import Markdown from "./Markdown";
import "./kb.css";

const EMPTY = {
    code: "",
    topic: "",
    type: "concept",
    title: "",
    summary: "",
    body_md: "",
    status: "draft",
    visibility: "private",
    importance: 3,
    tagsText: "",
    relatedText: "",
    sources: [],
};

function parseRelated(text) {
    return String(text || "")
        .split(/\r?\n/)
        .map((line) => line.trim())
        .filter(Boolean)
        .map((line) => {
            const [code, relation] = line.split("|").map((p) => p.trim());
            return { code, relation: relation || "related" };
        });
}

export default function KbEditScreen() {
    const { code } = useParams();
    const isEdit = Boolean(code);
    const navigate = useNavigate();

    const [form, setForm] = useState(EMPTY);
    const [errors, setErrors] = useState([]);
    const [saving, setSaving] = useState(false);
    const [loaded, setLoaded] = useState(!isEdit);

    const loadMeta = useCallback((signal) => kbApi.meta(signal), []);
    const meta = useFetch(loadMeta);

    const loadNote = useCallback(
        (signal) => (isEdit ? kbApi.get(code, signal) : Promise.resolve(null)),
        [isEdit, code],
    );
    const noteState = useFetch(loadNote, { enabled: isEdit });

    useEffect(() => {
        const note = noteState.data?.note;
        if (!note || loaded) return;
        setForm({
            code: note.code,
            topic: note.topic_code,
            type: note.type,
            title: note.title,
            summary: note.summary || "",
            body_md: note.body_md || "",
            status: note.status,
            visibility: note.visibility,
            importance: note.importance,
            tagsText: (note.tags || []).join(", "),
            relatedText: (note.links || [])
                .filter((l) => l.dir === "out")
                .map((l) => `${l.code} | ${l.relation}`)
                .join("\n"),
            sources: (note.sources || []).map((s) => ({
                kind: s.kind || "doc",
                title: s.title || "",
                locator: s.locator || "",
                quote: s.quote || "",
            })),
        });
        setLoaded(true);
    }, [noteState.data, loaded]);

    const topics = useMemo(
        () => (meta.data?.domains || []).flatMap((d) =>
            (d.topics || []).map((t) => ({ ...t, domain: d.title })),
        ),
        [meta.data],
    );

    function setField(key, value) {
        setForm((prev) => ({ ...prev, [key]: value }));
    }

    function setSource(index, key, value) {
        setForm((prev) => {
            const next = prev.sources.slice();
            next[index] = { ...next[index], [key]: value };
            return { ...prev, sources: next };
        });
    }

    function addSource() {
        setForm((prev) => ({
            ...prev,
            sources: [...prev.sources, { kind: "doc", title: "", locator: "", quote: "" }],
        }));
    }

    function removeSource(index) {
        setForm((prev) => ({
            ...prev,
            sources: prev.sources.filter((_, i) => i !== index),
        }));
    }

    async function onSubmit(event) {
        event.preventDefault();
        setSaving(true);
        setErrors([]);

        const payload = {
            code: form.code.trim(),
            topic: form.topic,
            type: form.type,
            title: form.title.trim(),
            summary: form.summary.trim(),
            body_md: form.body_md.trim(),
            status: form.status,
            visibility: form.visibility,
            importance: Number(form.importance) || 0,
            tags: form.tagsText
                .split(",")
                .map((t) => t.trim())
                .filter(Boolean),
            related: parseRelated(form.relatedText),
            sources: form.sources
                .filter((s) => s.title || s.locator || s.quote)
                .map((s) => ({
                    kind: s.kind,
                    title: s.title.trim(),
                    locator: s.locator.trim(),
                    quote: s.quote.trim(),
                })),
        };

        try {
            if (isEdit) {
                await kbApi.update(code, payload);
                navigate(`/kb/${code}`);
            } else {
                const res = await kbApi.create(payload);
                navigate(`/kb/${res.note.code}`);
            }
        } catch (err) {
            const details = err?.body?.details;
            setErrors(Array.isArray(details) && details.length ? details : [err.message || "Ошибка сохранения"]);
        } finally {
            setSaving(false);
        }
    }

    if (isEdit && noteState.loading) return <div className="kb__state">Загрузка…</div>;
    if (isEdit && noteState.error) {
        return <div className="kb__state kb__state--error">{noteState.error.message}</div>;
    }

    return (
        <div className="kb kb--edit">
            <div className="kb__crumbs">
                <Link to="/kb">База знаний</Link>
                <span>/</span>
                <span>{isEdit ? "Редактирование" : "Новая заметка"}</span>
            </div>

            <h1 className="kb__title">
                {isEdit ? form.title || "Редактирование" : "Новая заметка"}
            </h1>

            {errors.length > 0 && (
                <div className="kb__state kb__state--error">
                    <ul className="kb__errors">
                        {errors.map((e, i) => <li key={i}>{e}</li>)}
                    </ul>
                </div>
            )}

            <form className="kb__form" onSubmit={onSubmit}>
                <div className="kb__form-grid">
                    <label className="kb__field">
                        <span>Код</span>
                        <input
                            value={form.code}
                            disabled={isEdit}
                            placeholder="identity.tema.slug"
                            onChange={(e) => setField("code", e.target.value)}
                        />
                    </label>

                    <label className="kb__field">
                        <span>Тема</span>
                        <select
                            value={form.topic}
                            onChange={(e) => setField("topic", e.target.value)}
                        >
                            <option value="">Выберите тему</option>
                            {topics.map((t) => (
                                <option key={t.code} value={t.code}>
                                    {t.domain} · {t.title}
                                </option>
                            ))}
                        </select>
                    </label>

                    <label className="kb__field">
                        <span>Тип</span>
                        <select value={form.type} onChange={(e) => setField("type", e.target.value)}>
                            {Object.entries(TYPE_LABELS).map(([v, l]) => (
                                <option key={v} value={v}>{l}</option>
                            ))}
                        </select>
                    </label>

                    <label className="kb__field">
                        <span>Статус</span>
                        <select value={form.status} onChange={(e) => setField("status", e.target.value)}>
                            {Object.entries(STATUS_LABELS).map(([v, l]) => (
                                <option key={v} value={v}>{l}</option>
                            ))}
                        </select>
                    </label>

                    <label className="kb__field">
                        <span>Видимость</span>
                        <select
                            value={form.visibility}
                            onChange={(e) => setField("visibility", e.target.value)}
                        >
                            <option value="private">приватная</option>
                            <option value="internal">внутренняя</option>
                            <option value="public">публичная</option>
                        </select>
                    </label>

                    <label className="kb__field">
                        <span>Важность</span>
                        <input
                            type="number"
                            min="0"
                            max="5"
                            value={form.importance}
                            onChange={(e) => setField("importance", e.target.value)}
                        />
                    </label>
                </div>

                <label className="kb__field">
                    <span>Заголовок</span>
                    <input
                        value={form.title}
                        onChange={(e) => setField("title", e.target.value)}
                        placeholder="Короткое название заметки"
                    />
                </label>

                <label className="kb__field">
                    <span>Краткое описание</span>
                    <input
                        value={form.summary}
                        onChange={(e) => setField("summary", e.target.value)}
                        placeholder="Одно предложение для списков"
                    />
                </label>

                <div className="kb__editor">
                    <label className="kb__field kb__field--grow">
                        <span>Текст (Markdown)</span>
                        <textarea
                            className="kb__textarea"
                            value={form.body_md}
                            onChange={(e) => setField("body_md", e.target.value)}
                            rows={16}
                        />
                    </label>
                    <div className="kb__preview">
                        <div className="kb__preview-title">Превью</div>
                        <Markdown text={form.body_md} />
                    </div>
                </div>

                <div className="kb__form-grid">
                    <label className="kb__field">
                        <span>Теги (через запятую)</span>
                        <input
                            value={form.tagsText}
                            onChange={(e) => setField("tagsText", e.target.value)}
                            placeholder="bazovoe, markery"
                        />
                    </label>
                </div>

                <label className="kb__field">
                    <span>Связанные заметки — по одной в строке: код | тип связи</span>
                    <textarea
                        className="kb__textarea kb__textarea--small"
                        value={form.relatedText}
                        onChange={(e) => setField("relatedText", e.target.value)}
                        rows={4}
                        placeholder={"identity.osnova-sissifikacii.definition | related"}
                    />
                </label>

                <section className="kb__sources-edit">
                    <div className="kb__sources-head">
                        <span>Источники</span>
                        <button type="button" className="kb__btn kb__btn--small" onClick={addSource}>
                            Добавить источник
                        </button>
                    </div>
                    {form.sources.map((s, i) => (
                        <div className="kb__source-row" key={i}>
                            <select
                                value={s.kind}
                                onChange={(e) => setSource(i, "kind", e.target.value)}
                            >
                                <option value="doc">doc</option>
                                <option value="web">web</option>
                                <option value="book">book</option>
                                <option value="experience">experience</option>
                                <option value="expert">expert</option>
                            </select>
                            <input
                                value={s.title}
                                placeholder="Название"
                                onChange={(e) => setSource(i, "title", e.target.value)}
                            />
                            <input
                                value={s.locator}
                                placeholder="Раздел / страница"
                                onChange={(e) => setSource(i, "locator", e.target.value)}
                            />
                            <button
                                type="button"
                                className="kb__btn kb__btn--small kb__btn--danger"
                                onClick={() => removeSource(i)}
                            >
                                Удалить
                            </button>
                        </div>
                    ))}
                </section>

                <div className="kb__form-actions">
                    <button type="submit" className="kb__btn kb__btn--primary" disabled={saving}>
                        {saving ? "Сохранение…" : isEdit ? "Сохранить" : "Создать"}
                    </button>
                    <Link className="kb__btn" to={isEdit ? `/kb/${code}` : "/kb"}>
                        Отмена
                    </Link>
                </div>
            </form>
        </div>
    );
}
