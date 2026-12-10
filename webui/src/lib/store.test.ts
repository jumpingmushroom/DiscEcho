import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { get } from 'svelte/store';
import {
  drives,
  jobs,
  profiles,
  settings,
  discs,
  logs,
  liveStatus,
  selectedJobID,
  selectedProfileID,
  notifications,
  bootstrap,
  handleSSEEvent,
  startDisc,
  cancelJob,
  createProfile,
  updateProfile,
  deleteProfile,
  createNotification,
  updateNotification,
  deleteNotification,
  validateNotification,
  testNotification,
  clearHistory,
  manualIdentify,
  ensureLogBackfill,
  connect,
  bootstrapped,
} from './store';
import { connectSSE, type SSEOptions } from './sse';
import { checkAuth } from './auth';

vi.mock('./sse', () => ({ connectSSE: vi.fn() }));
vi.mock('./auth', async () => {
  const actual = await vi.importActual<typeof import('./auth')>('./auth');
  return { ...actual, checkAuth: vi.fn() };
});
import type { Drive, Job, Disc, Profile } from './wire';

const seedDrive: Drive = {
  id: 'd1',
  model: 'X',
  bus: 'USB · sr0',
  dev_path: '/dev/sr0',
  state: 'idle',
  last_seen_at: '2026-05-07T12:00:00Z',
  read_offset: 0,
};
const seedProfile: Profile = {
  id: 'p1',
  disc_type: 'AUDIO_CD',
  name: 'CD-FLAC',
  engine: 'whipper',
  format: 'FLAC',
  preset: 'AccurateRip',
  container: 'FLAC',
  video_codec: '',
  quality_preset: 'AccurateRip',
  hdr_pipeline: '',
  drive_policy: 'any',
  options: {},
  output_path_template: '{{.Title}}',
  enabled: true,
  step_count: 6,
  created_at: '2026-05-07T12:00:00Z',
  updated_at: '2026-05-07T12:00:00Z',
};
const seedDisc: Disc = {
  id: 'disc-1',
  drive_id: 'd1',
  type: 'AUDIO_CD',
  candidates: [{ source: 'MusicBrainz', title: 'X', confidence: 90, mbid: 'mb-1' }],
  created_at: '2026-05-07T12:00:00Z',
};
const seedJob: Job = {
  id: 'job-1',
  disc_id: 'disc-1',
  drive_id: 'd1',
  profile_id: 'p1',
  state: 'queued',
  progress: 0,
  created_at: '2026-05-07T12:00:00Z',
};

function reset() {
  drives.set([]);
  jobs.set([]);
  profiles.set([]);
  settings.set({});
  discs.set({});
  logs.set({});
  liveStatus.set('connecting');
}

describe('bootstrap', () => {
  let fetchSpy: ReturnType<typeof vi.fn>;

  beforeEach(() => {
    reset();
    fetchSpy = vi.fn();
    vi.stubGlobal('fetch', fetchSpy);
    const store = new Map<string, string>();
    vi.stubGlobal('localStorage', {
      getItem: (k: string) => store.get(k) ?? null,
      setItem: (k: string, v: string) => store.set(k, v),
      removeItem: (k: string) => store.delete(k),
      clear: () => store.clear(),
    });
  });

  afterEach(() => {
    vi.unstubAllGlobals();
  });

  it('hydrates stores from /api/state', async () => {
    fetchSpy.mockResolvedValueOnce({
      ok: true,
      status: 200,
      json: async () => ({
        drives: [seedDrive],
        jobs: [seedJob],
        profiles: [seedProfile],
        settings: { library_path: '/srv/media' },
      }),
    });
    // bootstrap also fetches /api/notifications separately
    fetchSpy.mockResolvedValueOnce({
      ok: true,
      status: 200,
      json: async () => [],
    });

    await bootstrap();
    expect(get(drives)).toHaveLength(1);
    expect(get(drives)[0].id).toBe('d1');
    expect(get(jobs)).toHaveLength(1);
    expect(get(profiles)).toHaveLength(1);
    expect(get(settings)).toEqual({ library_path: '/srv/media' });
  });
});

