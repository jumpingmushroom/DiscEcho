import '@testing-library/jest-dom/vitest';
import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { render, fireEvent } from '@testing-library/svelte';
import { tick } from 'svelte';
import AwaitingDecisionCard from './AwaitingDecisionCard.svelte';
import { profiles, settings, bootCodeCounts, jobs } from '$lib/store';
import * as store from '$lib/store';
import type { Disc, Profile, Job } from '$lib/wire';

const dvdProfile: Profile = {
  id: 'p-dvd',
  disc_type: 'DVD',
  name: 'DVD-Movie',
  engine: 'HandBrake',
  format: 'MP4',
  preset: '',
  container: 'MP4',
  video_codec: 'x264',
  quality_preset: '',
  hdr_pipeline: '',
  drive_policy: 'any',
  options: {},
  output_path_template: '{{.Title}}.mp4',
  enabled: true,
  step_count: 7,
  created_at: '2026-05-07T12:00:00Z',
  updated_at: '2026-05-07T12:00:00Z',
};

const highConfDisc: Disc = {
  id: 'disc-1',
  drive_id: 'd1',
  type: 'DVD',
  candidates: [
    { source: 'TMDB', title: 'Blade Runner 2049', year: 2017, confidence: 92, media_type: 'movie' },
  ],
  created_at: '2026-05-12T08:00:00Z',
};

const lowConfDisc: Disc = {
  ...highConfDisc,
  id: 'disc-low',
  candidates: [
    { source: 'TMDB', title: 'Jackass: The Movie', year: 2002, confidence: 0, media_type: 'movie' },
    { source: 'TMDB', title: 'Jackass Number Two', year: 2006, confidence: 0, media_type: 'movie' },
  ],
};

