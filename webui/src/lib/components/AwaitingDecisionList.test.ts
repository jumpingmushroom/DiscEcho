import '@testing-library/jest-dom/vitest';
import { describe, it, expect, beforeEach, afterEach, vi } from 'vitest';
import { render, fireEvent } from '@testing-library/svelte';
import { tick } from 'svelte';
import AwaitingDecisionList from './AwaitingDecisionList.svelte';
import { discs, jobs, profiles } from '$lib/store';
import type { Disc, Job, Profile } from '$lib/wire';

const baseProfile: Profile = {
  id: 'p-dvd',
  disc_type: 'DVD',
  name: 'DVD-Movie',
  engine: 'HandBrake',
  format: 'MP4',
  preset: '',
  container: 'MP4',
  video_codec: 'x264',
  quality_preset: '',
  hdr_pipeline: '',
  drive_policy: 'any',
  options: {},
  output_path_template: '{{.Title}}.mp4',
  enabled: true,
  step_count: 7,
  created_at: '2026-05-07T12:00:00Z',
  updated_at: '2026-05-07T12:00:00Z',
};

function disc(id: string, opts: Partial<Disc> = {}): Disc {
  return {
    id,
    drive_id: 'd1',
    type: 'DVD',
    candidates: [
      { source: 'TMDB', title: `Disc ${id}`, year: 2020, confidence: 0, media_type: 'movie' },
    ],
    created_at: `2026-05-12T10:00:0${id}Z`,
    ...opts,
  };
}

function job(discID: string, state: Job['state']): Job {
  return {
    id: `job-${discID}`,
    disc_id: discID,
    drive_id: 'd1',
    profile_id: 'p-dvd',
    state,
    progress: 0,
    created_at: '2026-05-12T10:00:00Z',
  };
}

