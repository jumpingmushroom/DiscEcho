<script lang="ts">
  import { signOut } from '$lib/auth';
  import { pushToast } from '$lib/toasts';

  let busy = false;

  async function onClick() {
    busy = true;
    try {
      await signOut();
    } catch {
      pushToast('error', "Couldn't reach DiscEcho. Try again.");
    } finally {
      busy = false;
    }
  }
</script>

<button
  on:click={onClick}
  disabled={busy}
  data-testid="sign-out"
  class="min-h-[36px] rounded-md border border-border px-3 py-1.5 text-[12px] text-text-2 transition-colors hover:border-border-strong disabled:opacity-50"
>
  Sign out
</button>