describe('AwaitingDecisionCard', () => {
  let fetchSpy: ReturnType<typeof vi.fn>;

  beforeEach(() => {
    profiles.set([dvdProfile]);
    settings.set({ 'operation.mode': 'batch' });
    jobs.set([]);
    fetchSpy = vi.fn().mockResolvedValue({
      ok: true,
      status: 200,
      json: async () => ({ id: 'job-new' }),
    });
    vi.stubGlobal('fetch', fetchSpy);
    vi.useFakeTimers();
  });

  afterEach(() => {
    vi.unstubAllGlobals();
    vi.useRealTimers();
    settings.set({});
    jobs.set([]);
  });

  it('renders the candidate list and counts the matches', () => {
    const { getByText } = render(AwaitingDecisionCard, { disc: lowConfDisc });
    expect(getByText(/2 matches/)).toBeInTheDocument();
    expect(getByText('Jackass: The Movie')).toBeInTheDocument();
    expect(getByText('Jackass Number Two')).toBeInTheDocument();
  });

  it('auto-rips when top confidence ≥ 50', async () => {
    render(AwaitingDecisionCard, { disc: highConfDisc });
    await tick();
    await vi.advanceTimersByTimeAsync(8000);
    expect(fetchSpy).toHaveBeenCalledWith(
      '/api/discs/disc-1/start',
      expect.objectContaining({ method: 'POST' }),
    );
  });

  it('does not auto-rip a disc whose previous rip failed (breaks the retry loop)', async () => {
    const failedRip: Job = {
      id: 'job-failed',
      disc_id: highConfDisc.id,
      profile_id: 'p-dvd',
      kind: 'rip',
      state: 'failed',
      progress: 0,
      created_at: '2026-05-12T08:05:00Z',
    };
    jobs.set([failedRip]);
    const { getByText, queryByText } = render(AwaitingDecisionCard, { disc: highConfDisc });
    await tick();
    // No countdown, and a hint that a manual decision is required.
    expect(queryByText(/Auto-rip in/)).toBeNull();
    expect(getByText(/Previous rip failed · pick a title to retry/)).toBeInTheDocument();
    // The auto-confirm timer must never fire startDisc for this disc.
    await vi.advanceTimersByTimeAsync(15_000);
    expect(fetchSpy).not.toHaveBeenCalled();
  });

  it('a scan job for the disc does not suppress auto-rip', async () => {
    const scanJob: Job = {
      id: 'job-scan',
      disc_id: highConfDisc.id,
      profile_id: 'p-dvd',
      kind: 'scan',
      state: 'failed',
      progress: 0,
      created_at: '2026-05-12T08:05:00Z',
    };
    jobs.set([scanJob]);
    render(AwaitingDecisionCard, { disc: highConfDisc });
    await tick();
    await vi.advanceTimersByTimeAsync(8000);
    expect(fetchSpy).toHaveBeenCalledWith(
      '/api/discs/disc-1/start',
      expect.objectContaining({ method: 'POST' }),
    );
  });

  it('does not auto-rip when top confidence is below 50', async () => {
    const { getByText, queryByText } = render(AwaitingDecisionCard, { disc: lowConfDisc });
    await tick();
    expect(getByText(/No confident match · pick a title or search/)).toBeInTheDocument();
    expect(queryByText(/Auto-rip in/)).toBeNull();
    await vi.advanceTimersByTimeAsync(15_000);
    expect(fetchSpy).not.toHaveBeenCalled();
  });

  it('Start rip button posts to /start with the top match by default', async () => {
    const { getByTestId } = render(AwaitingDecisionCard, { disc: lowConfDisc });
    const btn = getByTestId('start-rip');
    expect(btn.textContent).toContain('Jackass: The Movie');
    await fireEvent.click(btn);
    expect(fetchSpy).toHaveBeenCalledWith(
      '/api/discs/disc-low/start',
      expect.objectContaining({ method: 'POST' }),
    );
    const body = JSON.parse(fetchSpy.mock.calls[0][1].body as string);
    expect(body.candidate_index).toBe(0);
  });

  it('row click selects the candidate without posting; Start rip then uses that index', async () => {
    const { getByTestId } = render(AwaitingDecisionCard, { disc: lowConfDisc });
    // Click the non-top row — must NOT fire a /start request.
    await fireEvent.click(getByTestId('candidate-row-1'));
    expect(fetchSpy).not.toHaveBeenCalled();
    // Start button label tracks the selection.
    const btn = getByTestId('start-rip');
    expect(btn.textContent).toContain('Jackass Number Two');
    // Clicking Start now POSTs with candidate_index=1.
    await fireEvent.click(btn);
    expect(fetchSpy).toHaveBeenCalledTimes(1);
    const body = JSON.parse(fetchSpy.mock.calls[0][1].body as string);
    expect(body.candidate_index).toBe(1);
  });

  it('a picked candidate is remembered when the profile routes through the title scan', async () => {
    profiles.set([{ ...dvdProfile, options: { show_title_picker: true } }]);
    const { getByTestId } = render(AwaitingDecisionCard, { disc: lowConfDisc });
    await fireEvent.click(getByTestId('candidate-row-1'));
    await fireEvent.click(getByTestId('start-rip'));
    await vi.advanceTimersByTimeAsync(0);
    expect(fetchSpy).toHaveBeenCalledWith(
      '/api/discs/disc-low/scan',
      expect.objectContaining({ method: 'POST' }),
    );
    expect(store.scanCandidateIndex.get('disc-low')).toBe(1);
    store.scanCandidateIndex.clear();
  });

  it('a second rapid click on Start rip does not fire a second /start', async () => {
    const { getByTestId } = render(AwaitingDecisionCard, { disc: lowConfDisc });
    const btn = getByTestId('start-rip');
    await fireEvent.click(btn);
    await fireEvent.click(btn);
    expect(fetchSpy).toHaveBeenCalledTimes(1);
  });

  it('auto-confirm and a manual click cannot both fire /start', async () => {
    const { getByTestId } = render(AwaitingDecisionCard, { disc: highConfDisc });
    await tick();
    // Halfway through the 8-second auto-confirm countdown the user
    // clicks Start rip. Both code paths must coalesce to one POST.
    await vi.advanceTimersByTimeAsync(4000);
    await fireEvent.click(getByTestId('start-rip'));
    await vi.advanceTimersByTimeAsync(8000);
    expect(fetchSpy).toHaveBeenCalledTimes(1);
  });

  it('Cancel stops the auto-rip countdown', async () => {
    const { getByRole, getByText, queryByText } = render(AwaitingDecisionCard, {
      disc: highConfDisc,
    });
    await tick();
    await fireEvent.click(getByRole('button', { name: 'Cancel auto-rip' }));
    await vi.advanceTimersByTimeAsync(9000);
    expect(fetchSpy).not.toHaveBeenCalledWith('/api/discs/disc-1/start', expect.anything());
    expect(queryByText(/Auto-rip in/)).toBeNull();
    expect(getByText('Pick a title to rip')).toBeInTheDocument();
  });

  it('row click cancels the auto-rip countdown', async () => {
    const { getByTestId, queryByText } = render(AwaitingDecisionCard, { disc: highConfDisc });
    await tick();
    expect(queryByText(/Auto-rip in/)).not.toBeNull();
    await fireEvent.click(getByTestId('candidate-row-0'));
    await tick();
    expect(queryByText(/Auto-rip in/)).toBeNull();
    // Timer is no longer running, so advancing past 8s must not POST.
    await vi.advanceTimersByTimeAsync(15_000);
    expect(fetchSpy).not.toHaveBeenCalled();
  });

  it('renders inline (not wrapped in a bottom sheet dialog)', () => {
    const { container } = render(AwaitingDecisionCard, { disc: lowConfDisc });
    // BottomSheet renders a [role=dialog] backdrop; this component must not.
    expect(container.querySelector('[role="dialog"]')).toBeNull();
  });

  it('manual mode suppresses the countdown even when confidence is high', async () => {
    settings.set({ 'operation.mode': 'manual' });
    const { getByText, queryByText } = render(AwaitingDecisionCard, { disc: highConfDisc });
    await tick();
    expect(queryByText(/Auto-rip in/)).toBeNull();
    expect(getByText(/Manual mode · pick a title to rip/)).toBeInTheDocument();
    await vi.advanceTimersByTimeAsync(15_000);
    expect(fetchSpy).not.toHaveBeenCalled();
  });

  describe('zero-candidate disc copy + affordances', () => {
    const audioNoMatch: Disc = {
      id: 'disc-cd',
      drive_id: 'd1',
      type: 'AUDIO_CD',
      candidates: [],
      created_at: '2026-05-12T08:00:00Z',
    };

    const dvdNoMatch: Disc = {
      id: 'disc-dvd',
      drive_id: 'd1',
      type: 'DVD',
      candidates: [],
      created_at: '2026-05-12T08:00:00Z',
    };

    it('renders the MusicBrainz-specific copy for an audio CD with no candidates', () => {
      const { getByText, queryByText } = render(AwaitingDecisionCard, { disc: audioNoMatch });
      expect(getByText(/No MusicBrainz match/)).toBeInTheDocument();
      // The generic "No match found · search manually" copy is for non-audio types.
      expect(queryByText(/No match found · search manually/)).toBeNull();
    });

    it('renders the Search manually button for an audio CD with no candidates', async () => {
      const { getByText, getByPlaceholderText } = render(AwaitingDecisionCard, {
        disc: audioNoMatch,
      });
      const btn = getByText('Search manually');
      expect(btn).toBeInTheDocument();
      // Clicking Search manually opens the inline search panel with
      // MusicBrainz-tailored copy.
      await fireEvent.click(btn);
      expect(getByPlaceholderText('Album or artist…')).toBeInTheDocument();
      expect(getByText('Search MusicBrainz')).toBeInTheDocument();
    });

    it('still renders the Search manually button for a non-audio disc with no candidates', async () => {
      const { getByText, getByPlaceholderText } = render(AwaitingDecisionCard, {
        disc: dvdNoMatch,
      });
      expect(getByText('Search manually')).toBeInTheDocument();
      expect(getByText(/No match found · search manually/)).toBeInTheDocument();
      // DVDs still hit TMDB so the placeholder + button keep the
      // movie/show wording.
      await fireEvent.click(getByText('Search manually'));
      expect(getByPlaceholderText('Movie or show title…')).toBeInTheDocument();
      expect(getByText('Search TMDB')).toBeInTheDocument();
    });

    it('hides the Start rip button when there are no candidates to pick', () => {
      const { queryByTestId } = render(AwaitingDecisionCard, { disc: audioNoMatch });
      expect(queryByTestId('start-rip')).toBeNull();
    });
  });
});

