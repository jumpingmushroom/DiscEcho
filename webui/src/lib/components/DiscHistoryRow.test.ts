import '@testing-library/jest-dom/vitest';
import { afterEach, beforeEach, describe, it, expect, vi } from 'vitest';
import { render, fireEvent, cleanup } from '@testing-library/svelte';
import DiscHistoryRow from './DiscHistoryRow.svelte';
import type { DiscHistoryRow as RowT, DiscLifecycleState, Job } from '$lib/wire';
import * as store from '$lib/store';
import { jobs } from '$lib/store';
import * as toastsMod from '$lib/toasts';

afterEach(() => {
  cleanup();
  vi.restoreAllMocks();
  jobs.set([]);
});

const baseRow = (lifecycle: DiscLifecycleState, overrides: Partial<RowT> = {}): RowT => ({
  disc: {
    id: 'd1',
    drive_id: 'drv1',
    type: 'DVD',
    title: 'Jackass Volume Three',
    year: 2002,
    runtime_seconds: 4560,
    candidates: [],
    created_at: '2026-05-19T08:25:40Z',
    lifecycle_state: lifecycle,
  },
  latest_rip_job_id: 'r1',
  first_attempt_at: '2026-05-19T08:25:40Z',
  output_bytes: 6_150_364_234,
  ...overrides,
});

const doneRipJob: Job = {
  id: 'r1',
  disc_id: 'd1',
  profile_id: 'p1',
  kind: 'rip',
  state: 'done',
  progress: 100,
  output_bytes: 6_150_364_234,
  started_at: '2026-05-19T08:25:40Z',
  finished_at: '2026-05-19T08:45:40Z',
  created_at: '2026-05-19T08:25:40Z',
};

