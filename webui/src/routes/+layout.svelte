<script lang="ts">
  import '../app.css';
  import { onMount, onDestroy } from 'svelte';
  import { bootstrap, connect } from '$lib/store';
  import { initPWA } from '$lib/pwa';
  import { authState, checkAuth } from '$lib/auth';
  import TopNav from '$lib/components/desktop/TopNav.svelte';
  import ConnectionBanner from '$lib/components/ConnectionBanner.svelte';
  import SignIn from '$lib/components/SignIn.svelte';
  import UpdateToast from '$lib/components/UpdateToast.svelte';
  import ToastHost from '$lib/components/ToastHost.svelte';
  import IOSInstallHint from '$lib/components/IOSInstallHint.svelte';

  let disconnect: (() => void) | null = null;
  let started = false;
  // Bumped on every start/stop so a bootstrap still in flight when the
  // session ends (or restarts) never opens a stale SSE connection.
  let session = 0;

  async function start() {
    started = true;
    const mine = ++session;
    try {
      await bootstrap();
    } catch (e) {
      console.error('bootstrap failed', e);
    }
    if (mine === session) disconnect = connect();
  }

  function stop() {
    started = false;
    session++;
    if (disconnect) disconnect();
    disconnect = null;
  }

  $: if (($authState === 'open' || $authState === 'signed-in') && !started) void start();
  $: if ($authState === 'required' && started) stop();

  onMount(() => {
    initPWA();
    void checkAuth();
  });

  onDestroy(stop);
</script>

<div class="aurora-ribbon" aria-hidden="true"></div>
{#if $authState === 'required'}
  <SignIn />
{:else if $authState !== 'checking'}
  <ConnectionBanner />
  <TopNav />
  <slot />
{/if}
<UpdateToast />
<ToastHost />
<IOSInstallHint />

<style>
  :global(body) {
    background: var(--bg);
    color: var(--text);
    overscroll-behavior-y: none;
  }
</style>