describe('handleSSEEvent', () => {
  beforeEach(reset);

  it('state.snapshot replaces all stores', () => {
    drives.set([{ ...seedDrive, id: 'old' }]);
    handleSSEEvent('state.snapshot', {
      drives: [seedDrive],
      jobs: [],
      profiles: [],
      settings: {},
    });
    expect(get(drives)).toEqual([seedDrive]);
  });

  it('state.snapshot prunes logs of jobs no longer in $jobs', () => {
    logs.set({ gone: [], kept: [] });
    handleSSEEvent('state.snapshot', {
      drives: [],
      jobs: [{ id: 'kept' }],
      profiles: [],
      settings: {},
    });
    expect(Object.keys(get(logs))).toEqual(['kept']);
  });

  it('drive.changed overlays current_disc_id only when present', () => {
    drives.set([{ ...seedDrive, current_disc_id: 'disc-1' }]);
    handleSSEEvent('drive.changed', { drive_id: seedDrive.id, state: 'idle' });
    expect(get(drives)[0].current_disc_id).toBe('disc-1');
    handleSSEEvent('drive.changed', { drive_id: seedDrive.id, current_disc_id: 'disc-2' });
    expect(get(drives)[0].current_disc_id).toBe('disc-2');
    handleSSEEvent('drive.changed', { drive_id: seedDrive.id, current_disc_id: '' });
    expect(get(drives)[0].current_disc_id).toBeUndefined();
  });

  it('disc.identified keeps fields the payload omits (lifecycle_state)', () => {
    discs.set({ 'disc-1': { ...seedDisc, lifecycle_state: 'failed' } });
    handleSSEEvent('disc.identified', { disc: seedDisc, candidates: [] });
    expect(get(discs)['disc-1'].lifecycle_state).toBe('failed');
    expect(get(discs)['disc-1'].candidates).toEqual([]);
  });

  it('drive.changed patches state on the matching drive (partial payload)', () => {
    // Daemon publishes {drive_id, state}, NOT a full Drive. The handler
    // must patch the existing row, not upsert a (partially-typed) row.
    drives.set([seedDrive]);
    handleSSEEvent('drive.changed', { drive_id: seedDrive.id, state: 'ripping' });
    expect(get(drives)[0].state).toBe('ripping');
    expect(get(drives)).toHaveLength(1);
    // Unrelated fields preserved.
    expect(get(drives)[0].model).toBe(seedDrive.model);
  });

  it('disc.detected stores disc', () => {
    handleSSEEvent('disc.detected', { disc: seedDisc });
    expect(get(discs)['disc-1']).toEqual(seedDisc);
  });

  it('disc.identified replaces disc with full candidates', () => {
    discs.set({ 'disc-1': { ...seedDisc, candidates: [] } });
    handleSSEEvent('disc.identified', { disc: seedDisc, candidates: seedDisc.candidates });
    expect(get(discs)['disc-1'].candidates).toHaveLength(1);
  });

  it('disc.changed overlays picked-candidate fields without losing candidates', () => {
    // StartDisc publisher: payload carries title/year/metadata_* fields
    // that the dashboard reads on the busy-drive RipCard. Unrelated
    // existing keys (candidates, type) must survive the overlay.
    discs.set({
      'disc-1': {
        ...seedDisc,
        title: 'Top Candidate',
        year: 2010,
        metadata_json: '{}',
      },
    });
    handleSSEEvent('disc.changed', {
      id: 'disc-1',
      title: 'Picked Candidate',
      year: 2012,
      metadata_provider: 'TMDB',
      metadata_id: '42',
      metadata_json: '{"poster_url":"https://example.test/cover.jpg"}',
      runtime_seconds: 5400,
    });
    const d = get(discs)['disc-1'];
    expect(d.title).toBe('Picked Candidate');
    expect(d.year).toBe(2012);
    expect(d.metadata_provider).toBe('TMDB');
    expect(d.metadata_id).toBe('42');
    expect(d.metadata_json).toBe('{"poster_url":"https://example.test/cover.jpg"}');
    expect(d.runtime_seconds).toBe(5400);
    expect(d.candidates).toEqual(seedDisc.candidates);
    expect(d.type).toBe(seedDisc.type);
  });

  it('disc.changed leaves unrelated fields alone when payload omits them', () => {
    // Scan publisher only sends {id, metadata_json}; title/year/provider
    // must not be undefined'd.
    discs.set({
      'disc-1': {
        ...seedDisc,
        title: 'Existing Title',
        year: 2010,
        metadata_provider: 'MusicBrainz',
      },
    });
    handleSSEEvent('disc.changed', {
      id: 'disc-1',
      metadata_json: '{"scan":{"titles":[]}}',
    });
    const d = get(discs)['disc-1'];
    expect(d.title).toBe('Existing Title');
    expect(d.year).toBe(2010);
    expect(d.metadata_provider).toBe('MusicBrainz');
    expect(d.metadata_json).toBe('{"scan":{"titles":[]}}');
  });

  it('job.created prepends the job', () => {
    handleSSEEvent('job.created', { job: seedJob });
    expect(get(jobs)).toEqual([seedJob]);
  });

  it('job.progress merges by id without losing other fields', () => {
    jobs.set([{ ...seedJob, state: 'running' }]);
    handleSSEEvent('job.progress', {
      job_id: 'job-1',
      step: 'rip',
      pct: 42.5,
      speed: '8×',
      eta_seconds: 30,
    });
    const j = get(jobs)[0];
    expect(j.progress).toBe(42.5);
    expect(j.speed).toBe('8×');
    expect(j.eta_seconds).toBe(30);
    expect(j.state).toBe('running');
  });

  it('job.step updates active_step + step state', () => {
    jobs.set([
      {
        ...seedJob,
        state: 'running',
        steps: [{ step: 'rip', state: 'pending', attempt_count: 0 }],
      },
    ]);
    handleSSEEvent('job.step', { job_id: 'job-1', step: 'rip', state: 'running' });
    const j = get(jobs)[0];
    expect(j.active_step).toBe('rip');
    expect(j.steps?.[0].state).toBe('running');
  });

  it('job.substep patches active_substep by id', () => {
    jobs.set([{ ...seedJob, state: 'running', active_step: 'rip' }]);
    handleSSEEvent('job.substep', { job_id: 'job-1', substep: 'REFINE' });
    expect(get(jobs)[0].active_substep).toBe('REFINE');
  });

  it('job.step done clears the lingering active_substep', () => {
    jobs.set([
      {
        ...seedJob,
        state: 'running',
        active_step: 'rip',
        active_substep: 'REFINE',
        steps: [{ step: 'rip', state: 'running', attempt_count: 0 }],
      },
    ]);
    handleSSEEvent('job.step', { job_id: 'job-1', step: 'rip', state: 'done' });
    expect(get(jobs)[0].active_substep).toBe('');
  });

  it('job.log ring-buffers up to 300 lines per job', () => {
    for (let i = 0; i < 320; i++) {
      handleSSEEvent('job.log', {
        job_id: 'job-1',
        t: '2026-05-07T12:00:00.000Z',
        level: 'info',
        message: `line ${i}`,
      });
    }
    const buf = get(logs)['job-1'];
    expect(buf).toHaveLength(300);
    expect(buf[0].message).toBe('line 20');
    expect(buf[299].message).toBe('line 319');
  });

  it('job.log carries the daemon-provided step tag', () => {
    handleSSEEvent('job.log', {
      job_id: 'job-1',
      t: '2026-05-07T12:00:00.000Z',
      step: 'rip',
      level: 'info',
      message: 'rip line',
    });
    const buf = get(logs)['job-1'];
    expect(buf?.[0].step).toBe('rip');
  });

  it('job.done sets state=done', () => {
    jobs.set([{ ...seedJob, state: 'running' }]);
    handleSSEEvent('job.done', { job_id: 'job-1' });
    expect(get(jobs)[0].state).toBe('done');
  });

  it('job.failed sets state and error_message', () => {
    jobs.set([{ ...seedJob, state: 'running' }]);
    handleSSEEvent('job.failed', { job_id: 'job-1', error: 'whipper exit 1' });
    expect(get(jobs)[0].state).toBe('failed');
    expect(get(jobs)[0].error_message).toBe('whipper exit 1');
  });

  it('job.failed with state=cancelled sets cancelled', () => {
    jobs.set([{ ...seedJob, state: 'running' }]);
    handleSSEEvent('job.failed', { job_id: 'job-1', state: 'cancelled' });
    expect(get(jobs)[0].state).toBe('cancelled');
  });
});

