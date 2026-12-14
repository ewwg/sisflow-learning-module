
import {

  getOrCreateActivitySessionId,
  touchActivitySession,
  beginNewActivitySession,
} from "./session";

const STORAGE_PREFIX = "sisflow_telemetry_event_";
const DEADLETTER_PREFIX = "sisflow_telemetry_deadletter_";
const BATCH_SIZE = 100;

let queue = loadPersistedQueue();
let flushInFlightPromise = null;
let activityStartPromise = null;
let activityStartSessionId = null;
const activitySessionPromises = new Map();
let lastTrackedPage = null;
let telemetryContext = {};

export function setTelemetryContext(context = {}) {
  telemetryContext = { ...context };
}

const APP_OPENED_KEY = "sisflow_app_opened";
const LAST_PAGE_KEY = "sisflow_last_tracked_page";

function createEventId() {
  if (globalThis.crypto?.randomUUID) {
    return globalThis.crypto.randomUUID();
  }

  if (globalThis.crypto?.getRandomValues) {
    const bytes = new Uint8Array(16);
    globalThis.crypto.getRandomValues(bytes);
    bytes[6] = (bytes[6] & 0x0f) | 0x40;
    bytes[8] = (bytes[8] & 0x3f) | 0x80;

    const hex = Array.from(bytes, (byte) =>
      byte.toString(16).padStart(2, "0")
    ).join("");

    return [
      hex.slice(0, 8),
      hex.slice(8, 12),
      hex.slice(12, 16),
      hex.slice(16, 20),
      hex.slice(20),
    ].join("-");
  }

  return `${Date.now()}-${Math.random().toString(36).slice(2)}-${Math.random()
    .toString(36)
    .slice(2)}`;
}

function getEventStorageKey(event) {
  const eventId = event?.payload?.event_id;
  if (!event?.session_id || !eventId) return null;

  return `${STORAGE_PREFIX}${encodeURIComponent(event.session_id)}_${encodeURIComponent(eventId)}`;
}

function persistEvent(event) {
  const key = getEventStorageKey(event);
  if (!key) return false;

  try {
    localStorage.setItem(key, JSON.stringify(event));
    return true;
  } catch (error) {
    console.warn("Could not persist telemetry event:", error);
    return false;
  }
}

function removePersistedEvent(event) {
  const key = getEventStorageKey(event);
  if (!key) return;

  try {
    localStorage.removeItem(key);
  } catch (error) {
    console.warn("Could not remove persisted telemetry event:", error);
  }
}

function loadPersistedQueue() {
  const events = [];

  try {
    for (let index = 0; index < localStorage.length; index += 1) {
      const key = localStorage.key(index);
      if (!key?.startsWith(STORAGE_PREFIX)) continue;

      try {
        const event = JSON.parse(localStorage.getItem(key));
        if (
          event &&
          typeof event.session_id === "string" &&
          typeof event.event_type === "string" &&
          event.payload &&
          typeof event.payload.event_id === "string"
        ) {
          events.push(event);
        }
      } catch (error) {
        console.warn("Ignoring invalid persisted telemetry event:", error);
      }
    }
  } catch (error) {
    console.warn("Could not read persisted telemetry queue:", error);
  }

  return events;
}

function mergePersistedQueue() {
  const persisted = loadPersistedQueue();
  const known = new Set(queue.map(getEventStorageKey).filter(Boolean));

  for (const event of persisted) {
    const key = getEventStorageKey(event);
    if (key && !known.has(key)) {
      queue.push(event);
      known.add(key);
    }
  }
}

function enqueue(sessionId, eventType, taskId, payload) {
  const eventPayload = {
    ...(payload || {}),
    event_id: payload?.event_id || createEventId(),
  };

  const event = {
    session_id: sessionId,
    task_id: taskId || null,
    event_type: eventType,
    payload: eventPayload,
  };

  const key = getEventStorageKey(event);
  if (!queue.some((item) => getEventStorageKey(item) === key)) {
    queue.push(event);
    persistEvent(event);
  }

  if (queue.length >= 10) {
    void flush().catch(() => {});
  }
}

// Legacy exercise telemetry remains attached to the long-lived learning session.


