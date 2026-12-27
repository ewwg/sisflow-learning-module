import React, { useEffect, useMemo, useRef, useState } from "react";
import { useSearchParams } from "react-router-dom";
import ReactMarkdown from "react-markdown";
import remarkGfm from "remark-gfm";
import { apiFetch } from "../lib/api";
import "./ai-chat.css";

const ROLE_PROFILES = {
    curator: {
        tabLabel: "Куратор",
        title: "AI-куратор",
        assistantLabel: "AI-куратор",
        subtitle: "Диалог с AI-куратором SisFlow через внутренний AI Gateway.",
        inputLabel: "Сообщение AI-куратору",
        placeholder: "Напишите сообщение куратору…",
        welcome: {
            role: "assistant",
            content: "Здравствуйте! Я AI-куратор SisFlow. Можете задать вопрос, попросить объяснение или просто начать разговор.",
        },
    },
    trainer: {
        tabLabel: "Тренер",
        title: "Тренер SisFlow",
        assistantLabel: "Тренер",
        subtitle: "Персональное обучение: объяснения, разбор ошибок, практика и продолжение занятий с учётом учебного контекста.",
        inputLabel: "Сообщение Тренеру",
        placeholder: "Спросите, что хотите разобрать или изучить…",
        welcome: {
            role: "assistant",
            content: "Здравствуйте! Я Тренер SisFlow. Могу подробно объяснять темы, разбирать упражнения и ошибки, подбирать практику и возвращаться к тому, что мы уже изучали. С чего начнём?",
        },
    },
    psychologist: {
        tabLabel: "Психолог",
        notice: "Это не замена специалисту. Если вам тяжело или вы в опасности, позвоните по номеру 112 или обратитесь к близкому человеку.",
        title: "Психолог SisFlow",
        assistantLabel: "Психолог",
        subtitle: "Поддерживающий диалог и рефлексия с учётом доступного контекста SisFlow.",
        inputLabel: "Сообщение Психологу",
        placeholder: "Расскажите, что хотите обсудить…",
        welcome: {
            role: "assistant",
            content: "Здравствуйте. Я — Психолог SisFlow. Могу помочь бережно разобрать переживания, ситуацию и ваши мысли. Я не ставлю диагнозы и не делаю клинических выводов. С чего хотите начать?",
        },
    },
    owner: {
        tabLabel: "Владелец",
        title: "Владелец SisFlow",
        assistantLabel: "Владелец",
        subtitle: "Диалог владельца с SisFlow: архитектура, состояние системы и доступные возможности платформы.",
        inputLabel: "Сообщение в роли владельца",
        placeholder: "Что хотите обсудить в SisFlow?",
        welcome: {
            role: "assistant",
            content: "Здравствуйте. Это роль владельца SisFlow. Могу обсуждать устройство платформы, состояние проекта и доступные системные возможности. Я не буду утверждать, что выполнил действие, пока оно действительно не выполнено.",
        },
    },
};

const LAST_ROLE_KEY = "sisflow.ai.last_role";
// Keep the legacy curator key; give each additional role an independent conversation pointer.
const conversationKey = (role) => (role === "curator" ? "sisflow.ai.conversation_id" : `sisflow.ai.conversation_id.${role}`);

function readStorage(key) {
    try { return window.localStorage.getItem(key) || ""; } catch { return ""; }
}
function writeStorage(key, value) {
    try { window.localStorage.setItem(key, value); } catch { /* storage is optional */ }
}
function removeStorage(key) {
    try { window.localStorage.removeItem(key); } catch { /* storage is optional */ }
}

function MarkdownLink({ href, children }) {
    return <a href={href} target="_blank" rel="noopener noreferrer">{children}</a>;
}

// One chat surface for every AI role. The role comes from ?role=, falls back to
// the last used role and finally to the curator. Each role keeps its own thread;
// ChatPanel is keyed by role so switching roles resets the view cleanly.
const FALLBACK_ROLES = Object.keys(ROLE_PROFILES).map((id) => ({ id, name: ROLE_PROFILES[id].tabLabel }));

function dynamicRoleProfile(role, name) {
    return ROLE_PROFILES[role] || {
        tabLabel: name || role,
        title: name || role,
        assistantLabel: name || role,
        subtitle: `Диалог с ролью «${name || role}» SisFlow.`,
        inputLabel: `Сообщение роли «${name || role}»`,
        placeholder: `Напишите сообщение роли «${name || role}»…`,
        welcome: { role: "assistant", content: `Здравствуйте. Я — ${name || role}, AI-роль SisFlow. Чем могу помочь?` },
    };
}

