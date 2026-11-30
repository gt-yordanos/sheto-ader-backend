import type { ApiErrorShape, SessionTokens } from "../types";

const STORAGE_KEY = "sheto-admin-session";
const BASE = "/admin/v1";

export class ApiError extends Error implements ApiErrorShape {
  code: string;
  details?: Record<string, unknown>;
  request_id: string;
  status: number;

  constructor(shape: ApiErrorShape) {
    super(shape.message);
    this.name = "ApiError";
    this.code = shape.code;
    this.details = shape.details;
    this.request_id = shape.request_id;
    this.status = shape.status;
  }
}

export function loadSession(): SessionTokens | null {
  const raw = sessionStorage.getItem(STORAGE_KEY);
  if (!raw) return null;
  try {
    return JSON.parse(raw) as SessionTokens;
  } catch {
    sessionStorage.removeItem(STORAGE_KEY);
    return null;
  }
}

export function saveSession(session: SessionTokens | null): void {
  if (session) sessionStorage.setItem(STORAGE_KEY, JSON.stringify(session));
  else sessionStorage.removeItem(STORAGE_KEY);
}

export interface SuccessInfo {
  method: string;
  path: string;
  request_id: string;
}

let successListener: ((info: SuccessInfo) => void) | null = null;

export function onSuccess(listener: (info: SuccessInfo) => void): () => void {
  successListener = listener;
  return () => {
    if (successListener === listener) successListener = null;
  };
}

export interface RequestOptions {
  method?: string;
  body?: unknown;
  stepUpToken?: string;
  auth?: boolean;
}

async function parseResponse(response: Response): Promise<unknown> {
  if (response.status === 204) return null;
  const text = await response.text();
  if (!text) return null;
  try {
    return JSON.parse(text);
  } catch {
    return text;
  }
}

function errorFrom(response: Response, payload: unknown): ApiError {
  const envelope = payload as { error?: Partial<ApiErrorShape> } | undefined;
  return new ApiError({
    code: envelope?.error?.code ?? "REQUEST_FAILED",
    message: envelope?.error?.message ?? "Request failed",
    details: envelope?.error?.details,
    request_id: envelope?.error?.request_id ?? response.headers.get("X-Request-ID") ?? "",
    status: response.status,
  });
}

async function refreshSession(): Promise<SessionTokens | null> {
  const session = loadSession();
  if (!session?.refresh_token) return null;
  const response = await fetch(`${BASE}/auth/refresh`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ refresh_token: session.refresh_token }),
  });
  const payload = await parseResponse(response);
  if (!response.ok) {
    saveSession(null);
    return null;
  }
  const next = payload as SessionTokens;
  saveSession(next);
  return next;
}

export async function request<T>(path: string, options: RequestOptions = {}, retry = true): Promise<T> {
  const session = loadSession();
  const headers: Record<string, string> = {};
  if (options.body !== undefined) headers["Content-Type"] = "application/json";
  if (options.auth !== false && session?.access_token) headers.Authorization = `Bearer ${session.access_token}`;
  if (options.stepUpToken) headers["X-Step-Up-Token"] = options.stepUpToken;

  const response = await fetch(`${BASE}${path}`, {
    method: options.method ?? "GET",
    headers,
    body: options.body === undefined ? undefined : JSON.stringify(options.body),
  });
  const payload = await parseResponse(response);
  if (response.ok) {
    const method = options.method ?? "GET";
    if (method !== "GET" && successListener) {
      successListener({
        method,
        path,
        request_id: response.headers.get("X-Request-ID") ?? "",
      });
    }
    return payload as T;
  }
  if (response.status === 401 && retry && session?.refresh_token) {
    const next = await refreshSession();
    if (next) return request<T>(path, options, false);
  }
  throw errorFrom(response, payload);
}

export const api = {
  get: <T>(path: string, stepUpToken?: string) => request<T>(path, { stepUpToken }),
  post: <T>(path: string, body?: unknown, stepUpToken?: string) => request<T>(path, { method: "POST", body, stepUpToken }),
  put: <T>(path: string, body?: unknown, stepUpToken?: string) => request<T>(path, { method: "PUT", body, stepUpToken }),
  patch: <T>(path: string, body?: unknown, stepUpToken?: string) => request<T>(path, { method: "PATCH", body, stepUpToken }),
  del: <T>(path: string, stepUpToken?: string) => request<T>(path, { method: "DELETE", stepUpToken }),
};
