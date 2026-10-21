// Thin fetch wrapper for the gateway. Every error from the backend is RFC 9457
// problem+json; it becomes an ApiError carrying the problem's type, detail,
// and trace_id (handy for looking a failure up in Jaeger).

export const API_URL = process.env.NEXT_PUBLIC_API_URL ?? "http://localhost:8080";

export type Problem = {
  type?: string;
  title?: string;
  status?: number;
  detail?: string;
  trace_id?: string;
  correlation_id?: string;
  [key: string]: unknown;
};

export class ApiError extends Error {
  readonly status: number;
  readonly problem: Problem;

  constructor(status: number, problem: Problem) {
    super(problem.detail || problem.title || `Request failed (${status})`);
    this.status = status;
    this.problem = problem;
  }

  /** The problem type slug, e.g. "insufficient-stock". */
  get kind(): string {
    return (this.problem.type ?? "").replace("urn:squirtle:problem:", "");
  }
}

type TokenSource = () => string | null;
let tokenSource: TokenSource = () => null;
let onUnauthorized: () => void = () => {};

/** Wires the auth store into every request without an import cycle. */
export function configureAuth(source: TokenSource, unauthorized: () => void) {
  tokenSource = source;
  onUnauthorized = unauthorized;
}

export type ApiInit = Omit<RequestInit, "body"> & {
  json?: unknown;
  idempotencyKey?: string;
};

export async function api<T>(path: string, init: ApiInit = {}): Promise<T> {
  const { json, idempotencyKey, headers: rawHeaders, ...rest } = init;
  const headers = new Headers(rawHeaders);
  const token = tokenSource();
  if (token) headers.set("Authorization", `Bearer ${token}`);
  if (json !== undefined) headers.set("Content-Type", "application/json");
  if (idempotencyKey) headers.set("Idempotency-Key", idempotencyKey);

  let res: Response;
  try {
    res = await fetch(API_URL + path, {
      ...rest,
      headers,
      body: json === undefined ? undefined : JSON.stringify(json),
    });
  } catch {
    throw new ApiError(0, { title: "Network error", detail: "Can't reach Squirtle right now. Check that the stack is running." });
  }

  if (res.status === 204) return undefined as T;
  const text = await res.text();
  let data: unknown = undefined;
  if (text) {
    try {
      data = JSON.parse(text);
    } catch {
      data = { detail: text };
    }
  }
  if (!res.ok) {
    if (res.status === 401 && token) onUnauthorized();
    throw new ApiError(res.status, (data as Problem) ?? { title: res.statusText });
  }
  return data as T;
}

/** A fresh Idempotency-Key. */
export function newIdempotencyKey(): string {
  return crypto.randomUUID();
}
