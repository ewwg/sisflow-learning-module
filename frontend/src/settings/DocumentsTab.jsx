import React, { useEffect, useMemo, useRef, useState } from "react";
import { apiFetch } from "../lib/api";

export default function DocumentsTab() {
    const [docs, setDocs] = useState([]);
    const [folders, setFolders] = useState([]);
    const [groups, setGroups] = useState([]);
    const [selected, setSelected] = useState(null);
    const [content, setContent] = useState("");
    const [originalContent, setOriginalContent] = useState("");
    const [loading, setLoading] = useState(false);
    const [saving, setSaving] = useState(false);
    const [message, setMessage] = useState(null);
    const [creating, setCreating] = useState(false);
    const listControllerRef = useRef(null);
    const detailControllerRef = useRef(null);

    useEffect(() => {
        load();
        return () => {
            listControllerRef.current?.abort();
            detailControllerRef.current?.abort();
        };
    }, []);

    function load() {
        listControllerRef.current?.abort();
        const controller = new AbortController();
        listControllerRef.current = controller;
        apiFetch("/api/v1/admin/docs", { signal: controller.signal })
            .then((d) => {
                if (controller.signal.aborted) return;
                setDocs(d.documents || []);
                setFolders(d.folders || []);
                setGroups(d.groups || []);
            })
            .catch((err) => {
                if (err?.name !== "AbortError") setDocs([]);
            });
    }

    const grouped = useMemo(() => {
        const g = {};
        for (const d of docs) {
            const key = d.group || "other";
            (g[key] = g[key] || []).push(d);
        }
        const ordered = {};
        const sorted = [...groups].sort((a, b) => (a.order || 0) - (b.order || 0));
        for (const grp of sorted) {
            if (g[grp.id]) {
                ordered[grp.id] = { title: grp.title || grp.id, items: g[grp.id] };
                delete g[grp.id];
            }
        }
        for (const [id, items] of Object.entries(g)) {
            ordered[id] = { title: id, items };
        }
        return ordered;
    }, [docs, groups]);

    function openDoc(doc) {
        detailControllerRef.current?.abort();
        const controller = new AbortController();
        detailControllerRef.current = controller;
        setLoading(true);
        setSelected(doc);
        setMessage(null);
        apiFetch(`/api/v1/admin/docs/${encodeURIComponent(doc.id)}`, {
            signal: controller.signal,
        })
            .then((d) => {
                if (controller.signal.aborted) return;
                setContent(d.content || "");
                setOriginalContent(d.content || "");
                setSelected((prev) => ({ ...prev, description: d.description }));
            })
            .catch((err) => {
                if (err?.name !== "AbortError") {
                    setMessage({ type: "error", text: err.message || "Не удалось открыть документ" });
                }
            })
            .finally(() => {
                if (!controller.signal.aborted) setLoading(false);
            });
    }

       async function save() {
        if (!selected) return;
        if (!dirty) {
            setMessage({ type: "ok", text: "Нет изменений" });
            setTimeout(() => setMessage(null), 2000);
            return;
        }
        setSaving(true);
        setMessage(null);
        try {
            const data = await apiFetch(`/api/v1/admin/docs/${encodeURIComponent(selected.id)}`, {
                method: "PUT",
                json: { content },
            });
            if (!data?.ok) {
                setMessage({ type: "error", text: data?.error || "Не удалось сохранить документ" });
            } else {
                setMessage({ type: "ok", text: "Сохранено" });
                setOriginalContent(content);
                load();
            }
        } catch (e) {
            setMessage({ type: "error", text: e.message });
        } finally {
            setSaving(false);
        }
    }

    async function deleteDoc() {
        if (!selected || !selected.folder) return;
        if (!confirm(`Удалить ${selected.path}?`)) return;
        try {
            await apiFetch(`/api/v1/admin/docs/${encodeURIComponent(selected.id)}`, {
                method: "DELETE",
            });
            setSelected(null);
            setContent("");
            setOriginalContent("");
            load();
        } catch (e) {
            setMessage({ type: "error", text: e.message });
        }
    }

    function revert() {
        setContent(originalContent);
        setMessage(null);
    }

    const dirty = content !== originalContent;

    return (
        <div className="docs">
            <aside className="docs__list">
                <button
                    type="button"
                    className="docs__new"
                    onClick={() => setCreating(true)}
                >+ Новый документ</button>

                {Object.entries(grouped).map(([groupId, { title, items }]) => (
                    <div key={groupId} className="docs__group">
                        <div className="docs__group-title">{title}</div>
                        {items.map((d) => (
                            <button
                                key={d.id}
                                type="button"
                                className={"docs__item" + (selected?.id === d.id ? " is-active" : "")}
                                onClick={() => openDoc(d)}
                            >
                                <span className="docs__item-title">{d.title}</span>
                                <span className="docs__item-path">{d.path}</span>
                                {d.description && (
                                    <span className="docs__item-desc">{d.description}</span>
                                )}
                            </button>
                        ))}
                    </div>
                ))}
            </aside>

            <section className="docs__editor">
                {!selected ? (
                    <div className="docs__placeholder">Выберите файл слева</div>
                ) : loading ? (
                    <div className="docs__placeholder">Загрузка…</div>
                ) : (
                    <>
                        <header className="docs__editor-head">
                            <div className="docs__editor-meta">
                                <h3 className="docs__editor-title">{selected.title}</h3>
                                <span className="docs__editor-path">{selected.path}</span>
                                {selected.description && (
                                    <span className="docs__editor-desc">
                                        {selected.description}
                                    </span>
                                )}
                            </div>
                            <div className="docs__editor-actions">
    {dirty ? (
        <span className="docs__status docs__status--dirty">● не сохранено</span>
    ) : (
        <span className="docs__status docs__status--saved">✓ сохранено</span>
    )}
    {message && (
        <span className={`docs__msg docs__msg--${message.type}`}>
            {message.text}
        </span>
    )}
    {selected.folder && (
        <button
            type="button"
            className="docs__btn docs__btn--danger"
            onClick={deleteDoc}
        >Удалить</button>
    )}
    <button
        type="button"
        className="docs__btn"
        disabled={!dirty}
        onClick={revert}
    >Откатить</button>
    <button
        type="button"
        className="docs__btn docs__btn--primary"
        disabled={saving}
        onClick={save}
    >{saving ? "Сохранение…" : "Сохранить"}</button>
</div>
                        </header>

                        <textarea
                            className="docs__textarea"
                            value={content}
                            onChange={(e) => setContent(e.target.value)}
                            spellCheck={false}
                        />
                    </>
                )}
            </section>

            {creating && (
                <CreateDocModal
                    folders={folders}
                    onClose={() => setCreating(false)}
                    onCreated={async (doc) => {
                        setCreating(false);
                        // перезагружаем список и находим созданный документ целиком
                        try {
                            const d = await apiFetch("/api/v1/admin/docs");
                            setDocs(d.documents || []);
                            setFolders(d.folders || []);
                            setGroups(d.groups || []);
                            const created = (d.documents || []).find((x) => x.id === doc.id);
                            if (created) openDoc(created);
                        } catch {
                            load();
                        }
                    }}
                />
            )}
        </div>
    );
}