describe('imperatives', () => {
  let fetchSpy: ReturnType<typeof vi.fn>;

  beforeEach(() => {
    reset();
    fetchSpy = vi.fn();
    vi.stubGlobal('fetch', fetchSpy);
  });

  afterEach(() => {
    vi.unstubAllGlobals();
  });

  it('startDisc POSTs and returns the new job', async () => {
    fetchSpy.mockResolvedValueOnce({
      ok: true,
      status: 200,
      json: async () => seedJob,
    });
    const got = await startDisc('disc-1', 'p1', 0);
    expect(got).toEqual(seedJob);
    expect(fetchSpy).toHaveBeenCalledWith(
      '/api/discs/disc-1/start',
      expect.objectContaining({ method: 'POST' }),
    );
  });

  it('cancelJob POSTs', async () => {
    fetchSpy.mockResolvedValueOnce({ ok: true, status: 204 });
    await cancelJob('job-1');
    expect(fetchSpy).toHaveBeenCalledWith(
      '/api/jobs/job-1/cancel',
      expect.objectContaining({ method: 'POST' }),
    );
  });
});

describe('manualIdentify', () => {
  let fetchSpy: ReturnType<typeof vi.fn>;

  beforeEach(() => {
    discs.set({});
    fetchSpy = vi.fn();
    vi.stubGlobal('fetch', fetchSpy);
  });

  afterEach(() => {
    vi.unstubAllGlobals();
  });

  it('POSTs and updates discs[id] with new candidates', async () => {
    discs.set({
      'disc-1': {
        id: 'disc-1',
        type: 'DVD',
        candidates: [],
        created_at: '2026-05-07T12:00:00Z',
      },
    });
    const newCands = [
      {
        source: 'TMDB',
        title: 'Found',
        year: 2020,
        confidence: 80,
        tmdb_id: 99,
        media_type: 'movie' as const,
      },
    ];
    fetchSpy.mockResolvedValueOnce({
      ok: true,
      status: 200,
      json: async () => ({
        disc: {
          id: 'disc-1',
          type: 'DVD',
          candidates: newCands,
          created_at: '2026-05-07T12:00:00Z',
        },
        candidates: newCands,
      }),
    });

    const got = await manualIdentify('disc-1', 'Found', 'movie');
    expect(got).toEqual(newCands);
    expect(fetchSpy).toHaveBeenCalledWith(
      '/api/discs/disc-1/identify',
      expect.objectContaining({
        method: 'POST',
        body: JSON.stringify({ query: 'Found', media_type: 'movie' }),
      }),
    );
    const updated = get(discs)['disc-1'];
    expect(updated.candidates).toEqual(newCands);
  });

  it('defaults media_type to both when omitted', async () => {
    discs.set({
      'disc-1': {
        id: 'disc-1',
        type: 'DVD',
        candidates: [],
        created_at: '2026-05-07T12:00:00Z',
      },
    });
    fetchSpy.mockResolvedValueOnce({
      ok: true,
      status: 200,
      json: async () => ({
        disc: {
          id: 'disc-1',
          type: 'DVD',
          candidates: [],
          created_at: '2026-05-07T12:00:00Z',
        },
        candidates: [],
      }),
    });
    await manualIdentify('disc-1', 'X');
    const body = JSON.parse(fetchSpy.mock.calls[0][1].body);
    expect(body.media_type).toBe('both');
  });
});

