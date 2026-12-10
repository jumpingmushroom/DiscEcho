import '@testing-library/jest-dom/vitest';
import { describe, it, expect, afterEach } from 'vitest';
import { render } from '@testing-library/svelte';
import { liveStatus } from '$lib/store';
import ConnectionStatus from './ConnectionStatus.svelte';

describe('ConnectionStatus', () => {
  afterEach(() => liveStatus.set('connecting'));

  it.each([
    ['connecting', 'CONNECTING', 'var(--text-3)'],
    ['live', 'LIVE', 'var(--accent)'],
    ['reconnecting', 'RECONNECTING', 'var(--warn)'],
  ] as const)('%s shows %s with a matching dot colour', (status, label, colour) => {
    liveStatus.set(status);
    const { getByText, container } = render(ConnectionStatus);
    expect(getByText(label)).toBeInTheDocument();
    expect(container.querySelector('.live-dot')?.getAttribute('style')).toContain(colour);
  });
});
