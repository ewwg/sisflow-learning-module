
/**
 * Shared HTTP client for the SisFlow frontend.
 *
 * apiFetch returns the parsed response body:
 * JSON, text, or null for an empty response.
 *
 * Use `json` for JSON request bodies.
 * Use native `body` for FormData, Blob, strings, etc.
 */
export class ApiError extends Error {
    constructor(message, {
        status,
        statusText = "",
        url = "",
        body = null,
    } = {}) {
        super(message);
        this.name = "ApiError";
        this.status = status;
        this.statusText = statusText;
        this.url = url;
        this.body = body;
    }
}

function getErrorMessage(body, status, statusText) {
    if (typeof body === "string" && body.trim()) {
        return body.trim();
    }

    if (body && typeof body === "object") {
        for (const key of ["message", "error", "detail"]) {
            const value = body[key];

            if (typeof value === "string" && value.trim()) {
                return value.trim();
            }
        }
    }

    return `HTTP ${status}${statusText ? ` ${statusText}` : ""}`;
}

async function readResponseBody(response, url) {
    if (response.status === 204 || response.status === 205) {
        return null;
    }

    const text = await response.text();

    if (!text.trim()) {
        return null;
    }

    const contentType =
        response.headers?.get?.("content-type") || "";

    const isJSON =
        /(?:application|text)\/(?:[\w.+-]*\+)?json\b/i.test(contentType);

    if (!isJSON) {
        return text;
    }

    try {
        return JSON.parse(text);
    } catch {
        if (!response.ok) {
            return text;
        }

        throw new ApiError(`Invalid JSON response from ${url}`, {
            status: response.status,
            statusText: response.statusText,
            url,
            body: text,
        });
    }
}

export async function apiFetch(input, options = {}) {
    const url = String(input);

    const hasJSON =
        Object.prototype.hasOwnProperty.call(options, "json");

    const { json, ...fetchOptions } = options;

    if (
        hasJSON &&
        Object.prototype.hasOwnProperty.call(fetchOptions, "body")
    ) {
        throw new TypeError('Use either "json" or "body", not both.');
    }

    if (hasJSON && json === undefined) {
        throw new TypeError('The "json" option cannot be undefined.');
    }

    if (hasJSON) {
        const headers = new Headers(fetchOptions.headers);

        if (!headers.has("content-type")) {
            headers.set("Content-Type", "application/json");
        }

        fetchOptions.headers = headers;
        fetchOptions.body = JSON.stringify(json);
    }

    const response = await fetch(input, fetchOptions);
    const body = await readResponseBody(response, url);

    if (!response.ok) {
        throw new ApiError(
            getErrorMessage(body, response.status, response.statusText),
            {
                status: response.status,
                statusText: response.statusText,
                url,
                body,
            },
        );
    }

    return body;
}