describe('selectedJobID', () => {
  beforeEach(() => {
    selectedJobID.set(null);
  });

  it('defaults to null', () => {
    expect(get(selectedJobID)).toBeNull();
  });

  it('can be set and cleared', () => {
    selectedJobID.set('job-1');
    expect(get(selectedJobID)).toBe('job-1');
    selectedJobID.set(null);
    expect(get(selectedJobID)).toBeNull();
  });
});

const seedProfileFixture: Profile = {
  id: 'p1',
  disc_type: 'AUDIO_CD',
  name: 'CD-FLAC',
  engine: 'whipper',
  format: 'FLAC',
  preset: 'AccurateRip',
  container: 'FLAC',
  video_codec: '',
  quality_preset: 'AccurateRip',
  hdr_pipeline: '',
  drive_policy: 'any',
  options: {},
  output_path_template: '{{.Title}}.flac',
  enabled: true,
  step_count: 6,
  created_at: '2026-05-07T12:00:00Z',
  updated_at: '2026-05-07T12:00:00Z',
};

describe('selectedProfileID', () => {
  beforeEach(() => {
    selectedProfileID.set(null);
  });

  it('defaults to null', () => {
    expect(get(selectedProfileID)).toBeNull();
  });

  it('can be set and cleared', () => {
    selectedProfileID.set('p1');
    expect(get(selectedProfileID)).toBe('p1');
    selectedProfileID.set(null);
    expect(get(selectedProfileID)).toBeNull();
  });
});

