
import test from "node:test";
import assert from "node:assert/strict";

import { ApiError, apiFetch } from "./api.js";

function mockResponse({
    status = 200,
    statusText = "OK",
    body = "",
    contentType = "application/json",
} = {}) {
    return {
        ok: status >= 200 && status < 300,
        status,
        statusText,

        headers: {
            get: (name) =>
                name.toLowerCase() === "content-type"
                    ? contentType
                    : null,
        },

        text: async () => body,
    };
}

const originalFetch = globalThis.fetch;

test.afterEach(() => {
    globalThis.fetch = originalFetch;
});

test("apiFetch parses JSON response", async () => {
    globalThis.fetch = async () =>
        mockResponse({
            body: '{"courses":[{"id":"demo"}]}',
        });

    const result = await apiFetch("/api/v1/courses");

    assert.deepEqual(result, {
        courses: [{ id: "demo" }],
    });
});

test("apiFetch returns null for empty successful response", async () => {
    globalThis.fetch = async () =>
        mockResponse({
            status: 204,
            body: "",
        });

    const result = await apiFetch(
        "/api/v1/practice/1",
        { method: "DELETE" },
    );

    assert.equal(result, null);
});

test("apiFetch returns plain text response", async () => {
    globalThis.fetch = async () =>
        mockResponse({
            body: "saved",
            contentType: "text/plain",
        });

    assert.equal(await apiFetch("/health"), "saved");
});

test("apiFetch throws ApiError with server details", async () => {
    globalThis.fetch = async () =>
        mockResponse({
            status: 422,
            statusText: "Unprocessable Entity",
            body: '{"error":"Invalid practice payload"}',
        });

    await assert.rejects(
        apiFetch("/api/v1/practice", { method: "POST" }),
        (error) => {
            assert.ok(error instanceof ApiError);
            assert.equal(error.name, "ApiError");
            assert.equal(error.message, "Invalid practice payload");
            assert.equal(error.status, 422);
            assert.equal(error.url, "/api/v1/practice");

            assert.deepEqual(error.body, {
                error: "Invalid practice payload",
            });

            return true;
        },
    );
});

test("apiFetch serializes JSON and preserves fetch options", async () => {
    const controller = new AbortController();

    let requestedInput;
    let requestedOptions;

    globalThis.fetch = async (input, options) => {
        requestedInput = input;
        requestedOptions = options;

        return mockResponse({
            body: '{"ok":true}',
        });
    };

    await apiFetch("/api/v1/practice", {
        method: "POST",

        headers: {
            "X-Request-Source": "unit-test",
        },

        json: {
            title: "Demo",
        },

        signal: controller.signal,
        keepalive: true,
    });

    assert.equal(requestedInput, "/api/v1/practice");
    assert.equal(requestedOptions.method, "POST");

    assert.equal(
        requestedOptions.headers.get("content-type"),
        "application/json",
    );

    assert.equal(
        requestedOptions.headers.get("x-request-source"),
        "unit-test",
    );

    assert.equal(
        requestedOptions.body,
        '{"title":"Demo"}',
    );

    assert.equal(requestedOptions.signal, controller.signal);
    assert.equal(requestedOptions.keepalive, true);
});

test("apiFetch preserves native AbortError", async () => {
    const abortError = new DOMException("Aborted", "AbortError");

    globalThis.fetch = async () => {
        throw abortError;
    };

    await assert.rejects(
        apiFetch("/api/v1/courses"),
        (error) => error === abortError,
    );
});

test("apiFetch rejects ambiguous JSON request bodies", async () => {
    await assert.rejects(
        apiFetch("/api/v1/practice", {
            json: {},
            body: "{}",
        }),
        /either "json" or "body"/,
    );

    await assert.rejects(
        apiFetch("/api/v1/practice", {
            json: undefined,
        }),
        /cannot be undefined/,
    );
});
