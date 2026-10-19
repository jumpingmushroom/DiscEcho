// Package state holds DiscEcho's persistent and in-memory state model:
// the resource types (Drive, Disc, Job, Profile, etc.) plus the SQLite
// store and event broadcaster that back them.
package state

import "time"

// DiscType is the canonical disc-type discriminator. The string values
// land verbatim in SQLite and the wire JSON.
type DiscType string

const (
	DiscTypeAudioCD  DiscType = "AUDIO_CD"
	DiscTypeDVD      DiscType = "DVD"
	DiscTypeBDMV     DiscType = "BDMV"
	DiscTypeUHD      DiscType = "UHD"
	DiscTypePSX      DiscType = "PSX"
	DiscTypePS2      DiscType = "PS2"
	DiscTypeXBOX     DiscType = "XBOX"
	DiscTypeSAT      DiscType = "SAT"
	DiscTypeDC       DiscType = "DC"
	DiscTypeSegaCD   DiscType = "SEGACD"
	DiscType3DO      DiscType = "3DO"
	DiscTypePCFX     DiscType = "PCFX"
	DiscTypeJaguarCD DiscType = "JAGCD"
	DiscTypeCDi      DiscType = "CDI"
	DiscTypePCECD    DiscType = "PCECD"
	DiscTypeNeoCD    DiscType = "NEOCD"
	DiscTypeCD32     DiscType = "CD32"
	DiscTypeFMTowns  DiscType = "FMTOWNS"
	DiscTypePippin   DiscType = "PIPPIN"
	DiscTypeVCD      DiscType = "VCD"
	DiscTypeData     DiscType = "DATA"
)

// HasTranscodeHalf reports whether the pipeline for a disc of this
// type splits rip into a separate compute-bound transcode job. False
// for types whose monolithic rip job ends in a library-ready file.
func (t DiscType) HasTranscodeHalf() bool {
	switch t {
	case DiscTypeDVD, DiscTypeBDMV, DiscTypeUHD:
		return true
	}
	return false
}

// DiscLifecycleState is the disc-as-unit aggregate state derived from
// the disc's rip + transcode chain. Computed (not stored) by
// Store.LifecycleStates and stamped onto Disc by buildSnapshot.
type DiscLifecycleState string

const (
	// DiscLifecycleAwaitingDecision — identify done, candidate list
	// shown, user has not picked. Either no jobs exist for the disc,
	// or every prior rip attempt is terminal-failed/cancelled/interrupted.
	DiscLifecycleAwaitingDecision DiscLifecycleState = "awaiting_decision"

	// DiscLifecycleRipping — a rip job is queued or running on a drive.
	DiscLifecycleRipping DiscLifecycleState = "ripping"

	// DiscLifecycleAwaitingEncode — rip done, transcode-half required
	// but not yet queued. Transient (orchestrator queues the child
	// within milliseconds) but emitted when the gap is observable.
	DiscLifecycleAwaitingEncode DiscLifecycleState = "awaiting_encode"

	// DiscLifecycleEncoding — transcode job queued or running on the
	// compute pool.
	DiscLifecycleEncoding DiscLifecycleState = "encoding"

	// DiscLifecycleDone — files are in the library. For DVD/BDMV/UHD
	// this means the transcode-half is done; for other types the rip
	// is the terminal step.
	DiscLifecycleDone DiscLifecycleState = "done"

	// DiscLifecycleFailed — the latest attempt's terminal job (rip or
	// transcode, whichever is the journey terminus) is failed and
	// nothing newer has succeeded.
	DiscLifecycleFailed DiscLifecycleState = "failed"

	// DiscLifecycleCancelled — same shape as failed, terminal state
	// is cancelled.
	DiscLifecycleCancelled DiscLifecycleState = "cancelled"

	// DiscLifecycleInterrupted — same shape as failed, terminal state
	// is interrupted (daemon crash mid-job).
	DiscLifecycleInterrupted DiscLifecycleState = "interrupted"
)

// DriveState transitions:
//
//	idle → identifying → ripping → ejecting → idle
//	any → error (manual recovery via /api/drives/:id rescan)
type DriveState string

const (
	DriveStateIdle        DriveState = "idle"
	DriveStateIdentifying DriveState = "identifying"
	DriveStateRipping     DriveState = "ripping"
	DriveStateEjecting    DriveState = "ejecting"
	DriveStateError       DriveState = "error"
)