// ---- Task 7.1: game-disc search labels ----------------------------------------

const dataProfile: Profile = {
  id: 'p-data',
  disc_type: 'DATA',
  name: 'Data',
  engine: 'cp',
  format: '',
  preset: '',
  container: '',
  video_codec: '',
  quality_preset: '',
  hdr_pipeline: '',
  drive_policy: 'any',
  options: {},
  output_path_template: '{{.Title}}',
  enabled: true,
  step_count: 3,
  created_at: '2026-05-07T12:00:00Z',
  updated_at: '2026-05-07T12:00:00Z',
};

const ps2Profile: Profile = {
  id: 'p-ps2',
  disc_type: 'PS2',
  name: 'PS2',
  engine: 'cp',
  format: '',
  preset: '',
  container: '',
  video_codec: '',
  quality_preset: '',
  hdr_pipeline: '',
  drive_policy: 'any',
  options: {},
  output_path_template: '{{.Title}}',
  enabled: true,
  step_count: 3,
  created_at: '2026-05-07T12:00:00Z',
  updated_at: '2026-05-07T12:00:00Z',
};

describe('AwaitingDecisionCard game-disc search labels', () => {
  beforeEach(() => {
    profiles.set([dvdProfile, ps2Profile]);
    settings.set({ 'operation.mode': 'manual' });
    vi.stubGlobal(
      'fetch',
      vi.fn().mockResolvedValue({ ok: true, status: 200, json: async () => ({ id: 'job-new' }) }),
    );
    vi.useFakeTimers();
  });

  afterEach(() => {
    vi.unstubAllGlobals();
    vi.useRealTimers();
    settings.set({});
  });

  it('shows "Search IGDB" for PS2 discs', async () => {
    const ps2Disc: Disc = {
      id: 'd1',
      drive_id: 'drv1',
      type: 'PS2',
      title: '',
      candidates: [],
      created_at: new Date().toISOString(),
    };
    const { getByPlaceholderText, getByText } = render(AwaitingDecisionCard, { disc: ps2Disc });
    await fireEvent.click(getByText('Search manually'));
    await tick();
    expect(getByPlaceholderText('Game title…')).toBeInTheDocument();
    expect(getByText('Search IGDB')).toBeInTheDocument();
  });
});

