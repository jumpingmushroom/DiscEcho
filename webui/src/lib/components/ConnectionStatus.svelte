<script lang="ts">
  import { liveStatus } from '$lib/store';
  import LiveDot from './LiveDot.svelte';

  const LOOK = {
    connecting: { label: 'CONNECTING', colour: 'var(--text-3)' },
    live: { label: 'LIVE', colour: 'var(--accent)' },
    reconnecting: { label: 'RECONNECTING', colour: 'var(--warn)' },
  } as const;

  $: look = LOOK[$liveStatus];
</script>

<LiveDot label={look.label} colour={look.colour} />