export function trackEvent(eventType, taskId, payload = {}) {
  const activitySessionId = touchActivitySession();

  const now = new Date().toISOString();

  enqueue(activitySessionId, eventType, taskId, {
    ...payload,
    source: "frontend",
    user_id: "local-user",
    activity_session_id: activitySessionId,
    occurred_at: now,
  });
}






export function trackActivityEvent(eventType, payload = {}) {
  let activitySessionId;

  const hiddenAt = Number(
    sessionStorage.getItem("sisflow_tab_hidden_at") || 0
  );

  const longReturn =
    eventType === "app_visible" &&
    hiddenAt > 0 &&
    Date.now() - hiddenAt >= 5 * 60 * 1000;

  if (longReturn) {
    activitySessionId = beginNewActivitySession();
  } else {
    activitySessionId = touchActivitySession();
  }

  if (eventType === "app_hidden") {
    sessionStorage.setItem("sisflow_tab_hidden_at", String(Date.now()));
  } else if (eventType === "app_visible") {
    sessionStorage.removeItem("sisflow_tab_hidden_at");
  }

  const now = new Date().toISOString();

  void ensureActivitySessionExists(activitySessionId).catch((error) => {
    console.error("Activity session ensure failed:", error);
  });

  if (eventType === "app_opened") {
    sessionStorage.setItem(APP_OPENED_KEY, activitySessionId);
  } else if (sessionStorage.getItem(APP_OPENED_KEY) !== activitySessionId) {
    enqueue(activitySessionId, "app_opened", null, {
      page: window.location.pathname,
      source: "frontend",
      user_id: "local-user",
      activity_session_id: activitySessionId,
      occurred_at: now,
      context: { page: window.location.pathname },
    });

    sessionStorage.setItem(APP_OPENED_KEY, activitySessionId);
  }

  // Course scope must come from the event itself.
  // A global fallback could attach a stale course_id to standalone events.
  const courseId = payload.course_id ?? payload.courseId ?? null;

  enqueue(
    activitySessionId,
    eventType,
    payload.task_id ?? payload.taskId ?? null,
    {
      ...payload,
      ...(courseId ? { course_id: courseId } : {}),
      source: "frontend",
      user_id: "local-user",
      activity_session_id: activitySessionId,
      occurred_at: now,
      context: {
        page: window.location.pathname,
        ...(courseId ? { course_id: courseId } : {}),
        ...(payload.context || {}),
      },
    }
  );
}

async function ensureActivitySessionExists(activitySessionId) {
  if (activitySessionPromises.has(activitySessionId)) {
    return activitySessionPromises.get(activitySessionId);
  }

  const createdKey = `sisflow_activity_created_${activitySessionId}`;

  if (sessionStorage.getItem(createdKey) === "1") {
    return activitySessionId;
  }

  const promise = (async () => {
    const response = await fetch("/api/v1/activity-sessions", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({
        session_id: activitySessionId,
        user_id: "local-user",
      }),
    });

    if (!response.ok) {
      throw new Error(
        `Activity session creation failed: HTTP ${response.status}`
      );
    }

    sessionStorage.setItem(createdKey, "1");
    return activitySessionId;
  })().catch((error) => {
    activitySessionPromises.delete(activitySessionId);
    throw error;
  });

  activitySessionPromises.set(activitySessionId, promise);
  return promise;
}

export async function startActivitySession() {
  const activitySessionId = getOrCreateActivitySessionId();

  if (
    activityStartPromise &&
    activityStartSessionId === activitySessionId
  ) {
    return activityStartPromise;
  }

  activityStartSessionId = activitySessionId;

  activityStartPromise = (async () => {
    await ensureActivitySessionExists(activitySessionId);

    if (sessionStorage.getItem(APP_OPENED_KEY) !== activitySessionId) {
      trackActivityEvent("app_opened", {
        page: window.location.pathname,
      });
    }

    return activitySessionId;
  })().catch((error) => {
    if (activityStartSessionId === activitySessionId) {
      activityStartPromise = null;
      activityStartSessionId = null;
    }

    console.error("Activity session start failed:", error);
    throw error;
  });

  return activityStartPromise;
}

