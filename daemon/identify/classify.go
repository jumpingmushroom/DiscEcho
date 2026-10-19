package identify

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os/exec"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/jumpingmushroom/DiscEcho/daemon/state"
)

// cdInfoRunner runs the cd-info binary and returns its combined output.
// Exposed for tests; real callers use defaultCDInfoRunner.
type cdInfoRunner func(ctx context.Context, bin, devPath string) ([]byte, error)

// cdInfoDiscModePrefix is the prefix the runner watches for to decide
// it has enough output to stop cd-info early. The classifier only needs
// the disc-mode line; everything after it (track listing, MCN, ISRC,
// CD-Text) is discarded by ClassifyFromCDInfo. We wait for the full
// line — prefix plus value plus newline — because cd-info on some drives
// flushes the label and the value (`CD-DA`, `Mode 2`, etc.) in separate
// writes, and killing in between leaves the parser without the value.
var cdInfoDiscModePrefix = []byte("Disc mode is listed as:")

// errCDInfoDiscNotReady is returned by defaultCDInfoRunner when cd-info
// completed a run but the disc wasn't ready: either the disc-mode line
// never landed, or it landed with a value matching an error string
// (e.g. `Error in getting information` on the ASUS SDRW-08D2S-U when
// the TOC read races the spin-up). The runCDInfo retry loop treats this
// as a transient failure and re-invokes cd-info on the existing
// spin-up backoff schedule. Without this, cd-info's exit code 0 on
// these aborted runs would short-circuit the retry loop and feed
// garbage to the parser.
var errCDInfoDiscNotReady = errors.New("cd-info: disc not ready (no valid disc-mode line)")

// cdInfoErrorMarkers lists strings that, when they appear as the
// disc-mode value in cd-info's output, indicate the run aborted before
// the drive could answer. They're treated as a retry trigger.
var cdInfoErrorMarkers = []string{
	"error in getting information",
	"unknown",
}

// defaultCDInfoRunner runs cd-info and kills it the moment the disc-mode
// line lands in stdout. Some drive+disc combinations hang cd-info for
// 60–90 s reading the optional Media Catalog Number that follows the
// track listing, even though the disc itself is fine — the kernel
// returns "ILLEGAL MODE FOR THIS TRACK" sense for the MCN probe and the
// drive retries internally. The classifier has everything it needs as
// soon as cd-info prints "Disc mode is listed as: …", so we don't wait
// for the rest of the run.
// perCallCDInfoTimeout caps each cd-info invocation so a single
// drive-hang doesn't eat the caller's whole deadline. The retry loop
// in runCDInfo moves on after backoff when this fires. 40s covers the
// ASUS SDRW-08D2S-U's ~21s cold-disc cd-info plus a margin; the
// watcher kills cd-info early in normal cases when the disc-mode line
// lands so this only matters when the disc actively hangs the drive.
const perCallCDInfoTimeout = 40 * time.Second

func defaultCDInfoRunner(ctx context.Context, bin, devPath string) ([]byte, error) {
	cctx, cancel := context.WithTimeout(ctx, perCallCDInfoTimeout)
	defer cancel()
	cmd := exec.CommandContext(cctx, bin, devPath) //nolint:gosec // bin path is configured by the operator.
	w := newCDInfoWatcher(cdInfoDiscModePrefix)
	cmd.Stdout = w
	cmd.Stderr = w
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		// cd-info exited on its own. Some drives report a clean exit
		// (status 0) even when the TOC read failed and the disc-mode
		// line came back as an error string; runCDInfo's retry loop
		// needs a non-nil error to trigger the spin-up backoff, so we
		// upgrade "exited clean but no usable disc-mode line" into
		// errCDInfoDiscNotReady.
		if err == nil && !w.Fired() {
			return w.Bytes(), errCDInfoDiscNotReady
		}
		return w.Bytes(), err
	case <-w.Found():
		_ = cmd.Process.Kill()
		<-done
		return w.Bytes(), nil
	case <-cctx.Done():
		_ = cmd.Process.Kill()
		<-done
		return w.Bytes(), cctx.Err()
	}
}

