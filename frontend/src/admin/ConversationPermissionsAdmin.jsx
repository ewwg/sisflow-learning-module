import React, { useCallback, useEffect, useState } from "react";
import { apiFetch } from "../lib/api";
import "./conversation-permissions-admin.css";

export default function ConversationPermissionsAdmin() {
    const [items, setItems] = useState([]);
    const [loading, setLoading] = useState(true);
    const [saving, setSaving] = useState("");
    const [error, setError] = useState("");
    const [notice, setNotice] = useState("");

    const load = useCallback(async () => {
        setLoading(true);
        setError("");
        try {
            const result = await apiFetch("/api/v1/admin/conversation-permissions");
            setItems(result.permissions || []);
        } catch (e) {
            setError(e.message || "Не удалось загрузить разрешения.");
        } finally {
            setLoading(false);
        }
    }, []);

    useEffect(() => { load(); }, [load]);

    async function change(item, decision) {
        setSaving(item.operation_id);
        setError("");
        setNotice("");
        try {
            await apiFetch(`/api/v1/admin/conversation-permissions/${encodeURIComponent(item.operation_id)}`, {
                method: "PUT",
                headers: { "Content-Type": "application/json" },
                body: JSON.stringify({ decision }),
            });
            setItems((current) => current.map((x) => x.operation_id === item.operation_id ? { ...x, decision } : x));
            setNotice(`Изменено: ${item.label}`);
        } catch (e) {
            setError(e.message || "Не удалось сохранить разрешение.");
        } finally {
            setSaving("");
        }
    }

    return (
        <section className="conversation-permissions-admin">
            <header>
                <h1>Авторизация</h1>
                <p>Административные разрешения пользовательских операций беседы. Для каждой операции доступны только два решения: «Разрешено» и «Запрещено». Изменения сохраняются в PostgreSQL, применяются сервером без перезапуска и записываются в историю.</p>
            </header>
            {loading && <p>Загрузка…</p>}
            {error && <p role="alert" className="conversation-permissions-admin__error">{error}</p>}
            {notice && <p role="status">{notice}</p>}
            {!loading && !error && (
                <div className="conversation-permissions-admin__table-wrap">
                    <table className="conversation-permissions-admin__table">
                        <thead><tr><th>Операция</th><th>Код операции</th><th>Разрешение</th></tr></thead>
                        <tbody>
                            {items.map((item) => (
                                <tr key={item.operation_id}>
                                    <td><strong>{item.label}</strong><small>{item.description}</small></td>
                                    <td><code>{item.operation_id}</code></td>
                                    <td>
                                        <select
                                            value={item.decision}
                                            disabled={saving === item.operation_id}
                                            onChange={(e) => change(item, e.target.value)}
                                            aria-label={`Разрешение: ${item.label}`}
                                        >
                                            <option value="allowed">Разрешено</option>
                                            <option value="not_allowed">Запрещено</option>
                                        </select>
                                    </td>
                                </tr>
                            ))}
                        </tbody>
                    </table>
                </div>
            )}
        </section>
    );
}