// ---- Task 7.2: DATA disc flow --------------------------------------------------

describe('AwaitingDecisionCard DATA disc flow', () => {
  beforeEach(() => {
    profiles.set([dvdProfile, dataProfile]);
    settings.set({ 'operation.mode': 'manual' });
    vi.stubGlobal(
      'fetch',
      vi.fn().mockResolvedValue({ ok: true, status: 200, json: async () => ({ id: 'job-new' }) }),
    );
    vi.useFakeTimers();
  });

  afterEach(() => {
    vi.unstubAllGlobals();
    vi.useRealTimers();
    settings.set({});
  });

  it('shows "Rip as data" button and no "Search manually"', () => {
    const dataDisc: Disc = {
      id: 'd1',
      drive_id: 'drv1',
      type: 'DATA',
      title: 'PHOTO_BACKUP_2024',
      candidates: [],
      created_at: new Date().toISOString(),
    };
    const { getByText, queryByText } = render(AwaitingDecisionCard, { disc: dataDisc });
    expect(getByText('Rip as data')).toBeInTheDocument();
    expect(queryByText('Search manually')).toBeNull();
  });

  it('does not show "Rip as data" for non-DATA discs', () => {
    const ps2Disc: Disc = {
      id: 'd2',
      drive_id: 'drv1',
      type: 'PS2',
      title: '',
      candidates: [],
      created_at: new Date().toISOString(),
    };
    const { queryByText } = render(AwaitingDecisionCard, { disc: ps2Disc });
    expect(queryByText('Rip as data')).toBeNull();
  });
});

