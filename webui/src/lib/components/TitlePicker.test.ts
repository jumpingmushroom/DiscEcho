import '@testing-library/jest-dom/vitest';
import { describe, it, expect, vi, afterEach } from 'vitest';
import { render, fireEvent } from '@testing-library/svelte';
import TitlePicker from './TitlePicker.svelte';
import { profiles, discs, jobs, scanCandidateIndex } from '$lib/store';
import type { Disc, Profile } from '$lib/wire';

const bdProfile: Profile = {
  id: 'p-bd',
  disc_type: 'BDMV',
  name: 'BD',
  engine: 'MakeMKV',
  format: 'MKV',
  preset: '',
  container: 'MKV',
  video_codec: 'copy',
  quality_preset: '',
  hdr_pipeline: '',
  drive_policy: 'any',
  options: { show_title_picker: true },
  output_path_template: '{{.Title}}.mkv',
  enabled: true,
  step_count: 7,
  created_at: '2026-05-07T12:00:00Z',
  updated_at: '2026-05-07T12:00:00Z',
};

const scannedDisc: Disc = {
  id: 'disc-bd',
  drive_id: 'd1',
  type: 'BDMV',
  candidates: [
    { source: 'TMDB', title: 'First', confidence: 40, media_type: 'movie' },
    { source: 'TMDB', title: 'Second', confidence: 30, media_type: 'movie' },
  ],
  metadata_json: JSON.stringify({ scan: { titles: [{ id: 0, duration_sec: 5400 }] } }),
  created_at: '2026-05-12T08:00:00Z',
};

describe('TitlePicker', () => {
  afterEach(() => {
    vi.unstubAllGlobals();
    scanCandidateIndex.clear();
  });

  it('starts the rip with the candidate picked before the scan', async () => {
    profiles.set([bdProfile]);
    discs.set({ [scannedDisc.id]: scannedDisc });
    jobs.set([]);
    scanCandidateIndex.set(scannedDisc.id, 1);
    const fetchSpy = vi.fn().mockResolvedValue({
      ok: true,
      status: 200,
      json: async () => ({ id: 'job-new' }),
    });
    vi.stubGlobal('fetch', fetchSpy);
    const { getByTestId } = render(TitlePicker, { disc: scannedDisc });
    await fireEvent.click(getByTestId('title-picker-confirm'));
    const body = JSON.parse(fetchSpy.mock.calls[0][1].body as string);
    expect(body.candidate_index).toBe(1);
  });
});