describe('profile mutations', () => {
  let fetchSpy: ReturnType<typeof vi.fn>;

  beforeEach(() => {
    profiles.set([]);
    fetchSpy = vi.fn();
    vi.stubGlobal('fetch', fetchSpy);
  });

  afterEach(() => {
    vi.unstubAllGlobals();
  });

  it('createProfile POSTs and returns the response Profile', async () => {
    fetchSpy.mockResolvedValueOnce({
      ok: true,
      status: 201,
      json: async () => seedProfileFixture,
    });
    const got = await createProfile({
      disc_type: 'AUDIO_CD',
      name: 'CD-FLAC',
      engine: 'whipper',
      format: 'FLAC',
      preset: 'AccurateRip',
      container: 'FLAC',
      video_codec: '',
      quality_preset: 'AccurateRip',
      hdr_pipeline: '',
      drive_policy: 'any',
      options: {},
      output_path_template: '{{.Title}}.flac',
      enabled: true,
      step_count: 6,
    });
    expect(got.id).toBe('p1');
    const [url, init] = fetchSpy.mock.calls[0];
    expect(url).toBe('/api/profiles');
    expect((init as RequestInit).method).toBe('POST');
  });

  it('updateProfile PUTs to /api/profiles/:id', async () => {
    fetchSpy.mockResolvedValueOnce({
      ok: true,
      status: 200,
      json: async () => ({ ...seedProfileFixture, name: 'renamed' }),
    });
    const got = await updateProfile('p1', { ...seedProfileFixture, name: 'renamed' });
    expect(got.name).toBe('renamed');
    const [url, init] = fetchSpy.mock.calls[0];
    expect(url).toBe('/api/profiles/p1');
    expect((init as RequestInit).method).toBe('PUT');
  });

  it('deleteProfile DELETEs and resolves to undefined on 204', async () => {
    fetchSpy.mockResolvedValueOnce({
      ok: true,
      status: 204,
    });
    await deleteProfile('p1');
    const [url, init] = fetchSpy.mock.calls[0];
    expect(url).toBe('/api/profiles/p1');
    expect((init as RequestInit).method).toBe('DELETE');
  });
});

