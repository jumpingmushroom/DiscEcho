import { describe, it, expect } from 'vitest';
import { autoProfileID } from './profilePick';
import type { Profile } from './wire';

const prof = (id: string, discType: string, name: string, enabled = true): Profile => ({
  id,
  disc_type: discType,
  name,
  engine: 'MakeMKV',
  format: 'MKV',
  preset: '',
  container: 'MKV',
  video_codec: 'copy',
  quality_preset: '',
  hdr_pipeline: '',
  drive_policy: 'any',
  options: {},
  output_path_template: '{{.Title}}',
  enabled,
  step_count: 7,
  created_at: '2026-05-07T12:00:00Z',
  updated_at: '2026-05-07T12:00:00Z',
});

const profiles = [
  prof('off', 'PS2', 'PS2-disabled', false),
  prof('ps2', 'PS2', 'PS2'),
  prof('movie', 'DVD', 'DVD-Movie'),
  prof('series', 'DVD', 'DVD-Series'),
];

describe('autoProfileID', () => {
  it('picks the first enabled profile of the disc type', () => {
    expect(autoProfileID('PS2', profiles)).toBe('ps2');
  });

  it('picks DVD-Series for a tv candidate and DVD-Movie otherwise', () => {
    const tv = { source: 'TMDB', title: 'X', confidence: 90, media_type: 'tv' as const };
    expect(autoProfileID('DVD', profiles, tv)).toBe('series');
    expect(autoProfileID('DVD', profiles, { ...tv, media_type: 'movie' })).toBe('movie');
    expect(autoProfileID('DVD', profiles)).toBe('movie');
  });

  it('returns empty when no enabled profile matches', () => {
    expect(autoProfileID('BDMV', profiles)).toBe('');
  });
});
