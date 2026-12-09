<script lang="ts">
  import { onMount, tick } from 'svelte';
  import Icon from '$lib/icons/Icon.svelte';
  import { signIn } from '$lib/auth';

  let value = '';
  let pending = false;
  let error = '';
  let input: HTMLInputElement;

  const errorId = 'sign-in-error';

  onMount(() => input.focus());

  async function submit() {
    const token = value.trim();
    if (!token || pending) return;
    pending = true;
    error = '';
    try {
      if (!(await signIn(token))) error = "That token didn't match";
    } catch {
      error = "Couldn't reach DiscEcho. Try again.";
    } finally {
      pending = false;
    }
    // Disabled-while-pending drops focus; restore it so the user can retype.
    await tick();
    if (error) input.focus();
  }
</script>

<div data-testid="sign-in" class="flex min-h-screen items-center justify-center bg-bg px-4">
  <form
    class="w-full max-w-sm rounded-lg border border-border bg-surface-1 p-6"
    on:submit|preventDefault={submit}
  >
    <div class="mb-5 flex items-center gap-2 text-[15px] font-semibold text-text">
      <Icon name="disc" size={18} stroke="var(--accent)" />
      DiscEcho
    </div>
    <label for="sign-in-token" class="mb-1 block text-[13px] text-text-2">Access token</label>
    <input
      id="sign-in-token"
      bind:this={input}
      bind:value
      name="token"
      type="password"
      autocomplete="current-password"
      disabled={pending}
      aria-invalid={error ? 'true' : undefined}
      aria-describedby={error ? errorId : undefined}
      class="w-full rounded-md border border-border bg-surface-2 px-2 py-1.5 text-[13px] text-text focus:outline-none focus:ring-2 focus:ring-accent disabled:opacity-60"
    />
    {#if error}
      <p id={errorId} role="alert" class="mt-2 text-[12px] text-error">{error}</p>
    {/if}
    <p class="mt-2 text-[12px] text-text-3">
      This is the <code>DISCECHO_TOKEN</code> set on the server.
    </p>
    <button
      type="submit"
      disabled={pending}
      class="mt-4 w-full rounded-md bg-accent px-3 py-2 text-[13px] font-semibold text-black focus:outline-none focus:ring-2 focus:ring-accent focus:ring-offset-2 disabled:opacity-60"
    >
      {pending ? 'Signing in…' : 'Sign in'}
    </button>
  </form>
</div>