describe('profile.changed SSE handler', () => {
  beforeEach(() => {
    profiles.set([seedProfileFixture]);
    selectedProfileID.set(null);
  });

  it('upserts on profile payload', () => {
    handleSSEEvent('profile.changed', {
      profile: { ...seedProfileFixture, name: 'renamed' },
    });
    const arr = get(profiles);
    expect(arr).toHaveLength(1);
    expect(arr[0].name).toBe('renamed');
  });

  it('inserts a new profile when ID is unknown', () => {
    handleSSEEvent('profile.changed', {
      profile: { ...seedProfileFixture, id: 'p2', name: 'new' },
    });
    const arr = get(profiles);
    expect(arr).toHaveLength(2);
    expect(arr.find((p) => p.id === 'p2')?.name).toBe('new');
  });

  it('removes on deleted payload AND clears selectedProfileID if matching', () => {
    selectedProfileID.set('p1');
    handleSSEEvent('profile.changed', { profile_id: 'p1', deleted: true });
    expect(get(profiles)).toHaveLength(0);
    expect(get(selectedProfileID)).toBeNull();
  });

  it('removes on deleted payload but leaves selectedProfileID alone if different', () => {
    selectedProfileID.set('p9');
    handleSSEEvent('profile.changed', { profile_id: 'p1', deleted: true });
    expect(get(profiles)).toHaveLength(0);
    expect(get(selectedProfileID)).toBe('p9');
  });
});

const seedNotification = {
  id: 'n-1',
  name: 'x',
  url: 'ntfy://a',
  tags: '',
  triggers: 'done',
  enabled: true,
  created_at: '',
  updated_at: '',
};

describe('notifications imperatives', () => {
  let fetchSpy: ReturnType<typeof vi.fn>;

  beforeEach(() => {
    fetchSpy = vi.fn();
    vi.stubGlobal('fetch', fetchSpy);
  });

  afterEach(() => {
    vi.unstubAllGlobals();
  });

  it('createNotification POSTs and returns the row', async () => {
    fetchSpy.mockResolvedValueOnce({
      ok: true,
      status: 201,
      json: async () => seedNotification,
    });
    const got = await createNotification({
      name: 'x',
      url: 'ntfy://a',
      tags: '',
      triggers: 'done',
      enabled: true,
    });
    expect(fetchSpy).toHaveBeenCalledWith(
      '/api/notifications',
      expect.objectContaining({ method: 'POST' }),
    );
    expect(got.id).toBe('n-1');
  });

  it('updateNotification PUTs to /api/notifications/:id', async () => {
    fetchSpy.mockResolvedValueOnce({
      ok: true,
      status: 200,
      json: async () => ({ ...seedNotification, name: 'updated' }),
    });
    await updateNotification('n-1', { ...seedNotification, name: 'updated' });
    expect(fetchSpy).toHaveBeenCalledWith(
      '/api/notifications/n-1',
      expect.objectContaining({ method: 'PUT' }),
    );
  });

  it('deleteNotification DELETEs', async () => {
    fetchSpy.mockResolvedValueOnce({
      ok: true,
      status: 204,
    });
    await deleteNotification('n-1');
    expect(fetchSpy).toHaveBeenCalledWith(
      '/api/notifications/n-1',
      expect.objectContaining({ method: 'DELETE' }),
    );
  });

  it('validateNotification returns ok+error from JSON body', async () => {
    fetchSpy.mockResolvedValueOnce({
      ok: true,
      status: 200,
      json: async () => ({ ok: false, error: 'bad url' }),
    });
    const res = await validateNotification('n-1');
    expect(res.ok).toBe(false);
    expect(res.error).toBe('bad url');
  });

  it('testNotification returns sent=true on 200', async () => {
    fetchSpy.mockResolvedValueOnce({
      ok: true,
      status: 200,
      json: async () => ({ sent: true }),
    });
    const res = await testNotification('n-1');
    expect(res.sent).toBe(true);
  });

  it('testNotification handles 502 sent=false', async () => {
    fetchSpy.mockResolvedValueOnce({
      ok: false,
      status: 502,
      text: async () => '{"sent":false,"error":"delivery failed"}',
    });
    const res = await testNotification('n-1');
    expect(res.sent).toBe(false);
    expect(res.error).toContain('delivery failed');
  });
});

describe('notification.changed SSE handler', () => {
  beforeEach(() => {
    notifications.set([]);
  });

  it('upserts on update payload', () => {
    handleSSEEvent('notification.changed', { notification: seedNotification });
    const arr = get(notifications);
    expect(arr.length).toBe(1);
    expect(arr[0].id).toBe('n-1');
  });

  it('removes on delete payload', () => {
    notifications.set([seedNotification]);
    handleSSEEvent('notification.changed', { notification_id: 'n-1', deleted: true });
    expect(get(notifications).length).toBe(0);
  });
});