// ---- Task 7.3: DATA batch auto-rip ---------------------------------------------

describe('AwaitingDecisionCard DATA auto-rip', () => {
  beforeEach(() => {
    profiles.set([dvdProfile, dataProfile]);
    settings.set({ 'operation.mode': 'batch' });
    vi.stubGlobal(
      'fetch',
      vi.fn().mockResolvedValue({ ok: true, status: 200, json: async () => ({ id: 'job-new' }) }),
    );
    vi.useFakeTimers();
  });

  afterEach(() => {
    vi.unstubAllGlobals();
    vi.useRealTimers();
    settings.set({});
  });

  it('triggers auto-rip countdown for DATA discs in batch mode', async () => {
    const dataDisc: Disc = {
      id: 'd1',
      drive_id: 'drv1',
      type: 'DATA',
      title: 'PHOTO_BACKUP_2024',
      candidates: [],
      created_at: new Date().toISOString(),
    };
    const { getByText } = render(AwaitingDecisionCard, { disc: dataDisc });
    await tick();
    expect(getByText(/Auto-rip in \d+s/)).toBeInTheDocument();
  });
});

// ---- Task 7.5: Redump tip -------------------------------------------------------

describe('AwaitingDecisionCard Redump tip', () => {
  beforeEach(() => {
    profiles.set([dvdProfile, ps2Profile]);
    settings.set({ 'operation.mode': 'manual' });
    bootCodeCounts.set({});
    vi.stubGlobal(
      'fetch',
      vi.fn().mockResolvedValue({ ok: true, status: 200, json: async () => ({ id: 'job-new' }) }),
    );
    vi.useFakeTimers();
  });

  afterEach(() => {
    vi.unstubAllGlobals();
    vi.useRealTimers();
    settings.set({});
    bootCodeCounts.set(null);
  });

  it('shows the dat-file tip when boot-code map is empty for this system', () => {
    bootCodeCounts.set({ PS2: 0 });
    const ps2Disc: Disc = {
      id: 'd1',
      drive_id: 'drv1',
      type: 'PS2',
      title: '',
      candidates: [],
      created_at: new Date().toISOString(),
    };
    const { getByText } = render(AwaitingDecisionCard, { disc: ps2Disc });
    expect(getByText(/add a Redump dat-file for PS2/i)).toBeInTheDocument();
  });

  it('hides the tip and fetches the counts while they are unknown', () => {
    bootCodeCounts.set(null);
    const fetchSpy = vi.fn().mockReturnValue(new Promise(() => {}));
    vi.stubGlobal('fetch', fetchSpy);
    const ps2Disc: Disc = {
      id: 'd3',
      drive_id: 'drv1',
      type: 'PS2',
      title: '',
      candidates: [],
      created_at: new Date().toISOString(),
    };
    const { queryByText } = render(AwaitingDecisionCard, { disc: ps2Disc });
    expect(queryByText(/add a Redump dat-file/i)).toBeNull();
    expect(fetchSpy.mock.calls[0][0]).toBe('/api/system/integrations');
  });

  it('hides the tip when the boot-code map is loaded', () => {
    bootCodeCounts.set({ PS2: 11234 });
    const ps2Disc: Disc = {
      id: 'd2',
      drive_id: 'drv1',
      type: 'PS2',
      title: '',
      candidates: [],
      created_at: new Date().toISOString(),
    };
    const { queryByText } = render(AwaitingDecisionCard, { disc: ps2Disc });
    expect(queryByText(/add a Redump dat-file/i)).toBeNull();
  });
});