// cdInfoWatcher is a thread-safe io.Writer that closes a channel the
// first time a complete newline-terminated line starting with `prefix`
// (with a non-empty value after the prefix) lands in the accumulated
// buffer. Used by defaultCDInfoRunner to drop cd-info as soon as the
// disc-mode line is fully written — we only close `found` after the
// line's trailing `\n` so a partial flush like `Disc mode is listed as:`
// without its value (`CD-DA`, `Mode 2`, …) doesn't fire the kill.
type cdInfoWatcher struct {
	mu     sync.Mutex
	buf    bytes.Buffer
	line   bytes.Buffer // accumulates the current in-progress line
	prefix []byte
	found  chan struct{}
	once   sync.Once
}

func newCDInfoWatcher(prefix []byte) *cdInfoWatcher {
	return &cdInfoWatcher{prefix: prefix, found: make(chan struct{})}
}

func (w *cdInfoWatcher) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	n, err := w.buf.Write(p)
	if err != nil {
		return n, err
	}
	for _, b := range p {
		if b == '\n' {
			line := w.line.Bytes()
			if bytes.HasPrefix(line, w.prefix) {
				value := bytes.TrimSpace(line[len(w.prefix):])
				if len(value) > 0 && !looksLikeCDInfoError(value) {
					w.once.Do(func() { close(w.found) })
				}
			}
			w.line.Reset()
		} else {
			w.line.WriteByte(b)
		}
	}
	return n, nil
}

// Fired reports whether the disc-mode line has been observed (with a
// non-error value). Safe to call from any goroutine. Used by
// defaultCDInfoRunner to upgrade a clean-but-incomplete cd-info run
// into a retry-triggering error.
func (w *cdInfoWatcher) Fired() bool {
	select {
	case <-w.found:
		return true
	default:
		return false
	}
}

// looksLikeCDInfoError matches disc-mode values that cd-info writes
// when it couldn't read the TOC. Catches "Error in getting information"
// (the ASUS SDRW-08D2S-U spin-up race) and "Unknown" (a few other
// drives' transient state). Real disc modes — CD-DA, CD-ROM, CD-ROM XA,
// Mode 2, … — are short and never contain these strings.
func looksLikeCDInfoError(value []byte) bool {
	low := bytes.ToLower(value)
	for _, marker := range cdInfoErrorMarkers {
		if bytes.Contains(low, []byte(marker)) {
			return true
		}
	}
	return false
}

func (w *cdInfoWatcher) Bytes() []byte {
	w.mu.Lock()
	defer w.mu.Unlock()
	return append([]byte(nil), w.buf.Bytes()...)
}

func (w *cdInfoWatcher) Found() <-chan struct{} { return w.found }

// cdInfoBackoff is the wait between cd-info retries. Exposed for tests
// so the table-driven retry test can shrink it to a few microseconds
// without coupling to the production schedule. Total wall time across
// the schedule must outlast the cold-disc spin-up window of the
// slowest drive in the test fleet — the ASUS SDRW-08D2S-U slot-load
// takes ~21 s on a chilled disc before cd-info stops returning exit 1,
// and the older [500ms, 1s, 2s×5] schedule (11.5 s total) gave up
// roughly halfway through that window. The longer tail steps cost
// nothing on a fast drive (first cd-info succeeds and the retry loop
// exits) but rescue slow-spin-up discs that would otherwise flip the
// drive to `error` and require a manual eject + re-insert.
var cdInfoBackoff = []time.Duration{
	500 * time.Millisecond,
	1 * time.Second,
	2 * time.Second,
	2 * time.Second,
	3 * time.Second,
	3 * time.Second,
	4 * time.Second,
	5 * time.Second,
	5 * time.Second,
	5 * time.Second,
}

