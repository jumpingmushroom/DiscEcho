import '@testing-library/jest-dom/vitest';
import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { render } from '@testing-library/svelte';
import DesktopDashboard from './DesktopDashboard.svelte';
import { drives, discs, jobs, profiles, settings, bootstrapped } from '$lib/store';
import type { Disc, Drive } from '$lib/wire';

const drive: Drive = {
  id: 'd1',
  model: 'ASUS BW-16D1HT',
  bus: 'sr1',
  dev_path: '/dev/sr1',
  state: 'idle',
  last_seen_at: '2026-12-10T09:00:00Z',
  read_offset: 0,
  current_disc_id: 'disc-1',
};

const awaiting: Disc = {
  id: 'disc-1',
  drive_id: 'd1',
  type: 'DVD',
  title: 'LIGHTHOUSE_KEEPER',
  candidates: [
    {
      source: 'TMDB',
      title: 'The Lighthouse Keeper',
      year: 2011,
      confidence: 90,
      media_type: 'movie',
    },
  ],
  created_at: '2026-12-10T09:00:00Z',
  lifecycle_state: 'awaiting_decision',
};

describe('DesktopDashboard', () => {
  beforeEach(() => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() => new Promise(() => {})),
    );
    drives.set([drive]);
    discs.set({ [awaiting.id]: awaiting });
    jobs.set([]);
    profiles.set([]);
    settings.set({ 'operation.mode': 'manual' });
  });

  afterEach(() => {
    vi.unstubAllGlobals();
    drives.set([]);
    discs.set({});
    settings.set({});
  });

  it('puts awaiting-decision cards above the drive cards so the countdown is in view', () => {
    const { getByText } = render(DesktopDashboard);
    const card = getByText('The Lighthouse Keeper');
    const driveCard = getByText('ASUS BW-16D1HT');
    expect(card.compareDocumentPosition(driveCard) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
  });

  it('says Loading, not "No drives detected", before the first snapshot', () => {
    drives.set([]);
    discs.set({});
    bootstrapped.set(false);
    const { getAllByText, queryByText } = render(DesktopDashboard);
    expect(getAllByText('Loading…').length).toBeGreaterThan(0);
    expect(queryByText('No drives detected.')).toBeNull();
  });

  it('shows "No drives detected" once loaded with no drives', () => {
    drives.set([]);
    discs.set({});
    bootstrapped.set(true);
    const { getByText } = render(DesktopDashboard);
    expect(getByText('No drives detected.')).toBeInTheDocument();
  });
});
