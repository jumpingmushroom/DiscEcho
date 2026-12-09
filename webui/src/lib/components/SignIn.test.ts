import { describe, it, expect, vi, beforeEach } from 'vitest';
import { render, fireEvent, screen } from '@testing-library/svelte';
import { tick } from 'svelte';

// Plain functions, not vi.fn(): vitest's spy tracking of a returned rejected
// promise surfaces as an unhandled rejection even though the component catches it.
let impl: (t: string) => Promise<boolean> = async () => true;
let calls: string[] = [];
vi.mock('$lib/auth', () => ({
  signIn: (t: string) => {
    calls.push(t);
    return impl(t);
  },
}));

import SignIn from './SignIn.svelte';

async function submit(value: string) {
  const input = screen.getByLabelText('Access token') as HTMLInputElement;
  await fireEvent.input(input, { target: { value } });
  await fireEvent.submit(input.closest('form')!);
  return input;
}

describe('SignIn', () => {
  beforeEach(() => {
    calls = [];
    impl = async () => true;
  });

  it('renders labelled, focused password field', async () => {
    render(SignIn);
    await tick();
    const input = screen.getByLabelText('Access token') as HTMLInputElement;
    expect(input.type).toBe('password');
    expect(document.activeElement).toBe(input);
  });

  it('submits on Enter and shows pending state', async () => {
    impl = () => new Promise(() => {});
    render(SignIn);
    await submit('secret');
    const btn = screen.getByText('Signing in…') as HTMLButtonElement;
    expect(btn.disabled).toBe(true);
  });

  it('trims whitespace before submitting', async () => {
    render(SignIn);
    await submit('  secret\n');
    expect(calls).toEqual(['secret']);
  });

  it('wrong token shows error, aria-invalid, keeps focus', async () => {
    impl = async () => false;
    render(SignIn);
    const input = await submit('nope');
    const err = await screen.findByText("That token didn't match");
    await tick();
    expect(input.getAttribute('aria-invalid')).toBe('true');
    expect(input.getAttribute('aria-describedby')).toBe(err.id);
    expect(document.activeElement).toBe(input);
  });

  it('network failure shows reach error', async () => {
    impl = async () => {
      throw new Error('boom');
    };
    render(SignIn);
    await submit('x');
    expect(await screen.findByText("Couldn't reach DiscEcho. Try again.")).toBeTruthy();
  });

  it('empty input does not call signIn', async () => {
    render(SignIn);
    await submit('   ');
    expect(calls).toEqual([]);
  });
});
