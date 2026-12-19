import React, { useCallback, useEffect, useRef, useState } from "react";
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
    const [soundEnabled, setSoundEnabled] = useState(false);
    const seenNotificationIdsRef = useRef(null);
    const audioContextRef = useRef(null);
    const soundEnabledRef = useRef(false);

    const learnMatch = /^\/learning\/([^/]+)/.exec(location.pathname);
    let info;
    if (headerOverride) {
        info = headerOverride;
    } else if (learnMatch) {
        info = { title: unit?.title || "Learning", badge: courseID || learnMatch[1] };
    } else {
        info = headerInfo(location.pathname);
    }

    const playNotificationChime = useCallback(() => {
        const context = audioContextRef.current;
        if (!context || context.state !== "running") return;
        [880, 1174].forEach((frequency, index) => {
            const startAt = context.currentTime + index * 0.16;
            const oscillator = context.createOscillator();
            const gain = context.createGain();
            oscillator.type = "sine";
            oscillator.frequency.setValueAtTime(frequency, startAt);
            gain.gain.setValueAtTime(0.0001, startAt);
            gain.gain.exponentialRampToValueAtTime(0.12, startAt + 0.025);
            gain.gain.exponentialRampToValueAtTime(0.0001, startAt + 0.19);
            oscillator.connect(gain);
            gain.connect(context.destination);
            oscillator.start(startAt);
            oscillator.stop(startAt + 0.2);
        });
    }, []);

    const loadNotifications = useCallback(async (notifyOnNew = false) => {
        setNotificationsLoading(true);
        setNotificationsError("");
        try {
            const result = await apiFetch("/api/v1/notifications?limit=200&offset=0");
            const items = Array.isArray(result.notifications) ? result.notifications : [];
            const previousIds = seenNotificationIdsRef.current;
            if (previousIds === null) {
                seenNotificationIdsRef.current = new Set(items.map((item) => String(item.id)));
            } else {
                const hasNewUnread = notifyOnNew && items.some(
                    (item) => !item.read_at && !previousIds.has(String(item.id))
                );
                if (hasNewUnread && soundEnabledRef.current) playNotificationChime();
                items.forEach((item) => previousIds.add(String(item.id)));
            }
            setNotifications(items);
        } catch (error) {
            setNotificationsError(error.message || "Не удалось загрузить уведомления.");
        } finally {
            setNotificationsLoading(false);
        }
    }, [playNotificationChime]);

    useEffect(() => {
        void loadNotifications(false);
        const pollID = window.setInterval(() => void loadNotifications(true), 15000);
        return () => window.clearInterval(pollID);
    }, [loadNotifications]);

    useEffect(() => {
        if (notificationsOpen) void loadNotifications(true);
    }, [notificationsOpen, loadNotifications]);

    async function toggleNotificationSound() {
        if (soundEnabledRef.current) {
            soundEnabledRef.current = false;
            setSoundEnabled(false);
            return;
        }
        const AudioContextClass = window.AudioContext || window.webkitAudioContext;
        if (!AudioContextClass) {
            setNotificationsError("Этот браузер не поддерживает звук уведомлений.");
            return;
        }
        try {
            if (!audioContextRef.current) audioContextRef.current = new AudioContextClass();
            await audioContextRef.current.resume();
            soundEnabledRef.current = true;
            setSoundEnabled(true);
            playNotificationChime();
        } catch {
            setNotificationsError("Не удалось включить звук. Проверь разрешение звука в браузере.");
        }
    }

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
        <>
        <style>{`
            .app__notification-toggle.has-unread {
                color: var(--accent-dark);
                border-color: var(--accent-border);
                animation: notification-button-pulse 1.8s ease-in-out infinite;
            }
            .app__notification-toggle.has-unread svg {
                transform-origin: 50% 12%;
                animation: notification-bell-ring 2.4s ease-in-out infinite;
            }
            @keyframes notification-button-pulse {
                0%, 100% { box-shadow: 0 2px 6px rgba(194,125,110,.08); }
                50% { box-shadow: 0 0 0 5px rgba(194,125,110,.16), 0 2px 12px rgba(194,125,110,.2); }
            }
            @keyframes notification-bell-ring {
                0%, 72%, 100% { transform: rotate(0); }
                76% { transform: rotate(14deg); }
                80% { transform: rotate(-12deg); }
                84% { transform: rotate(8deg); }
                88% { transform: rotate(-5deg); }
                92% { transform: rotate(0); }
            }
            .app__notification-controls { display: flex; align-items: center; gap: 12px; }
            .app__notification-heading .app__notification-sound[aria-pressed="true"] {
                font-weight: 700; color: var(--accent-dark);
            }
            @media (prefers-reduced-motion: reduce) {
                .app__notification-toggle.has-unread,
                .app__notification-toggle.has-unread svg { animation: none; }
            }
        `}</style>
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
                        className={`app__icon-btn app__notification-toggle${unreadCount > 0 ? " has-unread" : ""}`}
                        title={unreadCount > 0 ? `Непрочитанных уведомлений: ${unreadCount}` : "Уведомления"}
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
                                <div className="app__notification-controls">
                                    <button type="button" className="app__notification-sound"
                                        onClick={() => void toggleNotificationSound()} aria-pressed={soundEnabled}>
                                        {soundEnabled ? "Звук: вкл." : "Звук: выкл."}
                                    </button>
                                    <button type="button" onClick={() => void loadNotifications(true)} disabled={notificationsLoading}>Обновить</button>
                                </div>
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
        </>
    );
}
