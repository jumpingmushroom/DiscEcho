<script lang="ts">
  import type { Disc, Job } from '$lib/wire';
  import { relativeTime } from '$lib/time';
  import DiscTypeBadge from './DiscTypeBadge.svelte';
  import AwaitingDecisionCard from './AwaitingDecisionCard.svelte';

  export let disc: Disc;
  // Latest rip job, when it is still in $jobs (it ages out after 50
  // finished jobs; the row then falls back to the disc's lifecycle).
  export let job: Job | undefined = undefined;
  export let failedAt: string;

  let expanded = false;

  const OUTCOME: Record<string, string> = {
    failed: 'Rip failed',
    cancelled: 'Cancelled',
    interrupted: 'Interrupted',
  };

  $: title = disc.title || disc.candidates?.[0]?.title || disc.id.slice(0, 8);
  $: outcome = OUTCOME[job?.state ?? disc.lifecycle_state ?? 'failed'] ?? 'Rip failed';
  $: reason = job?.error_message ? `${outcome}: ${job.error_message}` : outcome;
</script>

<div data-testid="recent-failure" class="rounded-2xl border border-border bg-surface-1 p-3">
  {#if expanded}
    <AwaitingDecisionCard {disc} />
    <button
      type="button"
      class="mt-2 text-[12px] text-text-2 hover:text-text"
      on:click={() => (expanded = false)}
    >
      Hide
    </button>
  {:else}
    <div class="flex items-center gap-3">
      <span class="flex-shrink-0"><DiscTypeBadge type={disc.type} /></span>
      <div class="min-w-0 flex-1">
        <div class="truncate text-[13px] font-semibold text-text">{title}</div>
        <div class="truncate text-[11px] text-text-3">
          <span style="color: var(--error)">{reason}</span> · {relativeTime(failedAt)}
        </div>
      </div>
      {#if job}
        <a
          href={`/jobs/${encodeURIComponent(job.id)}`}
          class="flex-shrink-0 text-[12px] text-text-2 underline-offset-2 hover:text-text hover:underline"
        >
          View job
        </a>
      {/if}
      <button
        type="button"
        class="min-h-[36px] flex-shrink-0 rounded-xl border border-border bg-surface-2 px-3 text-[13px] font-medium text-accent"
        on:click={() => (expanded = true)}
      >
        Retry…
      </button>
    </div>
  {/if}
</div>
