// DiscEcho M1.1 wire types — manually mirrored from daemon/state/types.go.
// Update both files when the contract changes.

export type DiscType =
  | 'AUDIO_CD'
  | 'DVD'
  | 'BDMV'
  | 'UHD'
  | 'PSX'
  | 'PS2'
  | 'XBOX'
  | 'SAT'
  | 'DC'
  | 'SEGACD'
  | '3DO'
  | 'PCFX'
  | 'JAGCD'
  | 'CDI'
  | 'PCECD'
  | 'NEOCD'
  | 'CD32'
  | 'FMTOWNS'
  | 'PIPPIN'
  | 'VCD'
  | 'DATA';

export type DriveState = 'idle' | 'identifying' | 'ripping' | 'ejecting' | 'error';

export type JobState =
  | 'queued'
  | 'identifying'
  | 'running'
  | 'paused'
  | 'done'
  | 'failed'
  | 'cancelled'
  | 'interrupted';

// Mirrors the daemon's terminal-state SQL filter in state/store.go.
export const TERMINAL_JOB_STATES: ReadonlyArray<JobState> = [
  'done',
  'failed',
  'cancelled',
  'interrupted',
];

export type StepID =
  | 'detect'
  | 'identify'
  | 'rip'
  | 'transcode'
  | 'compress'
  | 'move'
  | 'notify'
  | 'eject';

export type JobStepState = 'pending' | 'running' | 'done' | 'skipped' | 'failed';

export type LogLevel = 'debug' | 'info' | 'warn' | 'error';

export interface Drive {
  id: string;
  model: string;
  bus: string;
  dev_path: string;
  state: DriveState;
  last_seen_at: string;
  notes?: string;
  current_disc_id?: string;
  last_error?: string;
  last_error_tip?: string;
  // CDDA sample read-offset, in samples. Set via Settings → System →
  // Drives. 0 + source '' means uncalibrated (rip output identical to
  // pre-v0.20 but AccurateRip cannot match); a manually entered value
  // (source 'manual') or auto-detected value (source 'auto') enables
  // AccurateRip verification.
  read_offset: number;
  read_offset_source?: '' | 'manual' | 'auto';
}

// AccurateRipSummary lives inside JobStep.notes.accuraterip for the
// `rip` step of audio-CD jobs (since v0.20). The UI renders a verified
// / unverified / uncalibrated badge off the `status` discriminator.
export interface AccurateRipSummary {
  status: 'verified' | 'unverified' | 'uncalibrated';
  verified_tracks: number;
  total_tracks: number;
  min_confidence?: number;
  max_confidence?: number;
}

export interface Candidate {
  source: string;
  title: string;
  artist?: string;
  year?: number;
  region?: string; // game-disc region (USA / Europe / Japan / …)
  confidence: number;
  mbid?: string;
  tmdb_id?: number;
  igdb_id?: number; // game discs picked via IGDB manual search
  media_type?: 'movie' | 'tv' | '';
  runtime_seconds?: number;
}

export interface HistoryRow {
  job: Job;
  disc: Disc;
}

export interface HistoryResponse {
  rows: HistoryRow[];
  total: number;
  limit: number;
  offset: number;
}

export interface JobDetailResponse {
  job: Job;
  disc: Disc;
}

export interface JobLogLine {
  job_id: string;
  t: string;
  step?: StepID | '';
  level: LogLevel;
  message: string;
}

export interface JobLogsResponse {
  lines: JobLogLine[];
  total: number;
  limit: number;
  offset: number;
}

export type DiscLifecycleState =
  | 'awaiting_decision'
  | 'ripping'
  | 'awaiting_encode'
  | 'encoding'
  | 'done'
  | 'failed'
  | 'cancelled'
  | 'interrupted';

export interface Disc {
  id: string;
  drive_id?: string;
  type: DiscType;
  title?: string;
  year?: number;
  runtime_seconds?: number;
  size_bytes_raw?: number;
  toc_hash?: string;
  metadata_provider?: string;
  metadata_id?: string;
  metadata_json?: string; // raw JSON blob with per-disc-type extended fields
  // null on the wire when the disc has no stored candidates (Go nil slice
  // marshals to JSON null), e.g. a game/data disc detected but not yet
  // identified. Always optional-chain before indexing.
  candidates: Candidate[] | null;
  created_at: string;
  // Aggregate state computed daemon-side from the disc's job history.
  // Optional during deploy window when daemon is upgraded but UI cached.
  lifecycle_state?: DiscLifecycleState;
}

export interface JobStep {
  step: StepID;
  state: JobStepState;
  attempt_count: number;
  started_at?: string;
  finished_at?: string;
  notes?: Record<string, unknown>;
}

