import '@testing-library/jest-dom/vitest';
import { describe, it, expect, vi, beforeEach } from 'vitest';
import { render, waitFor } from '@testing-library/svelte';
import { tick } from 'svelte';

const bootstrapMock = vi.fn();
const connectMock = vi.fn();
const disconnectMock = vi.fn();
const checkAuthMock = vi.fn();

vi.mock('$app/stores', async () => {
  const { writable } = await import('svelte/store');
  return { page: writable({ url: new URL('http://localhost/') }) };
});

vi.mock('$lib/pwa', async () => {
  const { writable } = await import('svelte/store');
  return { updateAvailable: writable(false), applyUpdate: vi.fn(), initPWA: vi.fn() };
});

vi.mock('$lib/store', async () => {
  const actual = await vi.importActual<typeof import('$lib/store')>('$lib/store');
  return {
    ...actual,
    bootstrap: (...args: unknown[]) => bootstrapMock(...args),
    connect: (...args: unknown[]) => connectMock(...args),
  };
});

vi.mock('$lib/auth', async () => {
  const actual = await vi.importActual<typeof import('$lib/auth')>('$lib/auth');
  return { ...actual, checkAuth: (...args: unknown[]) => checkAuthMock(...args) };
});

import { authState, type AuthState } from '$lib/auth';
import Layout from './+layout.svelte';

// Mirrors the real checkAuth: resolves the state and publishes it.
function checkAuthResolves(state: AuthState) {
  checkAuthMock.mockImplementation(async () => {
    authState.set(state);
    return state;
  });
}

describe('+layout auth gate', () => {
  beforeEach(() => {
    authState.set('checking');
    bootstrapMock.mockReset().mockResolvedValue(undefined);
    disconnectMock.mockReset();
    connectMock.mockReset().mockReturnValue(disconnectMock);
    checkAuthMock.mockReset();
  });

  it('does not bootstrap while required', async () => {
    checkAuthResolves('required');
    const { findByTestId, queryByText } = render(Layout);
    expect(await findByTestId('sign-in')).toBeInTheDocument();
    expect(bootstrapMock).not.toHaveBeenCalled();
    expect(connectMock).not.toHaveBeenCalled();
    expect(queryByText('Dashboard')).toBeNull();
  });

  it('bootstraps when open', async () => {
    checkAuthResolves('open');
    const { findByText, queryByTestId } = render(Layout);
    expect(await findByText('Dashboard')).toBeInTheDocument();
    await waitFor(() => expect(connectMock).toHaveBeenCalledTimes(1));
    expect(bootstrapMock).toHaveBeenCalledTimes(1);
    expect(queryByTestId('sign-in')).toBeNull();
  });

  it('bootstraps after sign-in', async () => {
    checkAuthResolves('required');
    const { findByTestId, findByText } = render(Layout);
    await findByTestId('sign-in');
    authState.set('signed-in');
    expect(await findByText('Dashboard')).toBeInTheDocument();
    await waitFor(() => expect(connectMock).toHaveBeenCalledTimes(1));
    expect(bootstrapMock).toHaveBeenCalledTimes(1);
  });

  it('disconnects on sign-out and restarts on the next sign-in', async () => {
    checkAuthResolves('signed-in');
    const { findByTestId } = render(Layout);
    await waitFor(() => expect(connectMock).toHaveBeenCalledTimes(1));
    authState.set('required');
    await findByTestId('sign-in');
    expect(disconnectMock).toHaveBeenCalledTimes(1);
    authState.set('signed-in');
    await waitFor(() => expect(connectMock).toHaveBeenCalledTimes(2));
    expect(bootstrapMock).toHaveBeenCalledTimes(2);
  });

  it('stays connected when the state flips from signed-in to open', async () => {
    checkAuthResolves('signed-in');
    render(Layout);
    await waitFor(() => expect(connectMock).toHaveBeenCalledTimes(1));
    authState.set('open');
    await tick();
    expect(bootstrapMock).toHaveBeenCalledTimes(1);
    expect(connectMock).toHaveBeenCalledTimes(1);
    expect(disconnectMock).not.toHaveBeenCalled();
  });

  it('renders nothing but background while checking', async () => {
    checkAuthMock.mockReturnValue(new Promise(() => {}));
    const { container, queryByTestId, queryByText } = render(Layout);
    await tick();
    expect(container.querySelector('.aurora-ribbon')).not.toBeNull();
    expect(queryByTestId('sign-in')).toBeNull();
    expect(queryByText('Dashboard')).toBeNull();
    expect(bootstrapMock).not.toHaveBeenCalled();
  });
});