describe('AwaitingDecisionList', () => {
  beforeEach(() => {
    // Freeze the clock near the fixtures so the 24 h recent-failure window
    // is deterministic. Only Date is faked; svelte ticks stay real.
    vi.useFakeTimers({ toFake: ['Date'] });
    vi.setSystemTime(new Date('2026-05-12T12:00:00Z'));
    profiles.set([baseProfile]);
    discs.set({});
    jobs.set([]);
  });

  afterEach(() => {
    vi.useRealTimers();
  });

  it('renders nothing when no discs need decision', async () => {
    const { container } = render(AwaitingDecisionList);
    await tick();
    expect(container.querySelector('[data-testid="awaiting-decision-list"]')).toBeNull();
  });

  it('shows discs with candidates and no job', async () => {
    discs.set({ '1': disc('1'), '2': disc('2') });
    const { getAllByText } = render(AwaitingDecisionList);
    await tick();
    expect(getAllByText(/Awaiting decision/i).length).toBe(2);
  });

  it('hides a disc that has a done job', async () => {
    discs.set({ '1': disc('1') });
    jobs.set([job('1', 'done')]);
    const { container } = render(AwaitingDecisionList);
    await tick();
    expect(container.querySelector('[data-testid="awaiting-decision-list"]')).toBeNull();
  });

  it('surfaces a disc whose only prior jobs failed', async () => {
    discs.set({ '1': disc('1') });
    jobs.set([
      { ...job('1', 'failed'), id: 'job-a' },
      { ...job('1', 'failed'), id: 'job-b' },
    ]);
    const { container, queryAllByText } = render(AwaitingDecisionList);
    await tick();
    expect(container.querySelector('[data-testid="awaiting-decision-list"]')).not.toBeNull();
    expect(container.querySelectorAll('[data-testid="recent-failure"]').length).toBe(1);
    expect(queryAllByText(/Awaiting decision/i).length).toBe(0);
  });

  it('surfaces a disc whose only prior job was interrupted', async () => {
    discs.set({ '1': disc('1') });
    jobs.set([job('1', 'interrupted')]);
    const { container, queryAllByText } = render(AwaitingDecisionList);
    await tick();
    expect(container.querySelector('[data-testid="awaiting-decision-list"]')).not.toBeNull();
    expect(container.querySelectorAll('[data-testid="recent-failure"]').length).toBe(1);
    expect(queryAllByText(/Awaiting decision/i).length).toBe(0);
  });

  it('hides a disc whose job is running', async () => {
    discs.set({ '1': disc('1') });
    jobs.set([job('1', 'running')]);
    const { container } = render(AwaitingDecisionList);
    await tick();
    expect(container.querySelector('[data-testid="awaiting-decision-list"]')).toBeNull();
  });

  it('hides a disc whose job is queued', async () => {
    discs.set({ '1': disc('1') });
    jobs.set([job('1', 'queued')]);
    const { container } = render(AwaitingDecisionList);
    await tick();
    expect(container.querySelector('[data-testid="awaiting-decision-list"]')).toBeNull();
  });

  it('surfaces a disc whose only prior job was cancelled (retry intent)', async () => {
    discs.set({ '1': disc('1') });
    jobs.set([job('1', 'cancelled')]);
    const { container, queryAllByText } = render(AwaitingDecisionList);
    await tick();
    expect(container.querySelector('[data-testid="awaiting-decision-list"]')).not.toBeNull();
    expect(container.querySelectorAll('[data-testid="recent-failure"]').length).toBe(1);
    expect(queryAllByText(/Awaiting decision/i).length).toBe(0);
  });

  it('hides active/done discs and surfaces only failed/cancelled/interrupted/no-job', async () => {
    discs.set({
      '1': disc('1'), // queued → hidden (active job)
      '2': disc('2'), // running → hidden (active job)
      '3': disc('3'), // done → hidden
      '4': disc('4'), // failed → shown (retry intent)
      '5': disc('5'), // cancelled → shown (retry intent)
      '6': disc('6'), // no job → shown
    });
    jobs.set([
      job('1', 'queued'),
      job('2', 'running'),
      job('3', 'done'),
      job('4', 'failed'),
      job('5', 'cancelled'),
    ]);
    const { container, getAllByText, queryByText } = render(AwaitingDecisionList);
    await tick();
    // Disc 3 (done) should never be shown; discs 1 and 2 (active) should be hidden.
    // Disc 6 (no job) gets a full card; discs 4 and 5 get compact failure rows.
    expect(getAllByText(/Awaiting decision/i).length).toBe(1);
    expect(container.querySelectorAll('[data-testid="recent-failure"]').length).toBe(2);
    expect(queryByText('Disc 3')).toBeNull();
    expect(queryByText('Disc 1')).toBeNull();
    expect(queryByText('Disc 2')).toBeNull();
  });

  it('hides an older disc with no jobs in $jobs whose lifecycle says it was handled', async () => {
    discs.set({
      '1': disc('1', { lifecycle_state: 'done' }),
      '2': disc('2', { lifecycle_state: 'awaiting_encode' }),
    });
    const { container } = render(AwaitingDecisionList);
    await tick();
    expect(container.querySelector('[data-testid="awaiting-decision-list"]')).toBeNull();
  });

  it('surfaces an older failed disc with no jobs in $jobs, without an auto-rip countdown', async () => {
    discs.set({
      '1': disc('1', {
        lifecycle_state: 'failed',
        candidates: [{ source: 'TMDB', title: 'Sure Thing', confidence: 95, media_type: 'movie' }],
      }),
    });
    const { container, queryByText } = render(AwaitingDecisionList);
    await tick();
    expect(container.querySelectorAll('[data-testid="recent-failure"]').length).toBe(1);
    expect(queryByText(/Auto-rip in/)).toBeNull();
  });

  it('prefers live $jobs over a stale lifecycle_state', async () => {
    discs.set({ '1': disc('1', { lifecycle_state: 'awaiting_decision' }) });
    jobs.set([job('1', 'running')]);
    const { container } = render(AwaitingDecisionList);
    await tick();
    expect(container.querySelector('[data-testid="awaiting-decision-list"]')).toBeNull();
  });

  it('caps the list at 3 cards', async () => {
    discs.set({
      '1': disc('1'),
      '2': disc('2'),
      '3': disc('3'),
      '4': disc('4'),
      '5': disc('5'),
    });
    const { getAllByText } = render(AwaitingDecisionList);
    await tick();
    expect(getAllByText(/Awaiting decision/i).length).toBe(3);
  });

  it('surfaces audio CDs even when MusicBrainz returned no candidates', async () => {
    // Pre-fix this disc would have been filtered out and the dashboard
    // would have silently snapped back to idle after the insert.
    discs.set({
      '1': disc('1', { type: 'AUDIO_CD', candidates: [], title: '' }),
    });
    const { getAllByText } = render(AwaitingDecisionList);
    await tick();
    expect(getAllByText(/Awaiting decision/i).length).toBe(1);
  });

  it('shows a failed disc as a compact row with its title and error', async () => {
    discs.set({ '1': disc('1', { title: 'The Lighthouse Keeper' }) });
    jobs.set([{ ...job('1', 'failed'), error_message: 'MSG:5010 Failed to open disc' }]);
    const { getByTestId, getByText, getByRole } = render(AwaitingDecisionList);
    await tick();
    const row = getByTestId('recent-failure');
    expect(row.textContent).toContain('The Lighthouse Keeper');
    expect(getByText(/Rip failed: MSG:5010 Failed to open disc/)).toBeInTheDocument();
    expect(getByRole('link', { name: 'View job' })).toHaveAttribute('href', '/jobs/job-1');
  });

  it('Retry… expands the full card for a failed disc, without a countdown', async () => {
    discs.set({
      '1': disc('1', {
        candidates: [{ source: 'TMDB', title: 'Sure Thing', confidence: 95, media_type: 'movie' }],
      }),
    });
    jobs.set([job('1', 'failed')]);
    const { getByRole, getAllByText, queryByText } = render(AwaitingDecisionList);
    await tick();
    await fireEvent.click(getByRole('button', { name: 'Retry…' }));
    expect(getAllByText(/Awaiting decision/i).length).toBe(1);
    expect(queryByText(/Auto-rip in/)).toBeNull();
  });

  it('drops failures older than 24 hours from the dashboard', async () => {
    discs.set({ '1': disc('1') });
    jobs.set([{ ...job('1', 'failed'), finished_at: '2026-05-11T11:59:00Z' }]);
    const { container } = render(AwaitingDecisionList);
    await tick();
    expect(container.querySelector('[data-testid="awaiting-decision-list"]')).toBeNull();
  });

  it('does not cap recent failures at 3', async () => {
    discs.set({ '1': disc('1'), '2': disc('2'), '3': disc('3'), '4': disc('4') });
    jobs.set(['1', '2', '3', '4'].map((id) => job(id, 'failed')));
    const { container } = render(AwaitingDecisionList);
    await tick();
    expect(container.querySelectorAll('[data-testid="recent-failure"]').length).toBe(4);
  });
});
