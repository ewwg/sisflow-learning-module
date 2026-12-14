const SESSION_STORAGE_KEY = "sisflow_session_id";
const ACTIVITY_SESSION_KEY = "sisflow_activity_session_id";
const ACTIVITY_LAST_SEEN_KEY = "sisflow_activity_last_seen_at";

// A tab keeps one activity session across SPA navigation and full page reloads.
// A genuinely new visit starts after 30 minutes without user activity.
const ACTIVITY_IDLE_TIMEOUT_MS = 30 * 60 * 1000;

function createId(prefix = "s") {
  return typeof crypto !== "undefined" && crypto.randomUUID
    ? crypto.randomUUID()
    : `${prefix}-${Date.now()}-${Math.random().toString(36).slice(2)}`;
}

export function getOrCreateSessionId() {
  let id = localStorage.getItem(SESSION_STORAGE_KEY);
  if (!id || id === "anonymous") {
    id = createId();
    localStorage.setItem(SESSION_STORAGE_KEY, id);
  }
  return id;
}

export function getOrCreateActivitySessionId(now = Date.now()) {
  let id = sessionStorage.getItem(ACTIVITY_SESSION_KEY);
  const lastSeen = Number(sessionStorage.getItem(ACTIVITY_LAST_SEEN_KEY) || 0);
  const expired = !lastSeen || now - lastSeen > ACTIVITY_IDLE_TIMEOUT_MS;

  if (!id || id === "anonymous" || expired) {
    id = createId("activity");
    sessionStorage.setItem(ACTIVITY_SESSION_KEY, id);
  }

  sessionStorage.setItem(ACTIVITY_LAST_SEEN_KEY, String(now));
  return id;
}

export function touchActivitySession(now = Date.now()) {
  const id = getOrCreateActivitySessionId(now);
  sessionStorage.setItem(ACTIVITY_LAST_SEEN_KEY, String(now));
  return id;
}

export function getActivitySessionLastSeenAt() {
  const value = Number(sessionStorage.getItem(ACTIVITY_LAST_SEEN_KEY) || 0);
  return value > 0 ? value : null;
}

export function beginNewActivitySession(now = Date.now()) {
  const id = createId("activity");
  sessionStorage.setItem(ACTIVITY_SESSION_KEY, id);
  sessionStorage.setItem(ACTIVITY_LAST_SEEN_KEY, String(now));
  return id;
}
