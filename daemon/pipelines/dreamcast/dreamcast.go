// Package dreamcast implements pipelines.Handler for Sega Dreamcast GD-ROM discs.
//
// Pipeline shape (7 active steps; transcode skipped):
//
//	detect → identify → rip (redumper cd) → compress (chdman) → move → notify → eject
//
// Identify is type-only: the GD-ROM high-density area is inaccessible without
// a partial redumper run, so we return a placeholder disc and ErrNoCandidates.
// The new-disc sheet shows a generic placeholder; auto-confirm proceeds.
//
// Post-rip: after redumper produces the GDI + tracks, we hash the first .bin
// track (the same artifact Redump keys its MD5 against) and call
// RedumpDB.LookupByMD5. On hit, disc.Title / disc.Region / MetadataProvider /
// MetadataID are updated before the output path template is rendered, so the
// final file lands at the correct library path.
package dreamcast

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"

	"github.com/jumpingmushroom/DiscEcho/daemon/identify"
	"github.com/jumpingmushroom/DiscEcho/daemon/pipelines"
	"github.com/jumpingmushroom/DiscEcho/daemon/state"
	"github.com/jumpingmushroom/DiscEcho/daemon/tools"
)

// RedumperRipper is the slice of *tools.Redumper used at rip-time.
type RedumperRipper interface {
	Rip(ctx context.Context, devPath, outDir, name, mode string, sink tools.Sink) error
}

// CHDManCompressor is the slice of *tools.CHDMan used at compress-time.
type CHDManCompressor interface {
	CreateCHD(ctx context.Context, input, output string, sink tools.Sink) error
}

// Deps bundles the handler's dependencies.
type Deps struct {
	Redumper       RedumperRipper
	CHDMan         CHDManCompressor
	IPBin          identify.DCIPBinReader
	RedumpDB       *identify.RedumpDB
	BootCodeIndex  *identify.BootCodeIndex
	Tools          *tools.Registry // looked up: apprise, eject
	LibraryRoot    string
	WorkRoot       string
	LibraryProbe   func(string) error
	URLsForTrigger func(ctx context.Context, trigger string) []string
	// ShouldEject gates the rip-end eject step; nil = always eject.
	ShouldEject func(ctx context.Context) bool
	// DiscStore persists a post-rip identify hit to the disc row. Optional.
	DiscStore pipelines.DiscIdentityStore
}

// Handler implements pipelines.Handler for Sega Dreamcast.
type Handler struct{ deps Deps }

// New returns a Handler with the given dependencies.
func New(d Deps) *Handler {
	if d.LibraryProbe == nil {
		d.LibraryProbe = pipelines.ProbeWritable
	}
	return &Handler{deps: d}
}

func (h *Handler) DiscType() state.DiscType { return state.DiscTypeDC }

// Identify reads the IP.BIN header from LBA 45000 and performs a two-tier
// lookup: Redump dat first (confidence 100), then BootCodeIndex (confidence 90).
// If neither matches, the raw software name from IP.BIN is used as a best-effort
// title so the awaiting-decision card shows something useful. Returns
// ErrNoCandidates when no lookup yields a result (or when IPBin is not
// configured).
func (h *Handler) Identify(ctx context.Context, drv *state.Drive) (*state.Disc, []state.Candidate, error) {
	disc := &state.Disc{Type: state.DiscTypeDC, DriveID: drv.ID}
	if h.deps.IPBin == nil {
		slog.Warn("dc: IP.BIN reader not configured", "dev", drv.DevPath)
		return disc, nil, pipelines.ErrNoCandidates
	}
	info, err := h.deps.IPBin.Read(ctx, drv.DevPath)
	if err != nil {
		slog.Warn("dc: IP.BIN read failed", "dev", drv.DevPath, "err", err)
		return disc, nil, pipelines.ErrNoCandidates
	}
	code := strings.ToUpper(strings.TrimSpace(info.ProductNumber))
	if code == "" {
		return disc, nil, pipelines.ErrNoCandidates
	}

	// Tier 1: Redump dat.
	if h.deps.RedumpDB != nil {
		if entry := h.deps.RedumpDB.LookupByBootCode(code); entry != nil {
			disc.Title = entry.Title
			disc.Year = entry.Year
			disc.MetadataProvider = "Redump"
			disc.MetadataID = entry.BootCode
			disc.Candidates = []state.Candidate{{
				Source: "Redump", Title: entry.Title, Year: entry.Year,
				Region: entry.Region, Confidence: 100,
			}}
			return disc, disc.Candidates, nil
		}
	}

	// Tier 2: BootCodeIndex (Libretro Sega - Dreamcast).
	if h.deps.BootCodeIndex != nil {
		if entry := h.deps.BootCodeIndex.Lookup(state.DiscTypeDC, code); entry != nil {
			region := entry.Region
			if region == "" {
				region = identify.InferRegion(code)
			}
			disc.Title = entry.Title
			disc.Year = entry.Year
			disc.MetadataProvider = h.deps.BootCodeIndex.Source(state.DiscTypeDC)
			disc.MetadataID = code
			disc.Candidates = []state.Candidate{{
				Source: disc.MetadataProvider, Title: entry.Title, Year: entry.Year,
				Region: region, Confidence: 90,
			}}
			return disc, disc.Candidates, nil
		}
	}

	// Last resort: use the software name from IP.BIN as a no-confidence title
	// so the user sees what the disc thinks it is on the awaiting-decision card.
	if info.SoftwareName != "" {
		disc.Title = info.SoftwareName // raw uppercase as on disc
	}
	slog.Info("dc: no Redump or BootCodeIndex match", "dev", drv.DevPath, "product", code)
	return disc, nil, pipelines.ErrNoCandidates
}