// JobState transitions:
//
//	queued → identifying → running → done | failed | cancelled
//	running → paused (M1: never; pause is 501)
//	any except {done,failed,cancelled} → interrupted (on daemon crash)
type JobState string

const (
	JobStateQueued      JobState = "queued"
	JobStateIdentifying JobState = "identifying"
	JobStateRunning     JobState = "running"
	JobStatePaused      JobState = "paused"
	JobStateDone        JobState = "done"
	JobStateFailed      JobState = "failed"
	JobStateCancelled   JobState = "cancelled"
	JobStateInterrupted JobState = "interrupted"
)

// StepID names a position in the canonical 8-step pipeline. Order is
// fixed; profiles set Skip=true on irrelevant steps.
type StepID string

const (
	StepDetect    StepID = "detect"
	StepIdentify  StepID = "identify"
	StepRip       StepID = "rip"
	StepTranscode StepID = "transcode"
	StepCompress  StepID = "compress"
	StepMove      StepID = "move"
	StepNotify    StepID = "notify"
	StepEject     StepID = "eject"
)

// CanonicalSteps returns the eight-step order materialised on kind='rip'
// jobs (monolithic and split pipelines alike); kind='transcode' children
// get CanonicalTranscodeSteps.
func CanonicalSteps() []StepID {
	return []StepID{
		StepDetect, StepIdentify, StepRip, StepTranscode,
		StepCompress, StepMove, StepNotify, StepEject,
	}
}

// CanonicalTranscodeSteps is the compute-bound tail: transcode →
// compress → move → notify. Materialised onto kind='transcode' jobs
// after the parent rip job succeeds.
func CanonicalTranscodeSteps() []StepID {
	return []StepID{StepTranscode, StepCompress, StepMove, StepNotify}
}

// CanonicalScanSteps is the single-step list for kind='scan' jobs:
// a short drive-bound MakeMKV / HandBrake scan that enumerates titles
// without ripping. Reuses StepIdentify so the existing CHECK
// constraint on job_steps.step doesn't need rewriting.
func CanonicalScanSteps() []StepID {
	return []StepID{StepIdentify}
}

// JobKind discriminates rip-half from transcode-half jobs, plus the
// short scan jobs the title-picker flow uses. Monolithic (audio CD /
// DATA) pipelines keep kind='rip' and run the whole canonical 8-step
// list inside a single job.
type JobKind string

const (
	JobKindRip       JobKind = "rip"
	JobKindTranscode JobKind = "transcode"
	JobKindScan      JobKind = "scan"
)

// JobStepState transitions:
//
//	pending → running → done | failed | skipped
type JobStepState string

const (
	JobStepStatePending JobStepState = "pending"
	JobStepStateRunning JobStepState = "running"
	JobStepStateDone    JobStepState = "done"
	JobStepStateSkipped JobStepState = "skipped"
	JobStepStateFailed  JobStepState = "failed"
)

type LogLevel string

const (
	LogLevelDebug LogLevel = "debug"
	LogLevelInfo  LogLevel = "info"
	LogLevelWarn  LogLevel = "warn"
	LogLevelError LogLevel = "error"
)

// Drive is a row of the `drives` table.
type Drive struct {
	ID            string     `json:"id"`
	Model         string     `json:"model"`
	Bus           string     `json:"bus"`
	DevPath       string     `json:"dev_path"`
	State         DriveState `json:"state"`
	LastSeenAt    time.Time  `json:"last_seen_at"`
	Notes         string     `json:"notes,omitempty"`
	CurrentDiscID string     `json:"current_disc_id,omitempty"` // computed, not stored
	LastError     string     `json:"last_error,omitempty"`
	LastErrorTip  string     `json:"last_error_tip,omitempty"` // derived from LastError via DriveErrorTip; not stored
	// ReadOffset is the per-drive CDDA sample read-offset (in samples)
	// passed to `whipper cd rip -o <n>`. 0 is the legacy default and
	// guarantees rip output identical to pre-v0.20.0 — but rips at
	// offset 0 cannot match AccurateRip checksums for any drive whose
	// hardware offset is non-zero (i.e. almost every drive). Users who
	// want AccurateRip verification set this from Settings → System.
	ReadOffset       int    `json:"read_offset"`
	ReadOffsetSource string `json:"read_offset_source,omitempty"` // '' | 'manual' | 'auto'
}