export type JobKind = 'rip' | 'transcode' | 'scan';

export interface Job {
  id: string;
  disc_id: string;
  drive_id?: string;
  profile_id: string;
  // kind is always present on rows from the daemon (NOT NULL DEFAULT 'rip'
  // at the SQL layer); optional in TS so the many hand-rolled test
  // fixtures don't all need to spell it out. Treat absent as 'rip'.
  kind?: JobKind;
  parent_job_id?: string;
  spool_path?: string;
  state: JobState;
  active_step?: StepID;
  active_substep?: string;
  progress: number;
  speed?: string;
  eta_seconds?: number;
  elapsed_seconds?: number;
  output_bytes?: number;
  started_at?: string;
  finished_at?: string;
  error_message?: string;
  created_at: string;
  steps?: JobStep[];
}

export interface Profile {
  id: string;
  disc_type: string;
  name: string;
  engine: string;
  format?: string;
  preset?: string;
  container: string;
  video_codec: string;
  quality_preset: string;
  hdr_pipeline: string;
  drive_policy: string;
  options: Record<string, unknown>;
  output_path_template: string;
  enabled: boolean;
  step_count: number;
  created_at: string;
  updated_at: string;
}

export interface Notification {
  id: string;
  name: string;
  url: string;
  tags: string;
  triggers: string;
  enabled: boolean;
  created_at: string;
  updated_at: string;
}

export interface SnapshotPayload {
  drives: Drive[];
  jobs: Job[];
  discs: Disc[];
  profiles: Profile[];
  settings: Record<string, string>;
  stats?: Stats;
}

// RetentionStatus is the GET /api/retention/status response — history totals,
// what the (saved or previewed) policy would prune, and last/next-run info.
export interface RetentionStatus {
  forever: boolean;
  policy: {
    success_days: number;
    success_count: number;
    failed_days: number;
    failed_count: number;
  };
  success_total: number;
  failed_total: number;
  would_delete: { success: number; failed: number; total: number };
  last_run_at?: string;
  last_run_count: number;
  next_run_at: string;
}

export interface ActiveJobsStat {
  value: number;
  delta_1h: number;
  spark_24h: number[];
}
export interface TodayRippedStat {
  bytes: number;
  titles: number;
  spark_7d_bytes: number[];
}
export interface LibraryStat {
  used_bytes: number;
  total_bytes: number;
  available_bytes: number;
  spark_30d_used: number[];
}
export interface Failures7dStat {
  value: number;
  previous: number;
  spark_30d: number[];
}
export interface Stats {
  active_jobs: ActiveJobsStat;
  today_ripped: TodayRippedStat;
  library: LibraryStat;
  failures_7d: Failures7dStat;
}

export type IntegrationName = 'igdb' | 'tmdb' | 'makemkv';
export type IntegrationSource = 'ui' | 'env' | 'unset';

export interface IntegrationStatus {
  name: IntegrationName;
  source: IntegrationSource;
  configured: boolean;
  fields_present: string[];
}

export interface IntegrationDetail extends IntegrationStatus {
  values: Record<string, string>;
}

export interface IntegrationTestResult {
  ok: boolean;
  error?: string;
  http_status?: number;
}

// SSE event types
export type SSEEvent =
  | { event: 'drive.changed'; data: { drive: Drive } }
  | { event: 'disc.detected'; data: { disc: Disc } }
  | { event: 'disc.identified'; data: { disc: Disc; candidates: Candidate[] } }
  | { event: 'job.created'; data: { job: Job } }
  | {
      event: 'job.step';
      data: { job_id: string; step: StepID; state: JobStepState; notes?: Record<string, unknown> };
    }
  | {
      event: 'job.progress';
      data: { job_id: string; step: StepID; pct: number; speed: string; eta_seconds: number };
    }
  | { event: 'job.substep'; data: { job_id: string; substep: string } }
  | {
      event: 'job.log';
      data: { job_id: string; t: string; step?: StepID | ''; level: LogLevel; message: string };
    }
  | { event: 'job.done'; data: { job_id: string } }
  | { event: 'job.failed'; data: { job_id: string; error?: string; state?: 'cancelled' } }
  | { event: 'state.snapshot'; data: SnapshotPayload }
  | { event: 'integrations.changed'; data: { name: IntegrationName; source: IntegrationSource } };

export interface DiscHistoryRow {
  disc: Disc;
  latest_rip_job_id: string;
  latest_transcode_job_id?: string;
  first_attempt_at: string;
  completed_at?: string;
  output_bytes?: number;
  output_paths?: string[];
  attempt_summary?: string;
}

export interface DiscHistoryResponse {
  discs: DiscHistoryRow[];
  total: number;
  limit: number;
  offset: number;
}