describe('prefs', () => {
  let fetchSpy: ReturnType<typeof vi.fn>;

  beforeEach(() => {
    fetchSpy = vi.fn();
    vi.stubGlobal('fetch', fetchSpy);
  });

  afterEach(() => {
    vi.unstubAllGlobals();
  });

  it('updateRetention PUTs the right keys', async () => {
    fetchSpy.mockResolvedValueOnce({
      ok: true,
      status: 200,
      json: async () => ({ ok: true }),
    });
    const { updateRetention } = await import('./store');
    await updateRetention({
      forever: false,
      successDays: 60,
      successCount: null,
      failedDays: 14,
      failedCount: null,
    });
    const call = fetchSpy.mock.calls[0];
    const body = JSON.parse((call[1] as RequestInit).body as string);
    expect(body['retention.forever']).toBe(false);
    expect(body['retention.success.days']).toBe(60);
    expect(body['retention.success.count']).toBe(0);
    expect(body['retention.failed.days']).toBe(14);
    expect(body['retention.failed.count']).toBe(0);
  });
});

describe('clearHistory', () => {
  let fetchSpy: ReturnType<typeof vi.fn>;

  beforeEach(() => {
    fetchSpy = vi.fn();
    vi.stubGlobal('fetch', fetchSpy);
  });

  afterEach(() => {
    vi.unstubAllGlobals();
  });

  it('POSTs to /api/history/clear and returns the deleted count', async () => {
    fetchSpy.mockResolvedValueOnce({
      ok: true,
      status: 200,
      json: async () => ({ deleted: 7 }),
    });
    const got = await clearHistory();
    expect(got).toBe(7);
    expect(fetchSpy).toHaveBeenCalledWith(
      '/api/history/clear',
      expect.objectContaining({ method: 'POST' }),
    );
  });

  it('throws on HTTP error', async () => {
    fetchSpy.mockResolvedValueOnce({
      ok: false,
      status: 500,
      text: async () => 'boom',
    });
    await expect(clearHistory()).rejects.toThrow('500');
  });
});

describe('ensureLogBackfill', () => {
  let fetchSpy: ReturnType<typeof vi.fn>;

  beforeEach(() => {
    reset();
    fetchSpy = vi.fn();
    vi.stubGlobal('fetch', fetchSpy);
  });

  afterEach(() => {
    vi.unstubAllGlobals();
  });

  it('fetches /api/jobs/:id/logs and seeds the ring when empty', async () => {
    fetchSpy.mockResolvedValueOnce({
      ok: true,
      status: 200,
      json: async () => ({
        lines: [
          { job_id: 'job-1', t: '2026-05-15T12:49:10Z', level: 'info', message: 'A' },
          { job_id: 'job-1', t: '2026-05-15T12:49:11Z', level: 'info', message: 'B' },
        ],
        total: 2,
        limit: 300,
        offset: 0,
      }),
    });
    await ensureLogBackfill('job-1');
    const ring = get(logs)['job-1'] ?? [];
    expect(ring.map((l) => l.message)).toEqual(['A', 'B']);
    expect(fetchSpy).toHaveBeenCalledTimes(1);
    expect(fetchSpy.mock.calls[0][0]).toContain('/api/jobs/job-1/logs');
  });

  it('no-ops when the ring already has entries', async () => {
    logs.set({
      'job-1': [{ job_id: 'job-1', t: '2026-05-15T12:49:10Z', level: 'info', message: 'live' }],
    });
    await ensureLogBackfill('job-1');
    expect(fetchSpy).not.toHaveBeenCalled();
    expect(get(logs)['job-1']).toHaveLength(1);
  });

  it('de-dupes against SSE lines that arrived while the fetch was in flight', async () => {
    let resolve: (v: unknown) => void = () => {};
    fetchSpy.mockReturnValueOnce(
      new Promise((r) => {
        resolve = r;
      }),
    );
    const inFlight = ensureLogBackfill('job-1');
    // SSE landed "B" between the empty-ring check and the response.
    logs.set({
      'job-1': [{ job_id: 'job-1', t: '2026-05-15T12:49:11Z', level: 'info', message: 'B' }],
    });
    resolve({
      ok: true,
      status: 200,
      json: async () => ({
        lines: [
          { job_id: 'job-1', t: '2026-05-15T12:49:10Z', level: 'info', message: 'A' },
          { job_id: 'job-1', t: '2026-05-15T12:49:11Z', level: 'info', message: 'B' },
        ],
        total: 2,
        limit: 300,
        offset: 0,
      }),
    });
    await inFlight;
    const ring = get(logs)['job-1'] ?? [];
    // A is prepended; B already in the ring from SSE, so not duplicated.
    expect(ring.map((l) => l.message)).toEqual(['A', 'B']);
  });

  it('soft-fails on HTTP error without touching the ring', async () => {
    fetchSpy.mockResolvedValueOnce({
      ok: false,
      status: 500,
      text: async () => 'boom',
    });
    await ensureLogBackfill('job-1');
    expect(get(logs)['job-1']).toBeUndefined();
  });

  it('does not race a second concurrent call for the same job', async () => {
    let resolve: (v: unknown) => void = () => {};
    const pending = new Promise((r) => {
      resolve = r;
    });
    fetchSpy.mockReturnValueOnce(pending);
    const first = ensureLogBackfill('job-1');
    const second = ensureLogBackfill('job-1');
    resolve({
      ok: true,
      status: 200,
      json: async () => ({ lines: [], total: 0, limit: 300, offset: 0 }),
    });
    await Promise.all([first, second]);
    expect(fetchSpy).toHaveBeenCalledTimes(1);
  });
});