describe('DiscHistoryRow', () => {
  it('renders title and lifecycle pill', () => {
    const { getByTestId } = render(DiscHistoryRow, { props: { row: baseRow('done') } });
    expect(getByTestId('disc-history-row').textContent).toContain('Jackass Volume Three');
    expect(getByTestId('lifecycle-pill').textContent?.trim()).toBe('Done');
  });

  it('shows Re-rip for done rows', () => {
    const { getByTestId } = render(DiscHistoryRow, { props: { row: baseRow('done') } });
    expect(getByTestId('disc-history-action').textContent?.trim()).toBe('Re-rip');
  });

  it('shows Stop for in-flight rows', () => {
    const { getByTestId } = render(DiscHistoryRow, {
      props: { row: baseRow('encoding', { latest_transcode_job_id: 't1' }) },
    });
    expect(getByTestId('disc-history-action').textContent?.trim()).toBe('Stop');
  });

  it('shows Retry for failed rows', () => {
    const { getByTestId } = render(DiscHistoryRow, { props: { row: baseRow('failed') } });
    expect(getByTestId('disc-history-action').textContent?.trim()).toBe('Retry');
  });

  it('emits navigate(latest_rip_job_id) when the body is clicked', async () => {
    const { getByTestId, component } = render(DiscHistoryRow, {
      props: { row: baseRow('done') },
    });
    const onNav = vi.fn();
    component.$on('navigate', onNav);
    await fireEvent.click(getByTestId('disc-history-body'));
    expect(onNav).toHaveBeenCalled();
    expect(onNav.mock.calls[0][0].detail).toBe('r1');
  });

  it('first Re-rip click asks to confirm and does not start a rip', async () => {
    jobs.set([doneRipJob]);
    const startSpy = vi.spyOn(store, 'startDisc').mockResolvedValue({} as never);
    const { getByTestId } = render(DiscHistoryRow, { props: { row: baseRow('done') } });
    await fireEvent.click(getByTestId('disc-history-action'));
    expect(getByTestId('disc-history-action').textContent?.trim()).toBe('Confirm re-rip?');
    expect(startSpy).not.toHaveBeenCalled();
  });

  it('a confirmed Re-rip shows a queued toast', async () => {
    jobs.set([doneRipJob]);
    vi.spyOn(store, 'startDisc').mockResolvedValue({} as never);
    const toastSpy = vi.spyOn(toastsMod, 'pushToast');
    const { getByTestId } = render(DiscHistoryRow, { props: { row: baseRow('done') } });
    await fireEvent.click(getByTestId('disc-history-action'));
    await fireEvent.click(getByTestId('disc-history-action'));
    await vi.waitFor(() => expect(toastSpy).toHaveBeenCalledWith('success', 'Re-rip queued'));
    expect(getByTestId('disc-history-action').textContent?.trim()).toBe('Re-rip');
  });

  it('an armed Re-rip disarms on Escape', async () => {
    const startSpy = vi.spyOn(store, 'startDisc').mockResolvedValue({} as never);
    const { getByTestId } = render(DiscHistoryRow, { props: { row: baseRow('done') } });
    await fireEvent.click(getByTestId('disc-history-action'));
    await fireEvent.keyDown(getByTestId('disc-history-action'), { key: 'Escape' });
    expect(getByTestId('disc-history-action').textContent?.trim()).toBe('Re-rip');
    expect(startSpy).not.toHaveBeenCalled();
  });

  it('Retry on a failed row starts right away', async () => {
    jobs.set([{ ...doneRipJob, state: 'failed' }]);
    const startSpy = vi.spyOn(store, 'startDisc').mockResolvedValue({} as never);
    const { getByTestId } = render(DiscHistoryRow, { props: { row: baseRow('failed') } });
    await fireEvent.click(getByTestId('disc-history-action'));
    await vi.waitFor(() => expect(startSpy).toHaveBeenCalledWith('d1', 'p1', 0));
  });

  it('Re-rip calls startDisc with the disc id and last-done profile', async () => {
    jobs.set([doneRipJob]);
    const startSpy = vi.spyOn(store, 'startDisc').mockResolvedValue({} as never);
    const { getByTestId } = render(DiscHistoryRow, { props: { row: baseRow('done') } });
    await fireEvent.click(getByTestId('disc-history-action')); // arm
    await fireEvent.click(getByTestId('disc-history-action')); // confirm
    expect(startSpy).toHaveBeenCalledWith('d1', 'p1', 0);
  });

  it('Re-rip fetches the profile when the job has aged out of $jobs', async () => {
    const fetchSpy = vi
      .spyOn(store, 'fetchJob')
      .mockResolvedValue({ job: { ...doneRipJob, profile_id: 'p-old' } } as never);
    const startSpy = vi.spyOn(store, 'startDisc').mockResolvedValue({} as never);
    const { getByTestId } = render(DiscHistoryRow, { props: { row: baseRow('done') } });
    await fireEvent.click(getByTestId('disc-history-action')); // arm
    await fireEvent.click(getByTestId('disc-history-action')); // confirm
    await vi.waitFor(() => expect(startSpy).toHaveBeenCalledWith('d1', 'p-old', 0));
    expect(fetchSpy).toHaveBeenCalledWith('r1');
  });

  it('Stop cancels the active job, not a stale finished transcode', async () => {
    jobs.set([
      { ...doneRipJob, id: 't-old', kind: 'transcode', state: 'done' },
      { ...doneRipJob, id: 'r2', state: 'running', created_at: '2026-05-20T08:00:00Z' },
    ]);
    const cancelSpy = vi.spyOn(store, 'cancelJob').mockResolvedValue(undefined);
    const { getByTestId } = render(DiscHistoryRow, {
      props: { row: baseRow('ripping', { latest_transcode_job_id: 't-old' }) },
    });
    await fireEvent.click(getByTestId('disc-history-action'));
    expect(cancelSpy).toHaveBeenCalledWith('r2');
  });

  it('Stop calls cancelJob with the active transcode id when in-flight', async () => {
    jobs.set([{ ...doneRipJob, id: 't1', kind: 'transcode', state: 'running' }]);
    const cancelSpy = vi.spyOn(store, 'cancelJob').mockResolvedValue(undefined);
    const { getByTestId } = render(DiscHistoryRow, {
      props: { row: baseRow('encoding', { latest_transcode_job_id: 't1' }) },
    });
    await fireEvent.click(getByTestId('disc-history-action'));
    expect(cancelSpy).toHaveBeenCalledWith('t1');
  });

  it('keeps the truncation chain so the action button is never pushed off-screen', () => {
    const { getByTestId } = render(DiscHistoryRow, { props: { row: baseRow('done') } });
    // Body must be allowed to shrink within the outer flex row.
    expect(getByTestId('disc-history-body')).toHaveClass('min-w-0');
    // Title is the flexible element and wraps to two lines before clamping.
    const title = getByTestId('disc-history-title');
    expect(title).toHaveClass('min-w-0');
    expect(title).toHaveClass('flex-1');
    expect(title).toHaveClass('line-clamp-2');
  });

  it('keeps the lifecycle pill off the title line so phones can show the title', () => {
    const { getByTestId } = render(DiscHistoryRow, {
      props: { row: baseRow('awaiting_encode') },
    });
    const titleLine = getByTestId('disc-history-title').parentElement!;
    expect(titleLine.contains(getByTestId('lifecycle-pill'))).toBe(false);
  });
});