// Plan returns the 7-active-step plan; transcode is skipped. Used by
// the monolithic Run fallback.
func (h *Handler) Plan(_ *state.Disc, _ *state.Profile) []pipelines.StepPlan {
	skipped := map[state.StepID]bool{state.StepTranscode: true}
	out := make([]pipelines.StepPlan, 0, len(state.CanonicalSteps()))
	for _, sid := range state.CanonicalSteps() {
		out = append(out, pipelines.StepPlan{ID: sid, Skip: skipped[sid]})
	}
	return out
}

// PlanRip — rip-half: detect, identify, rip, eject. Transcode-half marked Skip.
func (h *Handler) PlanRip(_ *state.Disc, _ *state.Profile) []pipelines.StepPlan {
	transcodeHalf := map[state.StepID]bool{
		state.StepTranscode: true,
		state.StepCompress:  true,
		state.StepMove:      true,
		state.StepNotify:    true,
	}
	out := make([]pipelines.StepPlan, 0, 8)
	for _, sid := range state.CanonicalSteps() {
		out = append(out, pipelines.StepPlan{ID: sid, Skip: transcodeHalf[sid]})
	}
	return out
}

// PlanTranscode — transcode-half: DC skips transcode, runs compress
// (post-rip MD5 identify + chdman), move, notify.
func (h *Handler) PlanTranscode(_ *state.Disc, _ *state.Profile) []pipelines.StepPlan {
	out := make([]pipelines.StepPlan, 0, 4)
	for _, sid := range state.CanonicalTranscodeSteps() {
		out = append(out, pipelines.StepPlan{ID: sid, Skip: sid == state.StepTranscode})
	}
	return out
}

const spoolName = "rip"

// Run is the monolithic fallback path.
func (h *Handler) Run(ctx context.Context, drv *state.Drive, disc *state.Disc, prof *state.Profile, sink pipelines.EventSink) error {
	tmpdir, err := h.createWorkDir(disc.ID)
	if err != nil {
		sink.OnStepStart(state.StepRip)
		sink.OnStepFailed(state.StepRip, err)
		return err
	}
	defer func() { _ = os.RemoveAll(tmpdir) }()
	result, err := h.RunRip(ctx, drv, disc, prof, tmpdir, sink)
	if err != nil {
		return err
	}
	return h.RunTranscode(ctx, result, disc, prof, sink)
}

// RunRip executes the drive-bound half: detect, identify, redumper cd
// (handles GD-ROM layout) → spoolDir/rip/rip.gdi + tracks, eject.
func (h *Handler) RunRip(ctx context.Context, drv *state.Drive, disc *state.Disc, prof *state.Profile, spoolDir string, sink pipelines.EventSink) (pipelines.RipResult, error) {
	sink.OnStepStart(state.StepDetect)
	sink.OnStepDone(state.StepDetect, nil)
	sink.OnStepStart(state.StepIdentify)
	sink.OnStepDone(state.StepIdentify, nil)

	sink.OnStepStart(state.StepRip)
	if err := h.deps.LibraryProbe(h.deps.LibraryRoot); err != nil {
		sink.OnStepFailed(state.StepRip, err)
		return pipelines.RipResult{}, fmt.Errorf("library probe: %w", err)
	}
	if h.deps.Redumper == nil || h.deps.CHDMan == nil {
		err := errors.New("dreamcast: redumper or chdman not configured")
		sink.OnStepFailed(state.StepRip, err)
		return pipelines.RipResult{}, err
	}
	ripDir := filepath.Join(spoolDir, "rip")
	if err := os.MkdirAll(ripDir, 0o755); err != nil {
		sink.OnStepFailed(state.StepRip, err)
		return pipelines.RipResult{}, fmt.Errorf("mkdir rip: %w", err)
	}
	if err := h.deps.Redumper.Rip(ctx, drv.DevPath, ripDir, spoolName, "cd", pipelines.NewStepSink(sink, state.StepRip)); err != nil {
		sink.OnStepFailed(state.StepRip, err)
		return pipelines.RipResult{}, fmt.Errorf("redumper: %w", err)
	}
	gdiPath := filepath.Join(ripDir, spoolName+".gdi")
	sink.OnStepDone(state.StepRip, map[string]any{"file": gdiPath})

	pipelines.RunEjectStep(ctx, sink, pipelines.EjectDeps{
		Tools:       h.deps.Tools,
		ShouldEject: h.deps.ShouldEject,
	}, drv)

	return pipelines.RipResult{SpoolPath: spoolDir}, nil
}