export default function AIChatScreen() {
    const [params, setParams] = useSearchParams();
    const forcedConversationId = params.get("conversation_id") || "";
    const [roleCatalog, setRoleCatalog] = useState(FALLBACK_ROLES);

    useEffect(() => {
        let active = true;
        apiFetch("/api/v1/ai/roles").then((data) => {
            if (active && Array.isArray(data.roles) && data.roles.length) setRoleCatalog(data.roles);
        }).catch(() => {});
        return () => { active = false; };
    }, []);

    const requested = params.get("role");
    const stored = readStorage(LAST_ROLE_KEY);
    const role = roleCatalog.some((item) => item.id === requested) ? requested
        : roleCatalog.some((item) => item.id === stored) ? stored
        : roleCatalog.some((item) => item.id === "curator") ? "curator"
        : roleCatalog[0]?.id || "curator";
    const roleName = roleCatalog.find((item) => item.id === role)?.name || role;

    useEffect(() => { writeStorage(LAST_ROLE_KEY, role); }, [role]);

    function selectRole(next) {
        if (next === role || !roleCatalog.some((item) => item.id === next)) return;
        setParams({ role: next }, { replace: true });
    }

    return <ChatPanel
        key={`${role}:${forcedConversationId}`}
        role={role}
        roleName={roleName}
        roleCatalog={roleCatalog}
        onSelectRole={selectRole}
        forcedConversationId={forcedConversationId}
    />;
}