describe('connect auth check', () => {
  const closeMock = vi.fn();
  let opts: SSEOptions;

  beforeEach(() => {
    reset();
    closeMock.mockReset();
    vi.mocked(checkAuth).mockReset();
    vi.mocked(connectSSE)
      .mockReset()
      .mockImplementation((_url, _names, _handler, o) => {
        opts = o ?? {};
        return { close: closeMock };
      });
  });

  it('SSE error with lost auth closes connection', async () => {
    vi.mocked(checkAuth).mockResolvedValue('required');
    const disconnect = connect();
    opts.onStatusChange?.('reconnecting');
    expect(get(liveStatus)).toBe('reconnecting');
    await vi.waitFor(() => expect(closeMock).toHaveBeenCalled());
    disconnect();
  });

  it('SSE error with server unreachable keeps state and checks once', async () => {
    vi.mocked(checkAuth).mockResolvedValue('open');
    const disconnect = connect();
    opts.onStatusChange?.('reconnecting');
    opts.onStatusChange?.('reconnecting');
    await Promise.resolve();
    await Promise.resolve();
    expect(checkAuth).toHaveBeenCalledTimes(1);
    expect(closeMock).not.toHaveBeenCalled();
    opts.onStatusChange?.('live');
    opts.onStatusChange?.('reconnecting');
    expect(checkAuth).toHaveBeenCalledTimes(2);
    await Promise.resolve();
    expect(closeMock).not.toHaveBeenCalled();
    disconnect();
  });
});

describe('bootstrapped', () => {
  afterEach(() => {
    vi.unstubAllGlobals();
  });

  it('flips true once the first state snapshot arrives over SSE', () => {
    bootstrapped.set(false);
    handleSSEEvent('state.snapshot', {
      drives: [],
      jobs: [],
      discs: [],
      profiles: [],
      settings: {},
    });
    expect(get(bootstrapped)).toBe(true);
  });

  it('flips true after bootstrap() loads /api/state', async () => {
    bootstrapped.set(false);
    const f = vi.fn().mockResolvedValue({
      ok: true,
      status: 200,
      json: async () => ({ drives: [], jobs: [], discs: [], profiles: [], settings: {} }),
    });
    vi.stubGlobal('fetch', f);
    await bootstrap();
    expect(get(bootstrapped)).toBe(true);
  });
});
