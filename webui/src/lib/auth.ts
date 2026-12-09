import { get, writable } from 'svelte/store';

export type AuthState = 'checking' | 'open' | 'signed-in' | 'required';

export const authState = writable<AuthState>('checking');

// Raw fetch (not api.ts) so a 401 from POST /api/auth doesn't trip the
// global 401 handler, and to avoid an import cycle.
const CSRF = { 'X-DiscEcho': '1' };

export async function checkAuth(): Promise<AuthState> {
  // Unreachable daemon: 'open' only at startup; mid-session (e.g. a daemon
  // restart seen by the SSE burst check) keep the current state.
  let next: AuthState = get(authState) === 'checking' ? 'open' : get(authState);
  try {
    const res = await fetch('/api/auth', { method: 'GET' });
    if (res.ok && res.status === 200) {
      const body = (await res.json()) as { required: boolean; authenticated: boolean };
      next = !body.required ? 'open' : body.authenticated ? 'signed-in' : 'required';
    }
  } catch {
    // fall through to 'open'
  }
  authState.set(next);
  return next;
}

export async function signIn(token: string): Promise<boolean> {
  const res = await fetch('/api/auth', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json', ...CSRF },
    body: JSON.stringify({ token }),
  });
  if (res.status === 204) {
    authState.set('signed-in');
    return true;
  }
  if (res.status === 401) return false;
  throw new Error(`HTTP ${res.status}`);
}

export async function signOut(): Promise<void> {
  const res = await fetch('/api/auth', { method: 'DELETE', headers: CSRF });
  if (!res.ok) throw new Error(`HTTP ${res.status}`);
  authState.set('required');
}
