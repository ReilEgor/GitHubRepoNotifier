// The contract of the page with the REST API. The types repeat the bodies of
// services/subscription/internal/transport/http/dto field by field: a renamed field fails the compilation here,
// not the page in the browser.
const headerAPIKey = 'X-API-Key';
const headerRequestID = 'X-Request-ID';
async function call(path, init, apiKey) {
    const headers = new Headers(init.headers);
    headers.set(headerAPIKey, apiKey);
    let response;
    try {
        response = await fetch(path, { ...init, headers });
    }
    catch {
        return { kind: 'network' };
    }
    let body = {};
    try {
        body = await response.json();
    }
    catch {
        // An answer that is not JSON (a proxy error page) is reported by its status alone.
    }
    if (response.ok) {
        return { kind: 'ok', status: response.status, body: body };
    }
    return {
        kind: 'error',
        status: response.status,
        body: body,
        requestId: response.headers.get(headerRequestID),
    };
}
/** POST /api/v1/subscribe. */
export function subscribe(apiKey, request) {
    return call('/api/v1/subscribe', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify(request),
    }, apiKey);
}
/** GET /api/v1/subscriptions?email=. */
export function listSubscriptions(apiKey, email) {
    return call(`/api/v1/subscriptions?email=${encodeURIComponent(email)}`, { method: 'GET' }, apiKey);
}