export function trackPageOpened(pathname, search = "") {
  const currentPage = `${pathname}${search}`;

  if (lastTrackedPage === currentPage) return;

  lastTrackedPage = currentPage;

  const previousPage = sessionStorage.getItem(LAST_PAGE_KEY);

  let eventType = "page_opened";

  if (previousPage) {
    eventType =
      previousPage === currentPage ? "page_reloaded" : "page_navigation";
  }

  trackActivityEvent(eventType, {
    page: pathname,
    query: search,
    previous_page: previousPage || null,
    title: document.title,
  });

  sessionStorage.setItem(LAST_PAGE_KEY, currentPage);
}

export function trackActivityLifecycle() {
  const onVisibilityChange = () => {
    if (document.visibilityState === "hidden") {
      trackActivityEvent("app_hidden", {
        reason: "visibilitychange",
      });
    } else {
      trackActivityEvent("app_visible", {
        reason: "visibilitychange",
      });
    }
  };

  document.addEventListener("visibilitychange", onVisibilityChange);

  return () =>
    document.removeEventListener("visibilitychange", onVisibilityChange);
}

function persistTelemetryDeadletter(event, result) {
  const eventId = event?.payload?.event_id || event?.payload?.runtime_event_id || createEventId();
  const key = `${DEADLETTER_PREFIX}${encodeURIComponent(event?.session_id || "unknown")}_${encodeURIComponent(eventId)}`;
  try {
    localStorage.setItem(
      key,
      JSON.stringify({ event, result, quarantined_at: new Date().toISOString() })
    );
  } catch (error) {
    console.warn("Could not persist telemetry deadletter:", error);
  }
}

async function sendBatch(dataToSend) {
  const activitySessionIds = [
    ...new Set(
      dataToSend
        .map((event) => event.payload?.activity_session_id)
        .filter(Boolean)
    ),
  ];

  await Promise.all(activitySessionIds.map(ensureActivitySessionExists));

  const response = await fetch("/api/v1/telemetry/batch", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ events: dataToSend }),
    keepalive: true,
  });

  if (!response.ok) {
    throw new Error(`HTTP ${response.status}: ${await response.text()}`);
  }

  const result = await response.json();
  if (!result?.ok || !Array.isArray(result.results)) {
    throw new Error("Telemetry response is missing per-event results");
  }

  const byIndex = new Map(result.results.map((item) => [item.index, item]));
  const removableStatuses = new Set(["accepted", "duplicate", "invalid", "conflict"]);

  queue = queue.filter((event, index) => {
    const item = byIndex.get(index);
    if (!item || !removableStatuses.has(item.status)) return true;

    if (item.status === "invalid" || item.status === "conflict") {
      persistTelemetryDeadletter(event, item);
    }
    removePersistedEvent(event);
    return false;
  });

  // A `failed` event remains in the queue. Stop this flush pass instead of
  // immediately resending the same failed event in a tight loop; the normal
  // periodic flush will retry it later.
  if (result.failed > 0) {
    throw new Error(`${result.failed} telemetry event(s) failed and remain queued for retry`);
  }
}

async function runFlushLoop() {
  while (true) {
    mergePersistedQueue();

    if (queue.length === 0) return;

    const dataToSend = queue.slice(0, BATCH_SIZE);

    try {
      await sendBatch(dataToSend);
    } catch (error) {
      console.error(
        "Telemetry flush error; batch retained for retry:",
        error
      );
      throw error;
    }
  }
}

export async function flush() {
  if (flushInFlightPromise) {
    await flushInFlightPromise;

    if (queue.length > 0) {
      return flush();
    }

    return;
  }

  mergePersistedQueue();

  if (queue.length === 0) return;

  flushInFlightPromise = runFlushLoop();

  try {
    await flushInFlightPromise;
  } finally {
    flushInFlightPromise = null;
  }
}

// Report generation calls this to guarantee queued client metrics have reached
// the same activity session before the backend reads its telemetry rows.
export async function flushActivityTelemetry() {
  await flush();
}

setInterval(() => {
  void flush().catch(() => {});
}, 10000);

window.addEventListener("beforeunload", () => {
  void flush().catch(() => {});
});

window.addEventListener("pagehide", () => {
  void flush().catch(() => {});
});