function ChatPanel({ role, roleName, roleCatalog, onSelectRole, forcedConversationId }) {
    const profile = useMemo(() => dynamicRoleProfile(role, roleName), [role, roleName]);
    const storageKey = conversationKey(role);
    const [messages, setMessages] = useState([profile.welcome]);
    const [conversationId, setConversationId] = useState(() => readStorage(storageKey));
    const [conversationStatus, setConversationStatus] = useState("active");
    const [permissionSnapshot, setPermissionSnapshot] = useState(null);
    const [permissionError, setPermissionError] = useState("");
    const [permissionRefreshKey, setPermissionRefreshKey] = useState(0);
    const [roleAccess, setRoleAccess] = useState(null);
    const [taskPinned, setTaskPinned] = useState(false);
    const [conversations, setConversations] = useState([]);
    const [draft, setDraft] = useState("");
    const [status, setStatus] = useState({ loading: true, enabled: false, provider: "", model: "" });
    const [sending, setSending] = useState(false);
    const [error, setError] = useState("");
    const [interventions, setInterventions] = useState([]);
    const [feedbackRatings, setFeedbackRatings] = useState({});
    const [feedbackComments, setFeedbackComments] = useState({});
    const [interventionBusy, setInterventionBusy] = useState("");
    const [interventionsOpen, setInterventionsOpen] = useState(false);
    const listRef = useRef(null);
    const inputRef = useRef(null);

    useEffect(() => {
        let active = true;
        apiFetch("/api/v1/ai/interventions")
            .then((result) => { if (active) setInterventions(result.interventions || []); })
            .catch(() => { if (active) setInterventions([]); });
        apiFetch("/api/v1/ai/status")
            .then((result) => { if (active) setStatus({ loading: false, ...result }); })
            .catch(() => { if (active) setStatus({ loading: false, enabled: false, provider: "", model: "" }); });

        if (forcedConversationId) {
            setTaskPinned(true);
            setConversations([]);
            apiFetch(`/api/v1/ai/conversations/${forcedConversationId}`)
                .then((data) => {
                    if (!active) return;
                    if (data.conversation?.role !== role) throw new Error("Роль беседы не совпадает с назначенной ролью.");
                    const binding = data.conversation?.state?.governance_assignment;
                    if (!binding?.assignment_id || !binding?.execution_id) throw new Error("Ссылка не ведёт на Governance-беседу.");
                    setConversationId(forcedConversationId);
                    setConversationStatus(data.conversation?.status || "active");
                    writeStorage(storageKey, forcedConversationId);
                    setMessages(data.messages?.length ? data.messages : [profile.welcome]);
                    setError("");
                })
                .catch((requestError) => {
                    if (!active) return;
                    setTaskPinned(false);
                    setConversationId("");
                    setError(requestError.message || "Не удалось открыть назначенную беседу.");
                });
            return () => { active = false; };
        }

        setTaskPinned(false);
        apiFetch("/api/v1/ai/conversations")
            .then(async (history) => {
                if (!active) return;
                const items = (history.conversations || []).filter((item) => item.role === role);
                setConversations(items);
                const savedID = readStorage(storageKey);
                const selected = items.find((item) => item.id === savedID) || items[0] || null;
                if (!selected) {
                    removeStorage(storageKey);
                    setConversationId("");
                    setConversationStatus("active");
                    setMessages([profile.welcome]);
                    return;
                }
                try {
                    const data = await apiFetch(`/api/v1/ai/conversations/${selected.id}`);
                    if (!active) return;
                    if (data.conversation?.role !== role) throw new Error("Роль диалога не совпадает с текущим экраном.");
                    setConversationId(selected.id);
                    setConversationStatus(data.conversation?.status || selected.status || "active");
                    writeStorage(storageKey, selected.id);
                    setMessages(data.messages?.length ? data.messages : [profile.welcome]);
                } catch {
                    if (!active) return;
                    setConversationId("");
                    setConversationStatus("active");
                    removeStorage(storageKey);
                    setMessages([profile.welcome]);
                }
            })
            .catch(() => { if (active) setConversations([]); });

        return () => { active = false; };
    }, [role, storageKey, profile.welcome, forcedConversationId]);

    useEffect(() => {
        if (conversationId) {
            setRoleAccess(null);
            return undefined;
        }
        let active = true;
        setRoleAccess(null);
        apiFetch("/api/v1/ai/access-check", { method: "POST", json: { role } })
            .then((result) => { if (active) setRoleAccess(result); })
            .catch((requestError) => {
                if (active) setRoleAccess({
                    outcome: requestError.body?.outcome || "indeterminate",
                    rationale: requestError.body?.rationale || requestError.message || "Не удалось подтвердить доступ к AI-роли.",
                });
            });
        return () => { active = false; };
    }, [role, conversationId]);

    useEffect(() => {
        if (!conversationId) {
            setPermissionSnapshot(null);
            setPermissionError("");
            return undefined;
        }

        let active = true;
        setPermissionSnapshot(null);
        setPermissionError("");
        const refresh = async () => {
            try {
                const result = await apiFetch(`/api/v1/ai/conversations/${conversationId}/permissions`);
                if (!active) return;
                setPermissionSnapshot(result);
                setPermissionError("");
            } catch (requestError) {
                if (!active) return;
                setPermissionSnapshot(null);
                setPermissionError(requestError.message || "Не удалось проверить разрешение на отправку.");
            }
        };

        const refreshWhenVisible = () => {
            if (document.visibilityState === "visible") void refresh();
        };
        void refresh();
        const interval = window.setInterval(refresh, 30000);
        window.addEventListener("focus", refreshWhenVisible);
        document.addEventListener("visibilitychange", refreshWhenVisible);
        return () => {
            active = false;
            window.clearInterval(interval);
            window.removeEventListener("focus", refreshWhenVisible);
            document.removeEventListener("visibilitychange", refreshWhenVisible);
        };
    }, [conversationId, conversationStatus, permissionRefreshKey]);

    useEffect(() => {
        const list = listRef.current;
        if (list) list.scrollTo({ top: list.scrollHeight, behavior: "smooth" });
    }, [messages, sending]);

    function startNewConversation() {
        if (sending || taskPinned) return;
        removeStorage(storageKey);
        setConversationId("");
        setConversationStatus("active");
        setMessages([profile.welcome]);
        setDraft("");
        setError("");
    }

    async function openConversation(id) {
        if (sending || !id) return;
        setError("");
        try {
            const data = await apiFetch(`/api/v1/ai/conversations/${id}`);
            if (data.conversation?.role !== role) {
                throw new Error("Этот диалог принадлежит другой роли.");
            }
            setConversationId(id);
            setConversationStatus(data.conversation?.status || "active");
            writeStorage(storageKey, id);
            setMessages(data.messages?.length ? data.messages : [profile.welcome]);
        } catch (requestError) {
            setError(requestError.message || "Не удалось открыть диалог.");
        }
    }

    async function refreshConversations() {
        try {
            const data = await apiFetch("/api/v1/ai/conversations");
            setConversations((data.conversations || []).filter((item) => item.role === role));
        } catch { /* The active conversation remains usable if the history list is unavailable. */ }
    }

    async function sendMessage(event, explicitContent = null, intent = null) {
        event?.preventDefault();
        const content = (explicitContent ?? draft).trim();
        if (!content || sending || !status.enabled || conversationStatus !== "active") return;
        if (!conversationId && roleAccess?.outcome !== "allowed") {
            setError(roleAccess?.rationale || "Доступ к выбранной AI-роли ещё не подтверждён.");
            return;
        }

        setSending(true);
        setError("");

        try {
            const result = await apiFetch("/api/v1/ai/chat", {
                method: "POST",
                json: {
                    messages: [{ role: "user", content }],
                    conversation_id: conversationId,
                    role,
                    ...(intent ? { intent } : {}),
                },
            });
            const nextConversationID = result.conversation_id || conversationId;
            setConversationId(nextConversationID);
            if (nextConversationID) writeStorage(storageKey, nextConversationID);
            setMessages((current) => [...current, { role: "user", content }]);
            if (explicitContent === null) setDraft("");
            setMessages((current) => [...current, { role: "assistant", content: result.message }]);
            setConversationStatus(result.conversation_status || "active");
            void refreshConversations();
            void refreshInterventions();
        } catch (requestError) {
            const failedConversationId = requestError.body?.conversation_id;
            if (failedConversationId) {
                setConversationId(failedConversationId);
                writeStorage(storageKey, failedConversationId);
            }
            setError(requestError.message || "Не удалось получить ответ от ИИ.");
        } finally {
            setSending(false);
            setPermissionRefreshKey((current) => current + 1);
            inputRef.current?.focus();
        }
    }

    async function refreshInterventions() {
        try {
            const result = await apiFetch("/api/v1/ai/interventions");
            setInterventions(result.interventions || []);
        } catch { /* The chat remains usable when the intervention store is unavailable. */ }
    }

    async function updateIntervention(id, nextStatus) {
        setInterventionBusy(id);
        setError("");
        try {
            await apiFetch(`/api/v1/ai/interventions/${id}`, {
                method: "PATCH",
                json: { status: nextStatus },
            });
            await refreshInterventions();
        } catch (requestError) {
            setError(requestError.message || "Не удалось обновить предложение.");
        } finally {
            setInterventionBusy("");
        }
    }

    async function submitInterventionFeedback(id) {
        const usefulness = feedbackRatings[id];
        const comment = (feedbackComments[id] || "").trim();
        if (!usefulness && !comment) return;

        setInterventionBusy(id);
        setError("");
        try {
            await apiFetch(`/api/v1/ai/interventions/${id}/feedback`, {
                method: "POST",
                json: { usefulness: usefulness || null, comment },
            });
            setFeedbackComments((current) => ({ ...current, [id]: "" }));
            setFeedbackRatings((current) => {
                const next = { ...current };
                delete next[id];
                return next;
            });
            await refreshInterventions();
        } catch (requestError) {
            setError(requestError.message || "Не удалось сохранить отзыв.");
        } finally {
            setInterventionBusy("");
        }
    }

    function handleKeyDown(event) {
        if (event.key === "Enter" && !event.shiftKey) {
            event.preventDefault();
            void sendMessage();
        }
    }

    const roleInterventions = interventions.filter((item) => !item.role || item.role === role);
    const pendingCount = roleInterventions.filter((item) => item.status === "pending").length;
    const connectionLabel = status.loading ? "Проверка…" : status.enabled ? "ИИ подключён" : "ИИ не настроен";
    const connectionTitle = status.enabled ? [status.provider, status.model].filter(Boolean).join(" · ") : "";
    const messagePermission = permissionSnapshot?.permissions?.find((item) => item.id === "message.send")?.decision;
    const canSendMessage = conversationId
        ? messagePermission === "allowed"
        : roleAccess?.outcome === "allowed";
    const permissionCheckPending = Boolean(conversationId) && !permissionSnapshot && !permissionError;
    const roleAccessPending = !conversationId && roleAccess === null;

    return (
        <section className="ai-chat" data-ai-role={role}>
            <h1 className="ai-chat__sr">AI-чат SisFlow: {profile.title}</h1>
            <header className="ai-chat__top">
                {!taskPinned && <div className="ai-chat__roles" role="group" aria-label="Роль AI">
                    {roleCatalog.map(({ id, name }) => (
                        <button
                            type="button"
                            key={id}
                            className={`ai-chat__role-tab${id === role ? " is-active" : ""}`}
                            aria-pressed={id === role}
                            disabled={sending && id !== role}
                            onClick={() => onSelectRole(id)}
                        >
                            {dynamicRoleProfile(id, name).tabLabel}
                        </button>
                    ))}
                </div>}
                <div className="ai-chat__top-actions">
                    <span className={`ai-chat__connection ${status.enabled ? "is-online" : "is-offline"}`} title={connectionTitle}>
                        <span aria-hidden="true" />
                        {connectionLabel}
                    </span>
                    {!taskPinned && <button type="button" className="ai-chat__new" onClick={startNewConversation} disabled={sending}>Новый диалог</button>}
                </div>
            </header>

            <p className="ai-chat__subtitle">{profile.subtitle}</p>
            {profile.notice && <p className="ai-chat__notice" role="note">{profile.notice}</p>}

            {!status.loading && !status.enabled && (
                <div className="ai-chat__setup" role="status">
                    <strong>Внешний ИИ пока не подключён.</strong>
                    <span>На сервере задайте AI_API_KEY и AI_MODEL. Ключ хранится только на backend и не передаётся браузеру.</span>
                </div>
            )}

            {!taskPinned && conversations.length > 0 && (
                <nav className="ai-chat__history" aria-label={`История диалогов: ${profile.title}`}>
                    {conversations.slice(0, 12).map((item) => (
                        <button
                            type="button"
                            key={item.id}
                            className={item.id === conversationId ? "is-active" : ""}
                            onClick={() => void openConversation(item.id)}
                            disabled={sending}
                        >
                            {item.title || "Новый диалог"}
                        </button>
                    ))}
                </nav>
            )}

            {roleInterventions.length > 0 && <section className="ai-chat__interventions" aria-label="Предложения AI">
                <button
                    type="button"
                    className="ai-chat__interventions-toggle"
                    aria-expanded={interventionsOpen}
                    onClick={() => setInterventionsOpen((open) => !open)}
                >
                    <span>Предложения AI{pendingCount > 0 && <b className="ai-chat__badge">{pendingCount}</b>}</span>
                    <span className="ai-chat__interventions-hint">{interventionsOpen ? "Свернуть" : "Решение остаётся за вами"}</span>
                </button>
                {interventionsOpen && <div className="ai-chat__interventions-body">
                    {roleInterventions.slice(0, 6).map((item) => <article className="ai-chat__intervention" key={item.id}>
                        <div className="ai-chat__intervention-top">
                            <strong>{item.title}</strong>
                            <span className={`ai-chat__intervention-status is-${item.status}`}>
                                {({ pending: "Ожидает решения", accepted: "Принято", dismissed: "Отклонено", completed: "Завершено" })[item.status] || item.status}
                            </span>
                        </div>
                        <p>{item.message}</p>
                        {item.status === "pending" && <div className="ai-chat__intervention-actions">
                            <button type="button" disabled={interventionBusy === item.id} onClick={() => updateIntervention(item.id, "accepted")}>Принять</button>
                            <button type="button" className="is-secondary" disabled={interventionBusy === item.id} onClick={() => updateIntervention(item.id, "dismissed")}>Отклонить</button>
                        </div>}
                        {item.status === "accepted" && <div className="ai-chat__intervention-actions">
                            <button type="button" disabled={interventionBusy === item.id} onClick={() => updateIntervention(item.id, "completed")}>Отметить выполненным</button>
                        </div>}
                        <div className="ai-chat__feedback">
                            <span>Насколько это предложение было полезно?</span>
                            <div className="ai-chat__rating" role="group" aria-label="Оценка полезности от 1 до 5">
                                {[1, 2, 3, 4, 5].map((rating) => (
                                    <button
                                        type="button"
                                        key={rating}
                                        className={feedbackRatings[item.id] === rating ? "is-selected" : ""}
                                        aria-pressed={feedbackRatings[item.id] === rating}
                                        onClick={() => setFeedbackRatings((current) => ({ ...current, [item.id]: rating }))}
                                    >
                                        {rating}
                                    </button>
                                ))}
                            </div>
                            <div className="ai-chat__feedback-submit">
                                <input
                                    value={feedbackComments[item.id] || ""}
                                    maxLength={1000}
                                    placeholder="Комментарий (необязательно)"
                                    aria-label="Комментарий к предложению"
                                    onChange={(event) => setFeedbackComments((current) => ({ ...current, [item.id]: event.target.value }))}
                                />
                                <button
                                    type="button"
                                    className="is-secondary"
                                    disabled={interventionBusy === item.id || (!feedbackRatings[item.id] && !(feedbackComments[item.id] || "").trim())}
                                    onClick={() => submitInterventionFeedback(item.id)}
                                >
                                    Отправить отзыв
                                </button>
                            </div>
                        </div>
                    </article>)}
                </div>}
            </section>}

            <div className="ai-chat__conversation" ref={listRef} aria-live="polite">
                {messages.map((message, index) => (
                    <article className={`ai-chat__message ai-chat__message--${message.role}`} key={`${index}-${message.role}`}>
                        <div className="ai-chat__message-label">{message.role === "assistant" ? profile.assistantLabel : "Вы"}</div>
                        {message.role === "assistant"
                            ? <div className="ai-chat__bubble ai-chat__md"><ReactMarkdown remarkPlugins={[remarkGfm]} components={{ a: MarkdownLink }}>{message.content}</ReactMarkdown></div>
                            : <div className="ai-chat__bubble">{message.content}</div>}
                    </article>
                ))}
                {sending && (
                    <article className="ai-chat__message ai-chat__message--assistant">
                        <div className="ai-chat__message-label">{profile.assistantLabel}</div>
                        <div className="ai-chat__bubble ai-chat__typing">Формирую ответ…</div>
                    </article>
                )}
            </div>

            {conversationStatus === "completed" && <div className="ai-chat__dialogue-status" role="status">Контакт штатно завершён. История сохранена; новые сообщения в этой беседе недоступны.</div>}
            {conversationStatus === "interrupted" && <div className="ai-chat__dialogue-status is-closed" role="status">Контакт прерван. История сохранена; для нового контакта требуется отдельный допуск.</div>}
            {error && <div className="ai-chat__error" role="alert">{error}</div>}

            <form className="ai-chat__composer" onSubmit={sendMessage}>
                <textarea
                    ref={inputRef}
                    value={draft}
                    onChange={(event) => setDraft(event.target.value)}
                    onKeyDown={handleKeyDown}
                    placeholder={status.enabled ? profile.placeholder : "Сначала настройте подключение внешнего ИИ"}
                    rows={2}
                    maxLength={8000}
                    disabled={!status.enabled || sending || conversationStatus !== "active"}
                    aria-label={profile.inputLabel}
                />
                <button type="submit" disabled={!status.enabled || sending || conversationStatus !== "active" || !draft.trim() || !canSendMessage}>
                    {sending ? "Отправка…" : "Отправить"}
                </button>
                {!conversationId && roleAccessPending && (
                    <span className="ai-chat__permission-hint" role="status">Проверяем допуск к выбранной AI-роли…</span>
                )}
                {!conversationId && roleAccess && roleAccess.outcome !== "allowed" && (
                    <span className="ai-chat__permission-warning" role="alert">
                        {roleAccess.rationale || "Доступ к выбранной AI-роли не подтверждён."}
                    </span>
                )}
                {conversationId && messagePermission === "not_allowed" && (
                    <span className="ai-chat__permission-warning" role="status">Вам запрещено отправлять сообщения!</span>
                )}
                {permissionCheckPending && (
                    <span className="ai-chat__permission-hint" role="status">Проверяем разрешение на отправку…</span>
                )}
                {conversationId && permissionError && (
                    <span className="ai-chat__permission-warning" role="alert">{permissionError}</span>
                )}
                {conversationId && conversationStatus === "active" && <button
                    type="button"
                    disabled={!status.enabled || sending || permissionSnapshot?.permissions?.find((item) => item.id === "end.request")?.decision !== "allowed"}
                    onClick={() => void sendMessage(null, "Я прошу завершить текущую беседу. Пожалуйста, проверь возможность завершения по действующей политике и сообщи решение.", "conversation.end.request")}
                    title="Отправить представителю явный запрос на завершение беседы"
                >
                    Запросить завершение беседы
                </button>}
                <small>Enter — отправить · Shift+Enter — новая строка. Запрос на завершение проверяется по действующей политике и не закрывает беседу автоматически.</small>
            </form>
            <p className="ai-chat__privacy">История диалога сохраняется в SisFlow. Долговременная память пополняется по явной команде «Запомни…».</p>
        </section>
    );
}


