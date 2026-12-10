<script lang="ts">
  import { TERMINAL_JOB_STATES, type DiscHistoryRow } from '$lib/wire';
  import { createEventDispatcher } from 'svelte';
  import LifecyclePill from './LifecyclePill.svelte';
  import DiscArt from './DiscArt.svelte';
  import DiscTypeBadge from './DiscTypeBadge.svelte';
  import { formatDuration } from '$lib/time';
  import { formatBytes } from '$lib/format';
  import { jobs, startDisc, cancelJob, fetchJob } from '$lib/store';
  import { lastDoneJobForDisc } from './lastDoneJobForDisc';
  import { pushToast } from '$lib/toasts';
  import { autoDisarm } from '$lib/autoDisarm';

  export let row: DiscHistoryRow;

  // Sibling layout (body button + action button under a wrapping div) is
  // mandatory — HTML forbids nesting a button inside another button, and
  // the parent list may wrap us in further click handlers. Mirrors the
  // EncodingChip / HistoryRow hygiene.
  const dispatch = createEventDispatcher<{
    navigate: string;
  }>();

  $: state = row.disc.lifecycle_state ?? 'awaiting_decision';
  $: inFlight = state === 'ripping' || state === 'encoding';
  $: failedLike = state === 'failed' || state === 'interrupted' || state === 'cancelled';
  // Re-rip of a done disc is two-step (a stray tap queues a multi-hour rip);
  // Retry of a failure is the obvious intent, so it stays one click.
  let confirmingRerip = false;
  $: needsConfirm = !failedLike && !inFlight;
  $: actionLabel = failedLike
    ? 'Retry'
    : inFlight
      ? 'Stop'
      : confirmingRerip
        ? 'Confirm re-rip?'
        : 'Re-rip';
  $: navigateTo = row.latest_transcode_job_id || row.latest_rip_job_id;

  // Join only non-empty fragments so an absent year doesn't produce a
  // dangling leading bullet (`· 1h 16m · 5.7 GB`).
  $: metaLine = [
    row.disc.year ? String(row.disc.year) : '',
    row.disc.runtime_seconds ? formatDuration(row.disc.runtime_seconds) : '',
    row.output_bytes ? formatBytes(row.output_bytes) : '',
    row.attempt_summary ?? '',
  ]
    .filter((s) => s !== '')
    .join(' · ');

  let busy = false;

  async function onAction(e: MouseEvent): Promise<void> {
    e.stopPropagation();
    if (busy) return;
    if (needsConfirm && !confirmingRerip) {
      confirmingRerip = true;
      return;
    }
    const isRerip = needsConfirm; // row state can change during the awaits below
    confirmingRerip = false;
    busy = true;
    try {
      if (inFlight) {
        // latest_transcode_job_id can be a finished transcode from an
        // earlier pass (e.g. during a re-rip), so cancel what is actually
        // active. Active jobs are always in $jobs (the snapshot carries them all).
        const active = $jobs
          .filter((j) => j.disc_id === row.disc.id && !TERMINAL_JOB_STATES.includes(j.state))
          .sort((a, b) => (a.created_at < b.created_at ? 1 : -1))[0];
        if (!active) {
          pushToast('error', 'No active job to stop');
          return;
        }
        await cancelJob(active.id);
        return;
      }
      // Re-rip / Retry reuses the profile from the most recent done job
      // for this disc — same approach as DriveHeroCard's re-rip button
      // (lastDoneJobForDisc is the canonical helper per CLAUDE.md). Falls
      // back to the latest rip job's profile when no done job exists
      // (failed-only history → user wants to retry the same profile).
      // $jobs only holds the recent finished jobs, so older rows fetch the
      // latest rip job from the daemon.
      const lastDone = lastDoneJobForDisc($jobs, row.disc.id);
      const fallback = $jobs.find((j) => j.id === row.latest_rip_job_id);
      const profileID =
        lastDone?.profile_id ??
        fallback?.profile_id ??
        (row.latest_rip_job_id ? (await fetchJob(row.latest_rip_job_id)).job.profile_id : '');
      if (!profileID) {
        pushToast('error', 'Cannot determine profile to re-rip with');
        return;
      }
      await startDisc(row.disc.id, profileID, 0);
      if (isRerip) pushToast('success', 'Re-rip queued');
    } catch (err) {
      pushToast('error', (err as Error).message);
    } finally {
      busy = false;
    }
  }

  function onBody(): void {
    dispatch('navigate', navigateTo);
  }
</script>

<div data-testid="disc-history-row" class="mb-2 rounded-2xl border border-border bg-surface-1 p-3">
  <div class="flex items-center gap-3">
    <button
      data-testid="disc-history-body"
      type="button"
      class="flex min-w-0 flex-1 items-center gap-3 text-left"
      on:click={onBody}
    >
      <div class="h-[72px] w-[52px] flex-shrink-0 overflow-hidden rounded">
        <DiscArt disc={row.disc} size={52} ratio="portrait" />
      </div>
      <div class="min-w-0 flex-1">
        <!-- The pill lives on the meta line: sharing the title line left
             phones a few characters of title (or none). -->
        <div class="mb-1 flex min-w-0 items-start gap-2">
          <span class="flex-shrink-0">
            <DiscTypeBadge type={row.disc.type} />
          </span>
          <span
            data-testid="disc-history-title"
            class="line-clamp-2 min-w-0 flex-1 break-words text-[13px] font-semibold text-text"
          >
            {row.disc.title || row.disc.id.slice(0, 8)}
          </span>
        </div>
        <div class="flex min-w-0 items-center gap-2">
          <span class="flex-shrink-0">
            <LifecyclePill {state} />
          </span>
          <span class="min-w-0 truncate text-[11px] text-text-3">{metaLine}</span>
        </div>
      </div>
    </button>
    <div class="flex-shrink-0">
      <button
        data-testid="disc-history-action"
        type="button"
        class="min-h-[36px] rounded-xl border border-border bg-surface-2 px-3 text-[13px] font-medium text-accent disabled:opacity-50"
        on:click={onAction}
        use:autoDisarm={{ armed: confirmingRerip, disarm: () => (confirmingRerip = false) }}
        disabled={busy}
      >
        {actionLabel}
      </button>
    </div>
  </div>
</div>