// ErrUnknownDiscType is returned when none of the probes recognise the
// disc. The orchestrator turns this into a job-state failure with a
// clear "unsupported disc" message.
var ErrUnknownDiscType = errors.New("identify: unknown disc type")

// Classifier probes a drive and returns its disc type.
type Classifier interface {
	Classify(ctx context.Context, devPath string) (state.DiscType, error)
}

// SaturnProber probes a CD device for Saturn IP.BIN at sector 0.
type SaturnProber interface {
	Probe(ctx context.Context, devPath string) (*SaturnInfo, error)
}

// CDGameProber detects CD-based consoles (Sega CD, 3DO, PC-FX, Jaguar, CD-i)
// by reading the data-track magic signature / ISO9660 PVD. Returns ("", false)
// when none match — the disc then falls through to DATA.
type CDGameProber interface {
	Probe(ctx context.Context, devPath string) (state.DiscType, bool)
}

// ClassifierConfig configures NewClassifier. FSProber, BDProber, and
// SystemCNFProber are optional dependencies — when nil, the classifier
// defaults to using NewFSProber / NewBDProber / NewSystemCNFProber with
// default binaries. SaturnProber and CDGameProber are optional; when nil
// those branches are skipped. Dreamcast and Xbox have no auto-detect and
// are reached via the manual disc-type override.
type ClassifierConfig struct {
	CDInfoBin       string          // default "cd-info"
	FSProber        FSProber        // default NewFSProber({}) — distinguishes DVD/BDMV/DATA
	BDProber        BDProber        // default NewBDProber({}) — distinguishes BDMV vs UHD
	SystemCNFProber SystemCNFProber // default NewSystemCNFProber("") — distinguishes PSX vs PS2
	SaturnProber    SaturnProber    // optional — detects Sega Saturn via IP.BIN
	CDGameProber    CDGameProber    // optional — detects CD consoles via data-track magic

	// CDInfoBackoff overrides the per-attempt wait schedule between
	// retries. nil → use the production schedule (~13 s total). A
	// non-nil empty slice disables retries entirely (useful in tests).
	CDInfoBackoff []time.Duration
}

// NewClassifier returns a Classifier that runs the multi-probe pipeline.
func NewClassifier(c ClassifierConfig) Classifier {
	if c.CDInfoBin == "" {
		c.CDInfoBin = "cd-info"
	}
	if c.FSProber == nil {
		c.FSProber = NewFSProber(FSProberConfig{})
	}
	if c.BDProber == nil {
		c.BDProber = NewBDProber(BDProberConfig{})
	}
	if c.SystemCNFProber == nil {
		c.SystemCNFProber = NewSystemCNFProber("")
	}
	backoff := cdInfoBackoff
	if c.CDInfoBackoff != nil {
		backoff = c.CDInfoBackoff
	}
	return &multiProbeClassifier{
		cdInfoBin: c.CDInfoBin,
		fs:        c.FSProber,
		bd:        c.BDProber,
		sysCNF:    c.SystemCNFProber,
		saturn:    c.SaturnProber,
		cdGame:    c.CDGameProber,
		runner:    defaultCDInfoRunner,
		backoff:   backoff,
	}
}

type multiProbeClassifier struct {
	cdInfoBin string
	fs        FSProber
	bd        BDProber
	sysCNF    SystemCNFProber
	saturn    SaturnProber
	cdGame    CDGameProber
	runner    cdInfoRunner
	backoff   []time.Duration
}

