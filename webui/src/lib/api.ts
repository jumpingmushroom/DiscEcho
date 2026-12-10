import type { DiscHistoryResponse } from './wire';
import { authState } from './auth';

// X-DiscEcho is required by the daemon on cookie-authenticated mutations.
async function request(path: string, init: RequestInit): Promise<Response> {
  let res: Response;
  try {
    res = await fetch(path, {
      ...init,
      headers: { ...(init.headers as Record<string, string>), 'X-DiscEcho': '1' },
    });
  } catch (e) {
    // fetch only rejects on network failure; its "Failed to fetch" text
    // was shown to users verbatim.
    if (e instanceof TypeError) {
      throw new Error("Can't reach DiscEcho. Check the connection and try again.");
    }
    throw e;
  }
  if (!res.ok) {
    if (res.status === 401) authState.set('required');
    const body = await res.text().catch(() => '');
    throw new Error(`HTTP ${res.status}: ${body}`);
  }
  return res;
}

const JSON_HEADERS = { 'Content-Type': 'application/json' };

async function sendJSON<T>(method: string, path: string, body?: unknown): Promise<T> {
  const init: RequestInit = { method, headers: JSON_HEADERS };
  if (body !== undefined) init.body = JSON.stringify(body);
  const res = await request(path, init);
  if (res.status === 204) return undefined as T;
  return res.json() as Promise<T>;
}

export async function apiGet<T>(path: string): Promise<T> {
  const res = await request(path, { method: 'GET' });
  return res.json() as Promise<T>;
}

export const apiPost = <T>(path: string, body?: unknown): Promise<T> =>
  sendJSON<T>('POST', path, body);

export const apiPut = <T>(path: string, body: unknown): Promise<T> =>
  sendJSON<T>('PUT', path, body);

export const apiPatch = <T>(path: string, body: unknown): Promise<T> =>
  sendJSON<T>('PATCH', path, body);

export async function apiDelete(path: string): Promise<void> {
  await request(path, { method: 'DELETE' });
}

/**
 * fetchDiscHistory pulls the disc-keyed history page (one row per disc,
 * with derived rip + transcode job IDs) from /api/discs/history. The
 * older /api/history (job-keyed) endpoint still exists for the
 * job-detail panel and ClearHistoryButton.
 */
export async function fetchDiscHistory(limit = 50, offset = 0): Promise<DiscHistoryResponse> {
  const qs = new URLSearchParams({ limit: String(limit), offset: String(offset) });
  return apiGet<DiscHistoryResponse>(`/api/discs/history?${qs.toString()}`);
}

export interface ValidationErrors {
  [field: string]: string;
}

const HTTP_422_PREFIX = 'HTTP 422: ';

/**
 * parseValidationErrors recognises the daemon's 422-response wire
 * format and returns the field-error map. Returns null when the input
 * isn't a 422 Error, when the body isn't JSON, or when the JSON isn't
 * a flat string map.
 *
 * Used by the profile editor to surface server-side validation
 * results inline in the form, falling back to a generic toast on null.
 */
export function parseValidationErrors(e: unknown): ValidationErrors | null {
  if (!(e instanceof Error)) return null;
  if (!e.message.startsWith(HTTP_422_PREFIX)) return null;
  const body = e.message.slice(HTTP_422_PREFIX.length);
  let parsed: unknown;
  try {
    parsed = JSON.parse(body);
  } catch {
    return null;
  }
  if (!parsed || typeof parsed !== 'object' || Array.isArray(parsed)) return null;
  const out: ValidationErrors = {};
  for (const [k, v] of Object.entries(parsed as Record<string, unknown>)) {
    if (typeof v !== 'string') return null;
    out[k] = v;
  }
  return out;
}
