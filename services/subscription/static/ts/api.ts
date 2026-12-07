// The contract of the page with the REST API. The types repeat the bodies of
// services/subscription/internal/transport/http/dto field by field: a renamed field fails the compilation here,
// not the page in the browser.

/** The body of POST /api/v1/subscribe. */
export interface SubscribeRequest {
  email: string;
  repository: string;
}

/** The body of a successful action. */
export interface MessageResponse {
  message: string;
}

/** One entry of the subscription list; the API never returns the token. */
export interface SubscriptionResponse {
  id: number;
  email: string;
  repository_name: string;
  confirmed: boolean;
  last_seen_tag: string | null;
  /** RFC 3339 time in UTC. */
  created_at: string;
}

/** The body of GET /api/v1/subscriptions. */
export interface ListResponse {
  subscriptions: SubscriptionResponse[];
  total: number;
}

/** The body of a failed request: one error, or several validation errors. */
export interface ErrorBody {
  error?: string;
  errors?: string[];
}

/** What a call ended with: an answer of the API, successful or not, or no answer at all. */
export type ApiResult<T> =
  | { kind: 'ok'; status: number; body: T }
  | { kind: 'error'; status: number; body: ErrorBody; requestId: string | null }
  | { kind: 'network' };

const headerAPIKey = 'X-API-Key';
const headerRequestID = 'X-Request-ID';

async function call<T>(path: string, init: RequestInit, apiKey: string): Promise<ApiResult<T>> {
  const headers = new Headers(init.headers);
  headers.set(headerAPIKey, apiKey);
  let response: Response;
  try {
    response = await fetch(path, { ...init, headers });
  } catch {
    return { kind: 'network' };
  }
  let body: unknown = {};
  try {
    body = await response.json();
  } catch {
    // An answer that is not JSON (a proxy error page) is reported by its status alone.
  }
  if (response.ok) {
    return { kind: 'ok', status: response.status, body: body as T };
  }
  return {
    kind: 'error',
    status: response.status,
    body: body as ErrorBody,
    requestId: response.headers.get(headerRequestID),
  };
}

/** POST /api/v1/subscribe. */
export function subscribe(apiKey: string, request: SubscribeRequest): Promise<ApiResult<MessageResponse>> {
  return call('/api/v1/subscribe', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(request),
  }, apiKey);
}

/** GET /api/v1/subscriptions?email=. */
export function listSubscriptions(apiKey: string, email: string): Promise<ApiResult<ListResponse>> {
  return call(`/api/v1/subscriptions?email=${encodeURIComponent(email)}`, { method: 'GET' }, apiKey);
}
