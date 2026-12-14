import { apiFetch } from "../lib/api";

function toQuery(params) {
    const search = new URLSearchParams();
    Object.entries(params || {}).forEach(([key, value]) => {
        if (value === undefined || value === null || value === "") return;
        search.set(key, String(value));
    });
    const qs = search.toString();
    return qs ? `?${qs}` : "";
}

export const kbApi = {
    meta: (signal) => apiFetch("/api/v1/kb/meta", { signal }),

    list: (params, signal) =>
        apiFetch(`/api/v1/kb/notes${toQuery(params)}`, { signal }),

    get: (code, signal) =>
        apiFetch(`/api/v1/kb/notes/${encodeURIComponent(code)}`, { signal }),

    create: (payload) =>
        apiFetch("/api/v1/kb/notes", { method: "POST", json: payload }),

    update: (code, payload) =>
        apiFetch(`/api/v1/kb/notes/${encodeURIComponent(code)}`, {
            method: "PUT",
            json: payload,
        }),

    archive: (code) =>
        apiFetch(`/api/v1/kb/notes/${encodeURIComponent(code)}`, {
            method: "DELETE",
        }),

    restore: (code) =>
        apiFetch(`/api/v1/kb/notes/${encodeURIComponent(code)}/restore`, {
            method: "POST",
        }),
};

export const TYPE_LABELS = {
    concept: "концепт",
    method: "метод",
    marker: "маркер",
    taboo: "табу",
    skill: "навык",
    script: "сценарий",
    example: "пример",
    risk: "риск",
    question: "вопрос",
};

export const STATUS_LABELS = {
    draft: "черновик",
    reviewed: "проверено",
    canonical: "канон",
    deprecated: "устарело",
};