// Classify shells out to cd-info, with retry-with-backoff to absorb the
// 1–8 s spin-up window after a disc insertion. Without the retry, the
// first cd-info call lands 60–100 ms after the udev event and fails
// with "exit status 1" on most drives.
func (c *multiProbeClassifier) Classify(ctx context.Context, devPath string) (state.DiscType, error) {
	out, lastErr := c.runCDInfo(ctx, devPath)
	if lastErr != nil {
		return "", fmt.Errorf("cd-info: %w", lastErr)
	}
	base, err := ClassifyFromCDInfo(string(out))
	if err != nil {
		return "", err
	}
	fs := c.fs
	if fs != nil {
		// The ISO9660 listing can be momentarily empty in the disc
		// spin-up window even after cd-info already succeeds; retry it
		// on the same backoff schedule so the disc isn't silently
		// downgraded to DATA. See retryingFSProber.
		fs = &retryingFSProber{inner: c.fs, backoff: c.backoff}
	}
	sysCNF := c.sysCNF
	if sysCNF != nil {
		// isoinfo -x can exit 0 with empty stdout while the SYSTEM.CNF
		// data sector hasn't fully spun up — the directory entry is
		// already readable (the listing probe sees /SYSTEM.CNF) but the
		// file body comes back as 0 bytes. ParseSystemCNF then returns
		// nil and the classifier silently downgrades the disc to DATA.
		// Retry on the same spin-up schedule so a slow drive isn't
		// permanently mis-labelled. See retryingSystemCNFProber.
		sysCNF = &retryingSystemCNFProber{inner: c.sysCNF, backoff: c.backoff}
	}
	return RefineDiscType(ctx, base, fs, c.bd, sysCNF, c.saturn, c.cdGame, devPath), nil
}

