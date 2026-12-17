import React, { useCallback, useEffect, useState } from "react";
import { useLocation, useNavigate } from "react-router-dom";
import Icon from "./Icon";
import { useLearning } from "./LearningContext";
import { sectionForPath } from "./navConfig";
import { apiFetch } from "../lib/api";

function headerInfo(pathname) {
    return { title: sectionForPath(pathname) };
}

function notificationTime(value) {
    if (!value) return "";
    const date = new Date(value);
    if (Number.isNaN(date.getTime())) return "";
    return new Intl.DateTimeFormat("ru-RU", { dateStyle: "short", timeStyle: "short" }).format(date);
}

export default function Header() {
    const location = useLocation();
    const navigate = useNavigate();
    const { unit, courseID, headerOverride } = useLearning();
    const [notificationsOpen, setNotificationsOpen] = useState(false);
    const [notifications, setNotifications] = useState([]);
    const [notificationsLoading, setNotificationsLoading] = useState(false);
    const [notificationsError, setNotificationsError] = useState("");

    const learnMatch = /^\/learning\/([^/]+)/.exec(location.pathname);
    let info;
    if (headerOverride) {
        info = headerOverride;
    } else if (learnMatch) {
        info = { title: unit?.title || "Learning", badge: courseID || learnMatch[1] };
    } else {
        info = headerInfo(location.pathname);
    }

    const loadNotifications = useCallback(async () => {
        setNotificationsLoading(true);
        setNotificationsError("");
        try {
            const result = await apiFetch("/api/v1/notifications?limit=30&offset=0");
            setNotifications(Array.isArray(result.notifications) ? result.notifications : []);
        } catch (error) {
            setNotificationsError(error.message || "Не удалось загрузить уведомления.");
        } finally {
            setNotificationsLoading(false);
        }
    }, []);

    useEffect(() => {
        if (notificationsOpen) void loadNotifications();
    }, [notificationsOpen, loadNotifications]);

    const unreadCount = notifications.filter((item) => !item.read_at).length;

    function openNotification(item) {
        if (!item) return;
        const metadata = item.metadata || {};
        // A started user dialogue has its own deep link. Keep a fallback for
        // notifications created before the explicit URL was persisted.
        const target = metadata.url
            || (metadata.conversation_id && metadata.role
                ? `/ai?conversation_id=${encodeURIComponent(metadata.conversation_id)}&role=${encodeURIComponent(metadata.role)}`
                : "");

        setNotificationsOpen(false);
        if (typeof target === "string" && target.startsWith("/") && !target.startsWith("//")) {
            navigate(target);
        }

        // Mark as read in the background. Navigation must never wait for this
        // secondary request (which may be slow or temporarily unavailable).
        if (!item.read_at) {
            void apiFetch(`/api/v1/notifications/${item.id}/read`, { method: "POST" })
                .then(() => {
                    setNotifications((current) => current.map((entry) => entry.id === item.id
                        ? { ...entry, read_at: new Date().toISOString() }
                        : entry));
                })
                .catch(() => {
                    // Opening the linked resource is independent of read-state sync.
                });
        }
    }

    return (
        <header className="app__header">
            <div className="app__header-left">
                <div className="app__breadcrumb" role="presentation">{info.title}</div>
                {info.badge && <span className="app__badge">{info.badge}</span>}
            </div>

            <div className="app__header-actions">
                <button
                    type="button"
                    className="app__icon-btn"
                    title="Словарь"
                    aria-label="Словарь"
                    onClick={() => navigate("/glossary")}
                >
                    <Icon name="library" size={20} />
                </button>
                <div className="app__notification-wrap">
                    <button
                        type="button"
                        className="app__icon-btn app__notification-toggle"
                        title="Уведомления"
                        aria-label={`Уведомления${unreadCount ? `, непрочитанных: ${unreadCount}` : ""}`}
                        aria-expanded={notificationsOpen}
                        aria-controls="app-notification-panel"
                        onClick={() => setNotificationsOpen((open) => !open)}
                    >
                        <Icon name="bell" size={20} />
                        {unreadCount > 0 && <span className="app__notification-count">{unreadCount > 99 ? "99+" : unreadCount}</span>}
                    </button>
                    {notificationsOpen && (
                        <section className="app__notification-panel" id="app-notification-panel" aria-label="Уведомления">
                            <div className="app__notification-heading">
                                <strong>Уведомления</strong>
                                <button type="button" onClick={() => void loadNotifications()} disabled={notificationsLoading}>Обновить</button>
                            </div>
                            {notificationsLoading && <div className="app__notification-empty">Загрузка…</div>}
                            {!notificationsLoading && notificationsError && <div className="app__notification-error">{notificationsError}</div>}
                            {!notificationsLoading && !notificationsError && notifications.length === 0 && (
                                <div className="app__notification-empty">Новых уведомлений пока нет.</div>
                            )}
                            {!notificationsLoading && !notificationsError && notifications.length > 0 && (
                                <div className="app__notification-list">
                                    {notifications.map((item) => {
                                        const metadata = item.metadata || {};
                                        const target = metadata.url
                                            || (metadata.conversation_id && metadata.role
                                                ? `/ai?conversation_id=${encodeURIComponent(metadata.conversation_id)}&role=${encodeURIComponent(metadata.role)}`
                                                : "");
                                        const actionable = typeof target === "string" && target.startsWith("/") && !target.startsWith("//");
                                        const actionLabel = metadata.source === "governance_user_dialogue" || metadata.conversation_id
                                            ? "Открыть беседу →"
                                            : metadata.resource_type === "governance_assignment"
                                                ? "Открыть назначение →"
                                                : "Открыть →";
                                        return (
                                            <button
                                                type="button"
                                                key={item.id}
                                                className={`app__notification-item${item.read_at ? " is-read" : " is-unread"}`}
                                                onClick={() => void openNotification(item)}
                                            >
                                                <span className="app__notification-item-title">{item.title}</span>
                                                {item.body && <span className="app__notification-item-body">{item.body}</span>}
                                                <span className="app__notification-item-meta">
                                                    <span>{notificationTime(item.created_at)}</span>
                                                    {actionable && <span>{actionLabel}</span>}
                                                </span>
                                            </button>
                                        );
                                    })}
                                </div>
                            )}
                        </section>
                    )}
                </div>
                <button type="button" className="app__icon-btn" title="Профиль" aria-label="Профиль">
                    <Icon name="user" size={20} />
                </button>
            </div>
        </header>
    );
}
