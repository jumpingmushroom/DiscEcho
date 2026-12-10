// Svelte action for two-step confirm buttons: while `armed`, calls
// `disarm()` after DISARM_MS, on Escape, or when the button loses focus,
// so a half-confirmed destructive action never stays armed indefinitely.
export const DISARM_MS = 4000;

export interface AutoDisarmParams {
  armed: boolean;
  disarm: () => void;
}

export function autoDisarm(node: HTMLElement, params: AutoDisarmParams) {
  let p = params;
  let timer: ReturnType<typeof setTimeout> | undefined;

  const fire = () => {
    if (p.armed) p.disarm();
  };
  const onKey = (e: KeyboardEvent) => {
    if (e.key === 'Escape') fire();
  };
  const arm = () => {
    clearTimeout(timer);
    timer = p.armed ? setTimeout(fire, DISARM_MS) : undefined;
  };

  node.addEventListener('keydown', onKey);
  node.addEventListener('blur', fire);
  arm();

  return {
    update(next: AutoDisarmParams) {
      p = next;
      arm();
    },
    destroy() {
      clearTimeout(timer);
      node.removeEventListener('keydown', onKey);
      node.removeEventListener('blur', fire);
    },
  };
}
