import { AUTH_STORAGE_KEY, AUTH_CHANGED_EVENT, clearStoredSession } from "@/lib/auth";
import type { ApiErrorResponse } from "@/types/api";

const API_PREFIX = "/api/v1";

export class ApiError extends Error {
  status: number;
  data?: unknown;

  constructor(status: number, message: string, data?: unknown) {
    super(message);
    this.name = "ApiError";
    this.status = status;
    this.data = data;
  }
}

export function getApiBaseUrl() {
  // Same-origin: next.config.ts proxies /api/v1/* to the backend, which
  // avoids mixed-content errors when the site is served over HTTPS.
  return API_PREFIX;
}

export function getStoredAuthToken() {
  if (typeof window === "undefined") {
    return null;
  }

  return window.localStorage.getItem(AUTH_STORAGE_KEY);
}

function notifyUnauthorized() {
  if (typeof window === "undefined") {
    return;
  }

  clearStoredSession();
  window.dispatchEvent(new Event(AUTH_CHANGED_EVENT));
  if (window.location.pathname !== "/login") {
    window.location.href = "/login";
  }
}

function extractErrorMessage(payload: unknown) {
  if (payload && typeof payload === "object" && "error" in payload) {
    const message = (payload as ApiErrorResponse).error;
    if (typeof message === "string" && message.trim().length > 0) {
      return message;
    }
  }

  return null;
}

async function parseResponse<T>(response: Response) {
  if (response.status === 204) {
    return undefined as T;
  }

  const text = await response.text();
  if (!text) {
    return undefined as T;
  }

  try {
    return JSON.parse(text) as T;
  } catch {
    return text as T;
  }
}

async function request<T>(path: string, init: RequestInit = {}, authenticated = true) {
  const headers = new Headers(init.headers ?? {});
  const hasBody = init.body !== undefined && init.body !== null;

  const isFormData = typeof FormData !== "undefined" && init.body instanceof FormData;

  if (hasBody && !isFormData && !headers.has("Content-Type")) {
    headers.set("Content-Type", "application/json");
  }

  if (authenticated) {
    const token = getStoredAuthToken();
    if (token) {
      headers.set("Authorization", "Bearer " + token);
    }
  }

  const response = await fetch(`${getApiBaseUrl()}${path}`, {
    ...init,
    headers,
  });

  const payload = await parseResponse<unknown>(response);

  if (response.status === 401) {
    notifyUnauthorized();
    throw new ApiError(401, "Your session expired. Please log in again.", payload);
  }

  if (!response.ok) {
    throw new ApiError(
      response.status,
      extractErrorMessage(payload) ?? `Request failed with status ${response.status}`,
      payload,
    );
  }

  return payload as T;
}

export async function apiFetch<T>(path: string, init?: RequestInit) {
  return request<T>(path, init, true);
}

export async function publicApiFetch<T>(path: string, init?: RequestInit) {
  return request<T>(path, init, false);
}
