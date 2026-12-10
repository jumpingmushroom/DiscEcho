import '@testing-library/jest-dom/vitest';
import { describe, it, expect, afterEach } from 'vitest';
import { render } from '@testing-library/svelte';
import { liveStatus } from '$lib/store';
import ConnectionBanner from './ConnectionBanner.svelte';

describe('ConnectionBanner', () => {
  afterEach(() => liveStatus.set('connecting'));

  it('warns that data may be stale while reconnecting', () => {
    liveStatus.set('reconnecting');
    const { getByRole } = render(ConnectionBanner);
    expect(getByRole('status')).toHaveTextContent(/Connection to DiscEcho lost/);
  });

  it('stays hidden while live or first connecting', () => {
    liveStatus.set('live');
    const { queryByRole } = render(ConnectionBanner);
    expect(queryByRole('status')).toBeNull();
  });
});
