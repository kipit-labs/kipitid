/** A failed request, read from the app's error JSON ({error or message, code, params, field}). */
export class ApiError extends Error {
  readonly status: number;
  /** Names the error for the UI, which shows errors.<code> in its language. */
  readonly code?: string;
  /** Values the message for code is built from, e.g. a length limit. */
  readonly params?: Record<string, string | number>;
  /** The input at fault. */
  readonly field?: string;

  constructor(
    status: number,
    message: string,
    details: { code?: string; params?: Record<string, string | number>; field?: string } = {},
  ) {
    super(message);
    this.name = "ApiError";
    this.status = status;
    this.code = details.code;
    this.params = details.params;
    this.field = details.field;
  }
}

/** Fetches url with the session cookie; JSON in and out, undefined for a 204. */
export async function request<T>(url: string, init: RequestInit = {}): Promise<T> {
  const headers = new Headers(init.headers);
  if (init.body) headers.set("Content-Type", "application/json");
  const res = await fetch(url, { ...init, headers, credentials: "same-origin" });
  if (!res.ok) {
    let body: { error?: string; message?: string; code?: string; params?: Record<string, string | number>; field?: string } = {};
    try {
      body = await res.json();
    } catch {
      // Non-JSON error body.
    }
    throw new ApiError(res.status, body.error ?? body.message ?? res.statusText, body);
  }
  return res.status === 204 ? (undefined as T) : ((await res.json()) as T);
}