// ─── Модалка создания ─────────────────────────────────

function CreateDocModal({ folders, onClose, onCreated }) {
    const [folder, setFolder] = useState(folders[0]?.path || "");
    const [name, setName] = useState("");
    const [title, setTitle] = useState("");
    const [description, setDescription] = useState("");
    const [content, setContent] = useState("");
    const [error, setError] = useState(null);
    const [busy, setBusy] = useState(false);
    const fileInputRef = useRef(null);

    function handleFile(e) {
        const file = e.target.files?.[0];
        if (!file) return;
        if (!file.name.endsWith(".json")) {
            setError("Поддерживаются только .json файлы");
            return;
        }
        const reader = new FileReader();
        reader.onload = (ev) => {
            const text = String(ev.target?.result || "");
            setContent(text);
            if (!name) setName(file.name);
            if (!title) {
                try {
                    const parsed = JSON.parse(text);
                    if (parsed?._meta?.title) setTitle(parsed._meta.title);
                    else setTitle(file.name.replace(/\.json$/, ""));
                    if (parsed?._meta?.description) setDescription(parsed._meta.description);
                } catch {
                    setTitle(file.name.replace(/\.json$/, ""));
                }
            }
            setError(null);
        };
        reader.onerror = () => setError("Не удалось прочитать файл");
        reader.readAsText(file);
        e.target.value = "";
    }

    async function create() {
        setBusy(true);
        setError(null);

        // Собираем итоговый JSON с _meta
        let payload = content.trim();
        if (!payload) payload = "{}";

        try {
            const parsed = JSON.parse(payload);
            if (typeof parsed !== "object" || parsed === null || Array.isArray(parsed)) {
                setError("Содержимое должно быть JSON-объектом { ... }");
                setBusy(false);
                return;
            }
            if (title.trim() || description.trim()) {
                parsed._meta = {
                    ...(parsed._meta || {}),
                    ...(title.trim() ? { title: title.trim() } : {}),
                    ...(description.trim() ? { description: description.trim() } : {}),
                };
            }
            payload = JSON.stringify(parsed, null, 2);
        } catch (e) {
            setError("Содержимое — не валидный JSON: " + e.message);
            setBusy(false);
            return;
        }

        try {
            const data = await apiFetch("/api/v1/admin/docs", {
                method: "POST",
                json: { folder, name, content: payload },
            });
            onCreated(data);
        } catch (e) {
            setError(e.message);
        } finally {
            setBusy(false);
        }
    }

    return (
        <div className="docs-modal" onClick={onClose}>
            <div className="docs-modal__inner" onClick={(e) => e.stopPropagation()}>
                <h3 className="docs-modal__title">Новый документ</h3>
                <p className="docs-modal__hint">
                    Загрузите готовый .json или заполните вручную.
                </p>

                <button
                    type="button"
                    className="docs-modal__upload"
                    onClick={() => fileInputRef.current?.click()}
                >
                    <span>⬆</span> Загрузить .json с компьютера
                </button>
                <input
                    ref={fileInputRef}
                    type="file"
                    accept=".json,application/json"
                    style={{ display: "none" }}
                    onChange={handleFile}
                />

                <div className="docs-modal__divider"><span>или вручную</span></div>

                <div className="docs-modal__row">
                    <label className="docs-modal__label">
                        Папка
                        <select
                            className="docs-modal__input"
                            value={folder}
                            onChange={(e) => setFolder(e.target.value)}
                        >
                            {folders.map((f) => (
                                <option key={f.path} value={f.path}>
                                    {f.title || f.path}
                                </option>
                            ))}
                        </select>
                    </label>

                    <label className="docs-modal__label">
                        Имя файла
                        <input
                            className="docs-modal__input"
                            value={name}
                            onChange={(e) => setName(e.target.value)}
                            placeholder="swimwear.json"
                        />
                    </label>
                </div>

                <div className="docs-modal__row">
                    <label className="docs-modal__label">
                        Название
                        <input
                            className="docs-modal__input"
                            value={title}
                            onChange={(e) => setTitle(e.target.value)}
                            placeholder="Курс «Купальники»"
                        />
                    </label>

                    <label className="docs-modal__label">
                        Описание
                        <input
                            className="docs-modal__input"
                            value={description}
                            onChange={(e) => setDescription(e.target.value)}
                            placeholder="одна строка — что это"
                        />
                    </label>
                </div>

                <label className="docs-modal__label">
                    Содержимое
                    <textarea
                        className="docs-modal__textarea"
                        value={content}
                        onChange={(e) => setContent(e.target.value)}
                        spellCheck={false}
                        placeholder="{ }"
                    />
                </label>

                {error && <div className="docs-modal__error">{error}</div>}

                <div className="docs-modal__actions">
                    <button type="button" className="docs__btn" onClick={onClose}>
                        Отмена
                    </button>
                    <button
                        type="button"
                        className="docs__btn docs__btn--primary"
                        disabled={busy || !folder || !name.trim()}
                        onClick={create}
                    >{busy ? "Создание…" : "Создать"}</button>
                </div>
            </div>
        </div>
    );
}