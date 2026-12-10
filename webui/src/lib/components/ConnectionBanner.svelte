<script lang="ts">
  import { liveStatus } from '$lib/store';
</script>

{#if $liveStatus === 'reconnecting'}
  <div
    role="status"
    class="sticky top-0 z-40 border-b px-4 py-2 text-center text-[12px]"
    style="background: color-mix(in oklab, var(--warn) 14%, var(--bg)); border-color: color-mix(in oklab, var(--warn) 40%, transparent); color: var(--warn)"
  >
    Connection to DiscEcho lost. Showing the last known state; reconnecting…
  </div>
{/if}