// RunTranscode executes the compute-bound half: post-rip MD5
// identification (mutates disc in place if Redump matches), chdman
// compress, move (uses the mutated disc title/region), notify.
func (h *Handler) RunTranscode(ctx context.Context, result pipelines.RipResult, disc *state.Disc, prof *state.Profile, sink pipelines.EventSink) error {
	ripDir := filepath.Join(result.SpoolPath, "rip")
	gdiPath := filepath.Join(ripDir, spoolName+".gdi")
	// First .bin track (Redump MD5 reference): redumper zero-pads to two
	// digits starting at 01.
	track01Path := filepath.Join(ripDir, spoolName+"01.bin")

	sink.OnStepStart(state.StepCompress)
	if h.tryMD5Identify(track01Path, disc) {
		pipelines.PersistDiscIdentity(ctx, h.deps.DiscStore, disc)
	}

	chdPath := filepath.Join(result.SpoolPath, spoolName+".chd")
	if err := h.deps.CHDMan.CreateCHD(ctx, gdiPath, chdPath, pipelines.NewStepSink(sink, state.StepCompress)); err != nil {
		sink.OnStepFailed(state.StepCompress, err)
		return fmt.Errorf("chdman: %w", err)
	}
	sink.OnStepDone(state.StepCompress, map[string]any{"file": chdPath})

	sink.OnStepStart(state.StepMove)
	region := ""
	if len(disc.Candidates) > 0 {
		region = disc.Candidates[0].Region
	}
	rel, err := pipelines.RenderOutputPath(prof.OutputPathTemplate, pipelines.OutputFields{
		Title:  pipelines.OutputTitle(disc),
		Year:   disc.Year,
		Region: region,
	})
	if err != nil {
		sink.OnStepFailed(state.StepMove, err)
		return err
	}
	dst := filepath.Join(h.deps.LibraryRoot, rel)
	if err := pipelines.AtomicMove(chdPath, dst); err != nil {
		sink.OnStepFailed(state.StepMove, err)
		return err
	}
	sink.OnStepDone(state.StepMove, map[string]any{"path": dst})

	pipelines.RunNotifyStep(ctx, sink)
	return nil
}

// tryMD5Identify hashes track01Path and looks it up in RedumpDB. On hit it
// mutates disc in place so the output template is rendered with the correct
// title and region, and reports true. On miss it logs a warning and leaves
// disc unchanged.
func (h *Handler) tryMD5Identify(track01Path string, disc *state.Disc) bool {
	if h.deps.RedumpDB == nil {
		slog.Warn("dreamcast: no RedumpDB; skipping post-rip identification")
		return false
	}
	got, err := pipelines.MD5File(track01Path)
	if err != nil {
		slog.Warn("dreamcast: md5 hash failed", "err", err)
		return false
	}
	entry := h.deps.RedumpDB.LookupByMD5(got)
	if entry == nil {
		slog.Warn("dreamcast: no Redump match for disc", "md5", got)
		return false
	}
	slog.Info("dreamcast: matched", "title", entry.Title, "md5", got)
	disc.Title = entry.Title
	disc.Year = entry.Year
	disc.MetadataProvider = "Redump"
	// Public dats carry no boot codes; keep the IP.BIN product code rather
	// than blank it.
	if entry.BootCode != "" {
		disc.MetadataID = entry.BootCode
	}
	// Append a Candidate so region is available to the output template
	// renderer, matching the same pattern Saturn uses at identify-time.
	disc.Candidates = []state.Candidate{{
		Source:     "Redump",
		Title:      entry.Title,
		Year:       entry.Year,
		Region:     entry.Region,
		Confidence: 100,
	}}
	return true
}

func (h *Handler) createWorkDir(discID string) (string, error) {
	return pipelines.CreateWorkDir(h.deps.WorkRoot, "dc", discID)
}