// Candidate is a single MB (or other source) match for a disc.
type Candidate struct {
	Source         string `json:"source"`
	Title          string `json:"title"`
	Artist         string `json:"artist,omitempty"`
	Year           int    `json:"year,omitempty"`
	Region         string `json:"region,omitempty"` // game-disc region (USA / Europe / Japan / ...)
	Confidence     int    `json:"confidence"`
	MBID           string `json:"mbid,omitempty"`
	TMDBID         int    `json:"tmdb_id,omitempty"`
	IGDBID         int    `json:"igdb_id,omitempty"`         // game discs picked via IGDB manual search
	MediaType      string `json:"media_type,omitempty"`      // 'movie' | 'tv' | '' (audio CD)
	RuntimeSeconds int    `json:"runtime_seconds,omitempty"` // populated by per-pick TMDB /movie/{id} fetch when the user picks
}

// Disc is a row of the `discs` table.
type Disc struct {
	ID               string      `json:"id"`
	DriveID          string      `json:"drive_id,omitempty"`
	Type             DiscType    `json:"type"`
	Title            string      `json:"title,omitempty"`
	Year             int         `json:"year,omitempty"`
	RuntimeSeconds   int         `json:"runtime_seconds,omitempty"`
	SizeBytesRaw     int64       `json:"size_bytes_raw,omitempty"`
	TOCHash          string      `json:"toc_hash,omitempty"`
	MetadataProvider string      `json:"metadata_provider,omitempty"`
	MetadataID       string      `json:"metadata_id,omitempty"`
	MetadataJSON     string      `json:"metadata_json,omitempty"` // extended per-disc-type display data
	Candidates       []Candidate `json:"candidates"`
	CreatedAt        time.Time   `json:"created_at"`
	// LifecycleState is the disc-as-unit aggregate computed at
	// snapshot-build time from the disc's job history. Not persisted
	// to the DB; populated by buildSnapshot via Store.LifecycleStates.
	LifecycleState DiscLifecycleState `json:"lifecycle_state,omitempty"`
}

// JobStep is a row of the `job_steps` table.
type JobStep struct {
	Step         StepID         `json:"step"`
	State        JobStepState   `json:"state"`
	AttemptCount int            `json:"attempt_count"`
	StartedAt    *time.Time     `json:"started_at,omitempty"`
	FinishedAt   *time.Time     `json:"finished_at,omitempty"`
	Notes        map[string]any `json:"notes,omitempty"`
}

// Job is a row of the `jobs` table.
// Stats is the dashboard's top-widgets payload. Computed once per
// /api/stats request by Store.Stats + the API layer's statfs walk
// + the in-memory active-jobs sampler.
type Stats struct {
	ActiveJobs  ActiveJobsStat  `json:"active_jobs"`
	TodayRipped TodayRippedStat `json:"today_ripped"`
	Library     LibraryStat     `json:"library"`
	Failures7d  Failures7dStat  `json:"failures_7d"`
}

// ActiveJobsStat is the ACTIVE JOBS widget payload.
type ActiveJobsStat struct {
	Value    int   `json:"value"`
	Delta1h  int   `json:"delta_1h"`
	Spark24h []int `json:"spark_24h"` // exactly 24 hourly samples, oldest first
}

// TodayRippedStat is the TODAY RIPPED widget payload.
type TodayRippedStat struct {
	Bytes        int64   `json:"bytes"`
	Titles       int     `json:"titles"`
	Spark7dBytes []int64 `json:"spark_7d_bytes"` // exactly 7 daily totals, oldest first
}

// LibraryStat is the LIBRARY SIZE widget payload. UsedBytes sums
// job.output_bytes across done jobs (DiscEcho's own ripped data).
// TotalBytes and AvailableBytes are statfs of the configured library
// roots and are filled in by the API layer; the widget renders
// AvailableBytes as the "free" subtext.
type LibraryStat struct {
	UsedBytes      int64   `json:"used_bytes"`
	TotalBytes     int64   `json:"total_bytes"`
	AvailableBytes int64   `json:"available_bytes"`
	Spark30dUsed   []int64 `json:"spark_30d_used"` // cumulative at each day-end, oldest first
}