func (c *multiProbeClassifier) runCDInfo(ctx context.Context, devPath string) ([]byte, error) {
	var lastErr error
	for attempt := 0; attempt <= len(c.backoff); attempt++ {
		out, err := c.runner(ctx, c.cdInfoBin, devPath)
		if err == nil {
			if attempt > 0 {
				slog.Info("cd-info succeeded after retry", "dev", devPath, "attempts", attempt+1)
			}
			return out, nil
		}
		lastErr = err
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if attempt == len(c.backoff) {
			break
		}
		select {
		case <-time.After(c.backoff[attempt]):
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	return nil, lastErr
}

// retryingFSProber wraps an FSProber with the same retry-with-backoff
// the cd-info probe uses. cd-info can report a disc ready a beat
// before isoinfo can list its ISO9660 filesystem — isoinfo then exits
// 0 with an empty listing, which would otherwise silently downgrade
// the disc to generic DATA (and from there it's invisible in the UI).
// Retrying while the listing stays empty absorbs that spin-up window.
// A genuinely blank disc exhausts the schedule and returns the empty
// listing, which RefineDiscType resolves to DATA — same as before.
type retryingFSProber struct {
	inner   FSProber
	backoff []time.Duration
}

func (r *retryingFSProber) List(ctx context.Context, devPath string) ([]string, error) {
	var (
		files   []string
		lastErr error
	)
	for attempt := 0; attempt <= len(r.backoff); attempt++ {
		files, lastErr = r.inner.List(ctx, devPath)
		if lastErr == nil && len(files) > 0 {
			if attempt > 0 {
				slog.Info("fs probe succeeded after retry", "dev", devPath, "attempts", attempt+1)
			}
			return files, nil
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if attempt == len(r.backoff) {
			break
		}
		select {
		case <-time.After(r.backoff[attempt]):
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	// Retries exhausted. A persistent error wins; otherwise return the
	// (empty) listing — a genuinely blank disc.
	if lastErr != nil {
		return nil, lastErr
	}
	return files, nil
}

// retryingSystemCNFProber wraps a SystemCNFProber with the same
// retry-with-backoff used by retryingFSProber. It treats a (nil, nil)
// return — isoinfo -x SYSTEM.CNF exiting 0 with empty content during
// the spin-up race window — as a transient and retries through the
// schedule until a parseable BOOT/BOOT2 line lands. A genuinely
// unparseable SYSTEM.CNF (no BOOT line ever) exhausts the schedule and
// returns nil, which RefineDiscType resolves to DATA — same as before.
// Errors short-circuit on the first attempt (consistent with
// retryingFSProber's err-then-retry behaviour) so an unreadable disc
// still surfaces via the existing "system.cnf probe failed" warning.
type retryingSystemCNFProber struct {
	inner   SystemCNFProber
	backoff []time.Duration
}

func (r *retryingSystemCNFProber) Probe(ctx context.Context, devPath string) (*SystemCNF, error) {
	var (
		info    *SystemCNF
		lastErr error
	)
	for attempt := 0; attempt <= len(r.backoff); attempt++ {
		info, lastErr = r.inner.Probe(ctx, devPath)
		if lastErr == nil && info != nil {
			if attempt > 0 {
				slog.Info("system.cnf probe succeeded after retry", "dev", devPath, "attempts", attempt+1)
			}
			return info, nil
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if attempt == len(r.backoff) {
			break
		}
		select {
		case <-time.After(r.backoff[attempt]):
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	if lastErr != nil {
		return nil, lastErr
	}
	return info, nil
}

// cdDATokenRE matches the bare CD-DA disc-mode token. Anchored with
// word boundaries so it does NOT match CD-DATA, the value cd-info
// prints for single-data-track CD-ROMs (e.g. Morrowind's "CD-DATA
// (Mode 1)") — without the boundary, a plain substring check sends
// those discs down the audio-CD pipeline and cdparanoia fails to
// read a TOC.
var cdDATokenRE = regexp.MustCompile(`(?i)\bcd-da\b`)

// ClassifyFromCDInfo parses cd-info stdout/stderr and returns the
// disc-mode-level type. Recognises CD-DA → AUDIO_CD; everything else
// falls through as DATA. The higher-level classifier (RefineDiscType)
// inspects the filesystem to upgrade DATA → DVD / BDMV / UHD.
func ClassifyFromCDInfo(s string) (state.DiscType, error) {
	if strings.TrimSpace(s) == "" {
		return "", fmt.Errorf("ClassifyFromCDInfo: empty input")
	}
	for _, line := range strings.Split(s, "\n") {
		l := strings.ToLower(line)
		if !strings.Contains(l, "disc mode") {
			continue
		}
		if cdDATokenRE.MatchString(l) {
			return state.DiscTypeAudioCD, nil
		}
	}
	return state.DiscTypeData, nil
}

// RefineDiscType upgrades a cd-info-level disc type using filesystem
// listing, bd_info (Blu-ray AACS2 detection), SYSTEM.CNF (PSX/PS2
// discrimination), and raw-sector probers for Saturn and CD-based
// consoles. AUDIO_CD short-circuits.
//
// Decision tree:
//   - AUDIO_CD → AUDIO_CD (passthrough)
//   - DATA + /VIDEO_TS → DVD
//   - DATA + /MPEGAV|/VCD (VCD) or /MPEG2|/SVCD (SVCD) → VCD
//   - DATA + /BDMV/index.bdmv:
//     bd_info AACS2 → UHD
//     else          → BDMV
//   - DATA + /SYSTEM.CNF:
//     SYSTEM.CNF readable + IsPS2 → PS2
//     SYSTEM.CNF readable + !IsPS2 → PSX
//     SYSTEM.CNF unreadable → DATA
//   - saturn probe ok (raw sector 0) → SAT
//   - cdGame probe ok (data-track magic) → SegaCD / 3DO / PC-FX / Jaguar / CD-i
//   - else → DATA
//
// Probes that error are logged and treated as a negative result.
func RefineDiscType(ctx context.Context, base state.DiscType, fs FSProber, bd BDProber, sysCNF SystemCNFProber, saturn SaturnProber, cdGame CDGameProber, devPath string) state.DiscType {
	if base == state.DiscTypeAudioCD {
		return state.DiscTypeAudioCD
	}
	if fs == nil {
		return base
	}
	files, err := fs.List(ctx, devPath)
	if err != nil {
		// No readable ISO9660 FS (3DO, some Saturn masters) is expected for
		// several consoles; the raw-sector probes below still apply.
		slog.Warn("classify: fs probe failed; trying raw-sector probes", "dev", devPath, "err", err)
		files = nil
	}
	if hasPath(files, "/VIDEO_TS") {
		return state.DiscTypeDVD
	}
	// Video CD / Super Video CD. VCD discs carry /MPEGAV (tracks) + /VCD
	// (INFO.VCD); SVCD carry /MPEG2 + /SVCD (INFO.SVD). Both fold into
	// DiscTypeVCD — vcdxrip extracts MPEG-1 or MPEG-2 transparently.
	if hasPath(files, "/MPEGAV") || hasPath(files, "/VCD") ||
		hasPath(files, "/MPEG2") || hasPath(files, "/SVCD") {
		return state.DiscTypeVCD
	}
	if hasPath(files, "/BDMV/index.bdmv") {
		if bd == nil {
			return state.DiscTypeBDMV
		}
		info, err := bd.Probe(ctx, devPath)
		if err != nil {
			slog.Warn("classify: bd_info failed; defaulting to BDMV", "dev", devPath, "err", err)
			return state.DiscTypeBDMV
		}
		if info != nil && info.HasAACS2 {
			return state.DiscTypeUHD
		}
		return state.DiscTypeBDMV
	}
	if hasPath(files, "/SYSTEM.CNF") {
		if sysCNF == nil {
			slog.Warn("classify: SYSTEM.CNF present but no prober; treating as DATA", "dev", devPath)
			return state.DiscTypeData
		}
		info, err := sysCNF.Probe(ctx, devPath)
		if err != nil {
			slog.Warn("classify: system.cnf probe failed; treating as DATA", "dev", devPath, "err", err)
			return state.DiscTypeData
		}
		if info == nil {
			// /SYSTEM.CNF was in the listing but the extracted body had
			// no parseable BOOT/BOOT2 line — leaves the disc on the
			// silent DATA fall-through. Log so the next time this fires
			// we can tell it apart from the "not recognised by any
			// probe" path without manual repro.
			slog.Info("classify: SYSTEM.CNF present but no BOOT line; treating as DATA", "dev", devPath)
			return state.DiscTypeData
		}
		slog.Info("classify: SYSTEM.CNF probe ok", "dev", devPath, "boot", info.BootCode, "ps2", info.IsPS2)
		if info.IsPS2 {
			return state.DiscTypePS2
		}
		return state.DiscTypePSX
	}
	// Saturn: probe raw sector 0 regardless of fs listing; Saturn discs
	// often have no ISO9660 filesystem so files may be empty.
	if saturn != nil {
		info, err := saturn.Probe(ctx, devPath)
		if err != nil {
			if !errors.Is(err, ErrNotSaturn) {
				slog.Warn("classify: saturn probe failed", "dev", devPath, "err", err)
			}
		} else if info != nil {
			return state.DiscTypeSAT
		}
	}
	// CD-game magic prober: covers Sega CD, 3DO, PC-FX, Jaguar CD, and CD-i
	// by reading the data-track magic signature / ISO9660 PVD. Runs after
	// Saturn so the dedicated prober takes precedence on discs where
	// signatures could overlap.
	if cdGame != nil {
		if dt, ok := cdGame.Probe(ctx, devPath); ok {
			slog.Info("classify: cd-game prober matched", "dev", devPath, "type", dt)
			return dt
		}
	}
	// Breadcrumb: nothing recognised the disc. fs_entries==0 points at a
	// still-spinning-up read (the retry should normally absorb that);
	// a non-zero count means a genuinely unsupported data disc.
	slog.Info("classify: disc not recognised by any probe; treating as DATA",
		"dev", devPath, "fs_entries", len(files))
	return state.DiscTypeData
}

func hasPath(haystack []string, needle string) bool {
	for _, h := range haystack {
		if h == needle {
			return true
		}
	}
	return false
}
