import '@testing-library/jest-dom/vitest';
import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { render, fireEvent, waitFor } from '@testing-library/svelte';
import { get } from 'svelte/store';

const signOutMock = vi.fn();

vi.mock('$app/stores', async () => {
  const { writable } = await import('svelte/store');
  return { page: writable({ url: new URL('http://localhost/settings') }) };
});

vi.mock('$lib/auth', async () => {
  const actual = await vi.importActual<typeof import('$lib/auth')>('$lib/auth');
  return { ...actual, signOut: (...args: unknown[]) => signOutMock(...args) };
});

import { authState } from '$lib/auth';
import { toasts } from '$lib/toasts';
import { settings } from '$lib/store';
import Settings from './Settings.svelte';

describe('Settings sign out', () => {
  beforeEach(() => {
    signOutMock.mockReset().mockResolvedValue(undefined);
    toasts.set([]);
    // Child sections fetch on mount; keep them loading forever.
    vi.stubGlobal(
      'fetch',
      vi.fn(() => new Promise(() => {})),
    );
  });

  afterEach(() => {
    vi.unstubAllGlobals();
  });

  it('hides Sign out when no token is configured', () => {
    authState.set('open');
    const { queryByText } = render(Settings);
    expect(queryByText('Sign out')).toBeNull();
  });

  it('clicking Sign out calls signOut', async () => {
    authState.set('signed-in');
    const { getByText } = render(Settings);
    await fireEvent.click(getByText('Sign out'));
    expect(signOutMock).toHaveBeenCalledTimes(1);
  });

  it('toasts when sign out cannot reach the daemon', async () => {
    authState.set('signed-in');
    signOutMock.mockRejectedValue(new TypeError('Failed to fetch'));
    const { getByText } = render(Settings);
    await fireEvent.click(getByText('Sign out'));
    await waitFor(() =>
      expect(get(toasts)).toContainEqual(expect.objectContaining({ kind: 'error' })),
    );
  });
});

describe('Settings library summary', () => {
  beforeEach(() => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() => new Promise(() => {})),
    );
  });

  afterEach(() => {
    vi.unstubAllGlobals();
    settings.set({});
  });

  it('shows the common parent of the per-media library roots', () => {
    settings.set({
      'library.movies': '/library/movies',
      'library.tv': '/library/tv',
      'library.music': '/library/music',
      'library.games': '/library/games',
      'library.data': '/library/data',
    });
    const { getByText } = render(Settings);
    expect(getByText('Library: /library')).toBeInTheDocument();
  });

  it('shows a dash when no library roots are set', () => {
    settings.set({});
    const { getByText } = render(Settings);
    expect(getByText('Library: —')).toBeInTheDocument();
  });
});
