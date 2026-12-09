<script lang="ts">
  import SystemSection from './SystemSection.svelte';
  import NotificationsSection from './NotificationsSection.svelte';
  import RetentionSection from './RetentionSection.svelte';
  import RipBehaviourSection from './RipBehaviourSection.svelte';
  import SignOutButton from '../SignOutButton.svelte';
  import { authState } from '$lib/auth';
</script>

<div class="mx-auto max-w-3xl space-y-7 px-7 py-6">
  <div>
    <div class="text-[11px] font-medium uppercase tracking-[0.14em] text-text-3">configuration</div>
    <h1 class="mt-1 text-[24px] font-bold tracking-tight text-text">System</h1>
  </div>
  <SystemSection />
  <RipBehaviourSection />
  <NotificationsSection />
  <RetentionSection />
  {#if $authState === 'signed-in'}
    <section class="rounded-2xl border border-border bg-surface-1 p-5">
      <h2 class="text-[14px] font-semibold text-text">Session</h2>
      <p class="mt-1 text-[12px] text-text-3">This browser is signed in with the access token.</p>
      <div class="mt-3"><SignOutButton /></div>
    </section>
  {/if}
</div>
