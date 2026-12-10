<script lang="ts">
  import { discs, jobs } from '$lib/store';
  import type { Disc, Job } from '$lib/wire';
  import AwaitingDecisionCard from './AwaitingDecisionCard.svelte';
  import RecentFailureRow from './RecentFailureRow.svelte';
  import TitlePicker from './TitlePicker.svelte';

  // A disc is "awaiting decision" when it has no active or completed
  // rip job — failed / cancelled / interrupted are intentionally NOT
  // hidden so the user is auto-prompted to retry (clear retry intent).
  // Running and queued jobs DO hide the card: an active job means the
  // disc is already being handled and re-showing the card would auto-
  // rip on its 8 s countdown → 409 conflict → infinite loop.
  // A `done` job hides the disc; from there it surfaces as "already
  // ripped, re-rip?" on the drive card (DriveHeroCard / DriveCard).
  //
  // A scan job (kind='scan') doesn't count as "active or done" since
  // it doesn't produce a rip — its sole purpose is to populate the
  // disc's title list so the picker UI can render. The picker
  // branches on disc.metadata_json.scan below.
  $: discsWithRipJob = new Set(
    $jobs
      .filter(
        (j) =>
          (j.kind ?? 'rip') !== 'scan' &&
          (j.state === 'done' || j.state === 'running' || j.state === 'queued'),
      )
      .map((j) => j.disc_id),
  );
  // $jobs carries only active + the 50 most recent finished jobs, so an
  // older disc may have none there. Then fall back to the daemon-computed
  // lifecycle_state, applying the same rule: handled states hide the card,
  // failed/cancelled/interrupted keep it.
  $: discsInJobs = new Set($jobs.filter((j) => (j.kind ?? 'rip') !== 'scan').map((j) => j.disc_id));
  const HANDLED_LIFECYCLES = new Set(['ripping', 'awaiting_encode', 'encoding', 'done']);
  function isPending(d: Disc, inJobs: Set<string>, handled: Set<string>): boolean {
    if (inJobs.has(d.id)) return !handled.has(d.id);
    return !HANDLED_LIFECYCLES.has(d.lifecycle_state ?? 'awaiting_decision');
  }

  // No filter on candidate count: a disc with zero candidates is still
  // an awaiting decision — it just means MusicBrainz / TMDB didn't
  // recognise it, and the card needs to surface that to the user
  // (otherwise the dashboard silently swallows the insert and the
  // drive just snaps back to idle). The card itself renders the right
  // copy + affordances for zero-candidate discs based on disc.type.
  $: pendingAll = Object.values($discs)
    .filter((d: Disc) => isPending(d, discsInJobs, discsWithRipJob))
    .sort((a, b) => (a.created_at < b.created_at ? 1 : -1));

  // Pending discs whose last rip failed / was cancelled / was interrupted
  // render as compact "recent failure" rows (title + reason + Retry…) and
  // drop off the dashboard after 24 h; History keeps them. Only discs with
  // no rip attempt yet get the full card (and its auto-rip countdown).
  const FAILED_STATES = new Set(['failed', 'cancelled', 'interrupted']);
  const RECENT_FAILURE_MS = 24 * 60 * 60 * 1000;
  function latestRip(discID: string, all: Job[]): Job | undefined {
    return all
      .filter((j) => j.disc_id === discID && (j.kind ?? 'rip') === 'rip')
      .sort((a, b) => (a.created_at < b.created_at ? 1 : -1))[0];
  }
  $: classified = pendingAll.map((d) => {
    const job = latestRip(d.id, $jobs);
    const failed = job ? FAILED_STATES.has(job.state) : FAILED_STATES.has(d.lifecycle_state ?? '');
    return { disc: d, job, failed, failedAt: job?.finished_at || job?.created_at || d.created_at };
  });
  $: decisions = classified
    .filter((c) => !c.failed)
    .map((c) => c.disc)
    .slice(0, 3);
  // shortcut: "now" is read when the stores change, so a failure crossing
  // 24 h with an otherwise idle dashboard lingers until the next update.
  $: recentFailures = classified.filter(
    (c) => c.failed && Date.now() - Date.parse(c.failedAt) < RECENT_FAILURE_MS,
  );

  // Branch per-disc: when the daemon has populated disc.metadata_json
  // with a scan block (post-scan-job), render the TitlePicker for the
  // user to select titles. Otherwise render the regular card.
  function hasScanResult(d: Disc): boolean {
    if (!d.metadata_json || d.metadata_json === '{}') return false;
    try {
      const parsed = JSON.parse(d.metadata_json) as { scan?: { titles?: unknown[] } };
      return Array.isArray(parsed?.scan?.titles) && parsed.scan.titles.length > 0;
    } catch {
      return false;
    }
  }
</script>

{#if decisions.length > 0 || recentFailures.length > 0}
  <div class="space-y-3" data-testid="awaiting-decision-list">
    {#each decisions as d (d.id)}
      {#if hasScanResult(d)}
        <TitlePicker disc={d} />
      {:else}
        <AwaitingDecisionCard disc={d} />
      {/if}
    {/each}
    {#if recentFailures.length > 0}
      <div class="space-y-2">
        <div class="px-1 text-[10px] font-medium uppercase tracking-[0.14em] text-text-3">
          Recent failures
        </div>
        {#each recentFailures as f (f.disc.id)}
          <RecentFailureRow disc={f.disc} job={f.job} failedAt={f.failedAt} />
        {/each}
      </div>
    {/if}
  </div>
{/if}