// Failures7dStat is the FAILURES (7D) widget payload.
type Failures7dStat struct {
	Value    int   `json:"value"`
	Previous int   `json:"previous"` // failures in days -14..-7
	Spark30d []int `json:"spark_30d"`
}

type Job struct {
	ID             string     `json:"id"`
	DiscID         string     `json:"disc_id"`
	DriveID        string     `json:"drive_id,omitempty"`
	ProfileID      string     `json:"profile_id"`
	Kind           JobKind    `json:"kind"`
	ParentJobID    string     `json:"parent_job_id,omitempty"` // set on transcode rows; FKs to the parent rip job
	SpoolPath      string     `json:"spool_path,omitempty"`    // set on rip rows during execution, copied onto transcode rows for handoff
	State          JobState   `json:"state"`
	ActiveStep     StepID     `json:"active_step,omitempty"`
	ActiveSubStep  string     `json:"active_substep,omitempty"`
	Progress       float64    `json:"progress"`
	Speed          string     `json:"speed,omitempty"`
	ETASeconds     int        `json:"eta_seconds,omitempty"`
	ElapsedSeconds int        `json:"elapsed_seconds,omitempty"`
	OutputBytes    int64      `json:"output_bytes"` // size of the encoded output file(s); LIBRARY SIZE widget sums these
	StartedAt      *time.Time `json:"started_at,omitempty"`
	FinishedAt     *time.Time `json:"finished_at,omitempty"`
	ErrorMessage   string     `json:"error_message,omitempty"`
	CreatedAt      time.Time  `json:"created_at"`
	Steps          []JobStep  `json:"steps,omitempty"`
}

// Profile is a row of the `profiles` table. Container/VideoCodec/
// QualityPreset/HDRPipeline/DrivePolicy are the typed fields that drive
// the mockup-shaped editor; Format and Preset stay for one release as a
// fallback so older API clients continue to work.
type Profile struct {
	ID                 string         `json:"id"`
	DiscType           DiscType       `json:"disc_type"`
	Name               string         `json:"name"`
	Engine             string         `json:"engine"`
	Format             string         `json:"format,omitempty"`
	Preset             string         `json:"preset,omitempty"`
	Container          string         `json:"container"`
	VideoCodec         string         `json:"video_codec"`
	QualityPreset      string         `json:"quality_preset"`
	HDRPipeline        string         `json:"hdr_pipeline"`
	DrivePolicy        string         `json:"drive_policy"`
	Options            map[string]any `json:"options"`
	OutputPathTemplate string         `json:"output_path_template"`
	Enabled            bool           `json:"enabled"`
	StepCount          int            `json:"step_count"`
	CreatedAt          time.Time      `json:"created_at"`
	UpdatedAt          time.Time      `json:"updated_at"`
}

// Notification is a row of the `notifications` table.
type Notification struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	URL       string    `json:"url"`
	Tags      string    `json:"tags"`     // comma-separated
	Triggers  string    `json:"triggers"` // comma-separated subset of done|failed|warn
	Enabled   bool      `json:"enabled"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// LogLine is a row of the `log_lines` table. Step names the pipeline
// step active when the line was emitted; empty string means the line
// pre-dates migration 007 or was emitted outside a step.
type LogLine struct {
	JobID   string    `json:"job_id"`
	T       time.Time `json:"t"`
	Step    StepID    `json:"step,omitempty"`
	Level   LogLevel  `json:"level"`
	Message string    `json:"message"`
}

// DiscHistoryRow is one row from /api/discs/history — a disc plus the
// summary metadata the UI needs to render the disc-as-unit history page
// without re-fetching per row.
type DiscHistoryRow struct {
	Disc                 Disc       `json:"disc"`
	LatestRipJobID       string     `json:"latest_rip_job_id"`
	LatestTranscodeJobID string     `json:"latest_transcode_job_id,omitempty"`
	FirstAttemptAt       time.Time  `json:"first_attempt_at"`
	CompletedAt          *time.Time `json:"completed_at,omitempty"`
	OutputBytes          int64      `json:"output_bytes,omitempty"`
	OutputPaths          []string   `json:"output_paths,omitempty"`
	AttemptSummary       string     `json:"attempt_summary,omitempty"`
}
