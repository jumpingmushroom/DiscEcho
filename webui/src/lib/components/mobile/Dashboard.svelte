<script lang="ts">
  import { drives, jobs, discs, profiles, stats, bootstrapped } from '$lib/store';
  import AppBar from './AppBar.svelte';
  import TabBar from './TabBar.svelte';
  import ConnectionStatus from '$lib/components/ConnectionStatus.svelte';
  import AwaitingDecisionList from '$lib/components/AwaitingDecisionList.svelte';
  import StatsGrid from './StatsGrid.svelte';
  import DriveCard from './DriveCard.svelte';
  import QueuedRow from './QueuedRow.svelte';
  import { lastEncodingDiscForDrive } from '$lib/discLifecycle';
  import { TERMINAL_JOB_STATES } from '$lib/wire';

  $: activeJobs = $jobs.filter((j) => !TERMINAL_JOB_STATES.includes(j.state));
  // Per-drive rip queue and global encode queue render as separate
  // sections; legacy / monolithic jobs without an explicit kind
  // default to 'rip'.
  $: queuedJobs = activeJobs.filter(
    (j) => j.state === 'queued' && (j.kind ?? 'rip') !== 'transcode',
  );
  // Transcodes whose source drive is rendering an EncodingChip for the
  // same disc are already visible — keep them OUT of the bottom queue
  // section to avoid the same encode appearing twice. Only orphans
  // (source drive removed, or rare deeper-than-drive-count compute pool)
  // fall through to the Encode queue list.
  $: anchoredDiscIDs = new Set(
    $drives
      .map((d) => lastEncodingDiscForDrive(d, $discs, $jobs)?.id)
      .filter((id): id is string => !!id),
  );
  // Encode-queue rows include both queued AND in-flight transcodes
  // so the user can see what's currently running on the compute pool.
  $: encodeJobs = activeJobs
    .filter((j) => j.kind === 'transcode' && !anchoredDiscIDs.has(j.disc_id))
    .sort((a, b) => {
      const aQ = a.state === 'queued' ? 1 : 0;
      const bQ = b.state === 'queued' ? 1 : 0;
      return aQ - bQ;
    });
  $: queuedByDrive = activeJobs.reduce<Record<string, number>>((acc, j) => {
    if (j.state === 'queued' && j.drive_id) {
      acc[j.drive_id] = (acc[j.drive_id] ?? 0) + 1;
    }
    return acc;
  }, {});
</script>

<div class="min-h-screen pb-24">
  <AppBar title="Drives">
    <div slot="right" class="flex items-center gap-2">
      <ConnectionStatus />
    </div>
  </AppBar>

  <div class="mt-1">
    <StatsGrid stats={$stats} />
  </div>

  <div class="mt-5 px-4">
    <AwaitingDecisionList />
  </div>

  <div class="mt-5 px-4">
    <div
      class="mb-2 font-medium uppercase tracking-[0.14em] text-text-3"
      style="font-size: var(--ts-overline)"
    >
      Optical drives
    </div>
    <div class="space-y-2">
      {#each $drives as d (d.id)}
        {@const activeJob = activeJobs.find((j) => j.drive_id === d.id && j.state !== 'queued')}
        {@const discID = d.current_disc_id ?? activeJob?.disc_id}
        {@const disc = discID ? $discs[discID] : undefined}
        {@const profile = activeJob
          ? $profiles.find((p) => p.id === activeJob.profile_id)
          : undefined}
        <DriveCard
          drive={d}
          {disc}
          job={activeJob}
          {profile}
          queuedCount={queuedByDrive[d.id] ?? 0}
          href={activeJob ? `/jobs/${activeJob.id}` : undefined}
        />
      {:else}
        <div
          class="rounded-2xl border border-dashed border-border p-4 text-center text-text-3"
          style="font-size: var(--ts-meta)"
        >
          {$bootstrapped ? 'No drives detected.' : 'Loading…'}
        </div>
      {/each}
    </div>
  </div>

  <div class="mt-5 px-4">
    <div
      class="mb-2 font-medium uppercase tracking-[0.14em] text-text-3"
      style="font-size: var(--ts-overline)"
    >
      Queued ({queuedJobs.length})
    </div>
    {#if queuedJobs.length === 0}
      <div
        class="rounded-2xl border border-dashed border-border p-4 text-center text-text-3"
        style="font-size: var(--ts-meta)"
      >
        {$bootstrapped ? 'No queued jobs.' : 'Loading…'}
      </div>
    {:else}
      <div class="overflow-hidden rounded-2xl border border-border bg-surface-1">
        {#each queuedJobs as j (j.id)}
          {@const disc = $discs[j.disc_id]}
          {@const profile = $profiles.find((p) => p.id === j.profile_id)}
          <QueuedRow job={j} {disc} {profile} />
        {/each}
      </div>
    {/if}
  </div>

  {#if encodeJobs.length > 0}
    <div class="mt-5 px-4">
      <div
        class="mb-2 font-medium uppercase tracking-[0.14em] text-text-3"
        style="font-size: var(--ts-overline)"
      >
        Encode queue ({encodeJobs.length})
      </div>
      <div class="overflow-hidden rounded-2xl border border-border bg-surface-1">
        {#each encodeJobs as j (j.id)}
          {@const disc = $discs[j.disc_id]}
          {@const profile = $profiles.find((p) => p.id === j.profile_id)}
          <QueuedRow job={j} {disc} {profile} />
        {/each}
      </div>
    </div>
  {/if}
</div>

<TabBar active="dashboard" />
