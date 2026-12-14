import React, { useCallback, useState } from "react";
import { Link, useNavigate, useParams } from "react-router-dom";
import { useFetch } from "../lib/useFetch";
import { kbApi, TYPE_LABELS, STATUS_LABELS } from "./api";
import Markdown from "./Markdown";
import "./kb.css";

export default function KbNoteScreen() {
    const { code } = useParams();
    const navigate = useNavigate();
    const [busy, setBusy] = useState(false);
    const [actionError, setActionError] = useState(null);

    const load = useCallback((signal) => kbApi.get(code, signal), [code]);
    const { data, loading, error, refetch } = useFetch(load);

    const note = data?.note;

    async function onArchive() {
        if (!window.confirm("Отправить заметку в архив? Связи и история сохранятся.")) {
            return;
        }
        setBusy(true);
        setActionError(null);
        try {
            await kbApi.archive(code);
            navigate("/kb");
        } catch (err) {
            setActionError(err.message || "Не удалось архивировать");
        } finally {
            setBusy(false);
        }
    }

    async function onRestore() {
        setBusy(true);
        setActionError(null);
        try {
            await kbApi.restore(code);
            refetch();
        } catch (err) {
            setActionError(err.message || "Не удалось восстановить");
        } finally {
            setBusy(false);
        }
    }

    if (loading) return <div className="kb__state">Загрузка…</div>;
    if (error) {
        return (
            <div className="kb__state kb__state--error">
                {error.status === 404 ? "Заметка не найдена" : error.message}
                <div className="kb__mt">
                    <Link className="kb__btn" to="/kb">← К списку</Link>
                </div>
            </div>
        );
    }
    if (!note) return null;

    return (
        <div className="kb kb--note">
            <div className="kb__crumbs">
                <Link to="/kb">База знаний</Link>
                <span>/</span>
                <span>{note.domain_title}</span>
                <span>/</span>
                <span>{note.topic_title}</span>
            </div>

            <header className="kb__note-head">
                <div>
                    <div className="kb__note-badges">
                        <span className={`kb__badge kb__badge--${note.type}`}>
                            {TYPE_LABELS[note.type] || note.type}
                        </span>
                        <span className={`kb__status kb__status--${note.status}`}>
                            {STATUS_LABELS[note.status] || note.status}
                        </span>
                        <span className="kb__muted">v{note.version}</span>
                        {note.archived_at && (
                            <span className="kb__badge kb__badge--archived">архив</span>
                        )}
                    </div>
                    <h1 className="kb__title">{note.title}</h1>
                    <div className="kb__note-code">{note.code}</div>
                </div>

                <div className="kb__actions">
                    <Link className="kb__btn kb__btn--primary" to={`/kb/${note.code}/edit`}>
                        Редактировать
                    </Link>
                    {note.archived_at ? (
                        <button
                            type="button"
                            className="kb__btn"
                            disabled={busy}
                            onClick={onRestore}
                        >
                            Восстановить
                        </button>
                    ) : (
                        <button
                            type="button"
                            className="kb__btn kb__btn--danger"
                            disabled={busy}
                            onClick={onArchive}
                        >
                            В архив
                        </button>
                    )}
                </div>
            </header>

            {actionError && <div className="kb__state kb__state--error">{actionError}</div>}

            {note.summary && <p className="kb__summary">{note.summary}</p>}

            <div className="kb__note-body">
                <Markdown text={note.body_md} />
            </div>

            {note.tags?.length > 0 && (
                <section className="kb__section">
                    <h2 className="kb__section-title">Теги</h2>
                    <div className="kb__chips">
                        {note.tags.map((tag) => (
                            <span className="kb__chip" key={tag}>{tag}</span>
                        ))}
                    </div>
                </section>
            )}

            {note.links?.length > 0 && (
                <section className="kb__section">
                    <h2 className="kb__section-title">Связи</h2>
                    <ul className="kb__links">
                        {note.links.map((link) => (
                            <li key={`${link.dir}-${link.code}-${link.relation}`}>
                                <span className="kb__link-dir">
                                    {link.dir === "out" ? "→" : "←"}
                                </span>
                                <Link to={`/kb/${link.code}`}>{link.title}</Link>
                                <span className="kb__muted">{link.relation}</span>
                            </li>
                        ))}
                    </ul>
                </section>
            )}

            {note.sources?.length > 0 && (
                <section className="kb__section">
                    <h2 className="kb__section-title">Источники</h2>
                    <ul className="kb__sources">
                        {note.sources.map((s, i) => (
                            <li key={`${s.kind}-${i}`}>
                                <span className="kb__chip">{s.kind}</span>
                                {s.title && <span>{s.title}</span>}
                                {s.locator && <span className="kb__muted"> · {s.locator}</span>}
                                {s.quote && <blockquote>{s.quote}</blockquote>}
                            </li>
                        ))}
                    </ul>
                </section>
            )}

            {note.revisions?.length > 0 && (
                <section className="kb__section">
                    <h2 className="kb__section-title">История версий</h2>
                    <ul className="kb__revisions">
                        {note.revisions.map((r) => (
                            <li key={r.version}>
                                <span className="kb__muted">v{r.version}</span>
                                <span>{r.title}</span>
                                <span className="kb__muted">
                                    {new Date(r.changed_at).toLocaleString("ru-RU")}
                                </span>
                            </li>
                        ))}
                    </ul>
                </section>
            )}
        </div>
    );
}
