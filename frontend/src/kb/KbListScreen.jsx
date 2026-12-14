import React, { useCallback, useEffect, useMemo, useState } from "react";
import { useNavigate } from "react-router-dom";
import { useFetch } from "../lib/useFetch";
import { kbApi, TYPE_LABELS, STATUS_LABELS } from "./api";
import "./kb.css";

export default function KbListScreen() {
    const navigate = useNavigate();

    const [q, setQ] = useState("");
    const [debounced, setDebounced] = useState("");
    const [domain, setDomain] = useState("");
    const [topic, setTopic] = useState("");
    const [type, setType] = useState("");
    const [status, setStatus] = useState("");
    const [archived, setArchived] = useState(false);

    useEffect(() => {
        const timer = setTimeout(() => setDebounced(q.trim()), 300);
        return () => clearTimeout(timer);
    }, [q]);

    const loadMeta = useCallback((signal) => kbApi.meta(signal), []);
    const meta = useFetch(loadMeta);

    const loadList = useCallback(
        (signal) =>
            kbApi.list(
                {
                    q: debounced,
                    domain,
                    topic,
                    type,
                    status,
                    archived: archived ? "1" : "",
                },
                signal,
            ),
        [debounced, domain, topic, type, status, archived],
    );
    const list = useFetch(loadList);

    const topics = useMemo(() => {
        const domains = meta.data?.domains || [];
        const found = domains.find((d) => d.code === domain);
        if (found) return found.topics || [];
        return domains.flatMap((d) => d.topics || []);
    }, [meta.data, domain]);

    const notes = list.data?.notes || [];
    const total = list.data?.total ?? 0;

    return (
        <div className="kb">
            <header className="kb__head">
                <div>
                    <h1 className="kb__title">База знаний</h1>
                    <p className="kb__sub">
                        {total} заметок · {meta.data?.domains?.length || 0} доменов
                    </p>
                </div>
                <button
                    type="button"
                    className="kb__btn kb__btn--primary"
                    onClick={() => navigate("/kb/new")}
                >
                    Добавить заметку
                </button>
            </header>

            <div className="kb__filters">
                <input
                    className="kb__search"
                    type="search"
                    value={q}
                    placeholder="Поиск по тексту, заголовку или коду…"
                    onChange={(e) => setQ(e.target.value)}
                />

                <select
                    className="kb__select"
                    value={domain}
                    onChange={(e) => {
                        setDomain(e.target.value);
                        setTopic("");
                    }}
                >
                    <option value="">Все домены</option>
                    {(meta.data?.domains || []).map((d) => (
                        <option key={d.code} value={d.code}>
                            {d.title}
                        </option>
                    ))}
                </select>

                <select
                    className="kb__select"
                    value={topic}
                    onChange={(e) => setTopic(e.target.value)}
                >
                    <option value="">Все темы</option>
                    {topics.map((t) => (
                        <option key={t.code} value={t.code}>
                            {t.title}
                        </option>
                    ))}
                </select>

                <select
                    className="kb__select"
                    value={type}
                    onChange={(e) => setType(e.target.value)}
                >
                    <option value="">Все типы</option>
                    {Object.entries(TYPE_LABELS).map(([code, label]) => (
                        <option key={code} value={code}>
                            {label}
                        </option>
                    ))}
                </select>

                <select
                    className="kb__select"
                    value={status}
                    onChange={(e) => setStatus(e.target.value)}
                >
                    <option value="">Любой статус</option>
                    {Object.entries(STATUS_LABELS).map(([code, label]) => (
                        <option key={code} value={code}>
                            {label}
                        </option>
                    ))}
                </select>

                <label className="kb__check">
                    <input
                        type="checkbox"
                        checked={archived}
                        onChange={(e) => setArchived(e.target.checked)}
                    />
                    Архив
                </label>
            </div>

            {list.loading && <div className="kb__state">Загрузка…</div>}
            {list.error && (
                <div className="kb__state kb__state--error">
                    {list.error.message || "Не удалось загрузить список"}
                </div>
            )}

            {!list.loading && !list.error && notes.length === 0 && (
                <div className="kb__state">Ничего не найдено</div>
            )}

            {notes.length > 0 && (
                <table className="kb__table">
                    <thead>
                        <tr>
                            <th>Заметка</th>
                            <th>Тип</th>
                            <th>Тема</th>
                            <th>Статус</th>
                            <th className="kb__num">Связи</th>
                            <th>Обновлено</th>
                        </tr>
                    </thead>
                    <tbody>
                        {notes.map((n) => (
                            <tr
                                key={n.code}
                                className="kb__row"
                                onClick={() => navigate(`/kb/${n.code}`)}
                            >
                                <td>
                                    <div className="kb__row-title">{n.title}</div>
                                    <div className="kb__row-code">{n.code}</div>
                                </td>
                                <td>
                                    <span className={`kb__badge kb__badge--${n.type}`}>
                                        {TYPE_LABELS[n.type] || n.type}
                                    </span>
                                </td>
                                <td className="kb__muted">{n.topic_title}</td>
                                <td>
                                    <span className={`kb__status kb__status--${n.status}`}>
                                        {STATUS_LABELS[n.status] || n.status}
                                    </span>
                                    {n.archived && (
                                        <span className="kb__badge kb__badge--archived">
                                            архив
                                        </span>
                                    )}
                                </td>
                                <td className="kb__num">{n.in_links}</td>
                                <td className="kb__muted">
                                    {new Date(n.updated_at).toLocaleDateString("ru-RU")}
                                </td>
                            </tr>
                        ))}
                    </tbody>
                </table>
            )}
        </div>
    );
}