// ---- disc-type override control ------------------------------------------------

describe('AwaitingDecisionCard disc-type override', () => {
  const dataDisc: Disc = {
    id: 'disc-data',
    drive_id: 'drv1',
    type: 'DATA',
    title: 'GAME_BACKUP',
    candidates: [],
    created_at: new Date().toISOString(),
  };

  const psxDisc: Disc = {
    id: 'disc-psx',
    drive_id: 'drv1',
    type: 'PSX',
    title: '',
    candidates: [],
    created_at: new Date().toISOString(),
  };

  const vcdDisc: Disc = {
    id: 'disc-vcd',
    drive_id: 'drv1',
    type: 'VCD',
    title: 'VIDEOCD',
    candidates: [],
    created_at: new Date().toISOString(),
  };

  beforeEach(() => {
    profiles.set([dataProfile]);
    settings.set({ 'operation.mode': 'manual' });
    vi.stubGlobal(
      'fetch',
      vi.fn().mockResolvedValue({ ok: true, status: 204, json: async () => undefined }),
    );
    vi.useFakeTimers();
  });

  afterEach(() => {
    vi.unstubAllGlobals();
    vi.useRealTimers();
    settings.set({});
  });

  it('shows the disc-type override control when disc.type is DATA', () => {
    const { getByTestId } = render(AwaitingDecisionCard, { disc: dataDisc });
    expect(getByTestId('disc-type-override')).toBeInTheDocument();
  });

  it('shows the disc-type override control for non-DATA discs too', () => {
    const { getByTestId } = render(AwaitingDecisionCard, { disc: vcdDisc });
    expect(getByTestId('disc-type-override')).toBeInTheDocument();
  });

  it('offers DATA and omits the disc’s own type in the option list', () => {
    const { getByTestId } = render(AwaitingDecisionCard, { disc: vcdDisc });
    const select = getByTestId('disc-type-override') as HTMLSelectElement;
    const values = Array.from(select.options).map((o) => o.value);
    expect(values).toContain('DATA');
    expect(values).not.toContain('VCD');
  });

  it('choosing a type calls setDiscType with the disc id and chosen value', async () => {
    const spy = vi.spyOn(store, 'setDiscType').mockResolvedValue(undefined);
    const { getByTestId } = render(AwaitingDecisionCard, { disc: dataDisc });
    const select = getByTestId('disc-type-override');
    await fireEvent.change(select, { target: { value: 'PSX' } });
    await tick();
    expect(spy).toHaveBeenCalledWith('disc-data', 'PSX');
    spy.mockRestore();
  });

  it('choosing a type cancels the auto-rip countdown', async () => {
    settings.set({ 'operation.mode': 'batch' });
    // Re-identify is slow; keep it pending past the 8 s countdown.
    const spy = vi.spyOn(store, 'setDiscType').mockReturnValue(new Promise(() => {}));
    const startSpy = vi.spyOn(store, 'startDisc');
    const { getByTestId } = render(AwaitingDecisionCard, { disc: dataDisc });
    await tick();
    await fireEvent.change(getByTestId('disc-type-override'), { target: { value: 'PSX' } });
    await vi.advanceTimersByTimeAsync(15_000);
    expect(startSpy).not.toHaveBeenCalled();
    spy.mockRestore();
    startSpy.mockRestore();
  });
});
