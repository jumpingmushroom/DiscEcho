package identify_test

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/jumpingmushroom/DiscEcho/daemon/identify"
	"github.com/jumpingmushroom/DiscEcho/daemon/state"
)

func TestClassify_AudioCDFromCDInfo(t *testing.T) {
	out, err := os.ReadFile("testdata/cdinfo-cdda.txt")
	if err != nil {
		t.Fatal(err)
	}
	got, err := identify.ClassifyFromCDInfo(string(out))
	if err != nil {
		t.Fatal(err)
	}
	if got != state.DiscTypeAudioCD {
		t.Errorf("want AUDIO_CD, got %s", got)
	}
}

func TestClassify_DataFromCDInfo(t *testing.T) {
	out, err := os.ReadFile("testdata/cdinfo-data.txt")
	if err != nil {
		t.Fatal(err)
	}
	got, err := identify.ClassifyFromCDInfo(string(out))
	if err != nil {
		t.Fatal(err)
	}
	// cd-info reports DATA for any non-CD-DA disc; the higher-level
	// classifier consults the filesystem to refine to DVD/BDMV/UHD.
	if got != state.DiscTypeData {
		t.Errorf("want DATA, got %s", got)
	}
}

// TestClassify_CDDATAModeIsData covers the substring-match trap where
// cd-info prints `Disc mode is listed as: CD-DATA (Mode 1)` for a
// single-data-track CD-ROM (Morrowind's PC release does this). A naive
// `strings.Contains(l, "cd-da")` on the lowercased line matches the
// CD-DATA token and sends the disc down the audio-CD pipeline where
// cdparanoia fails to read a TOC.
func TestClassify_CDDATAModeIsData(t *testing.T) {
	out, err := os.ReadFile("testdata/cdinfo-cddata.txt")
	if err != nil {
		t.Fatal(err)
	}
	got, err := identify.ClassifyFromCDInfo(string(out))
	if err != nil {
		t.Fatal(err)
	}
	if got != state.DiscTypeData {
		t.Errorf("want DATA for CD-DATA disc mode, got %s", got)
	}
}

func TestClassify_EmptyCDInfo(t *testing.T) {
	if _, err := identify.ClassifyFromCDInfo(""); err == nil {
		t.Errorf("want error on empty input")
	}
}

// fakeFSProber returns a fixed file list.
type fakeFSProber struct {
	files []string
	err   error
}

func (f *fakeFSProber) List(_ context.Context, _ string) ([]string, error) {
	return f.files, f.err
}

// fakeBDProber returns a fixed BDInfo.
type fakeBDProber struct {
	info *identify.BDInfo
	err  error
}

func (f *fakeBDProber) Probe(_ context.Context, _ string) (*identify.BDInfo, error) {
	return f.info, f.err
}

func TestRefineDiscType_DVD(t *testing.T) {
	got := identify.RefineDiscType(
		context.Background(),
		state.DiscTypeData,
		&fakeFSProber{files: []string{"/AUDIO_TS", "/VIDEO_TS", "/VIDEO_TS/VIDEO_TS.IFO"}},
		&fakeBDProber{},
		nil, // SystemCNFProber not needed for this case
		nil, nil,
		"/dev/sr0",
	)
	if got != state.DiscTypeDVD {
		t.Errorf("want DVD, got %s", got)
	}
}

func TestRefineDiscType_VCD(t *testing.T) {
	got := identify.RefineDiscType(
		context.Background(),
		state.DiscTypeData,
		&fakeFSProber{files: []string{"/MPEGAV", "/MPEGAV/AVSEQ01.DAT", "/VCD", "/VCD/INFO.VCD"}},
		&fakeBDProber{},
		nil, nil, nil,
		"/dev/sr0",
	)
	if got != state.DiscTypeVCD {
		t.Errorf("want VCD, got %s", got)
	}
}

func TestRefineDiscType_SVCDFoldsIntoVCD(t *testing.T) {
	got := identify.RefineDiscType(
		context.Background(),
		state.DiscTypeData,
		&fakeFSProber{files: []string{"/MPEG2", "/MPEG2/AVSEQ01.MPG", "/SVCD", "/SVCD/INFO.SVD"}},
		&fakeBDProber{},
		nil, nil, nil,
		"/dev/sr0",
	)
	if got != state.DiscTypeVCD {
		t.Errorf("want VCD (SVCD folded), got %s", got)
	}
}

func TestRefineDiscType_BDMV(t *testing.T) {
	got := identify.RefineDiscType(
		context.Background(),
		state.DiscTypeData,
		&fakeFSProber{files: []string{"/BDMV", "/BDMV/index.bdmv", "/CERTIFICATE"}},
		&fakeBDProber{info: &identify.BDInfo{AACSEncrypted: true, HasAACS2: false}},
		nil, // SystemCNFProber not needed for this case
		nil, nil,
		"/dev/sr0",
	)
	if got != state.DiscTypeBDMV {
		t.Errorf("want BDMV, got %s", got)
	}
}

func TestRefineDiscType_UHD(t *testing.T) {
	got := identify.RefineDiscType(
		context.Background(),
		state.DiscTypeData,
		&fakeFSProber{files: []string{"/BDMV", "/BDMV/index.bdmv", "/AACS"}},
		&fakeBDProber{info: &identify.BDInfo{AACSEncrypted: true, HasAACS2: true}},
		nil, // SystemCNFProber not needed for this case
		nil, nil,
		"/dev/sr0",
	)
	if got != state.DiscTypeUHD {
		t.Errorf("want UHD, got %s", got)
	}
}

func TestRefineDiscType_BDMVWhenBDInfoFails(t *testing.T) {
	got := identify.RefineDiscType(
		context.Background(),
		state.DiscTypeData,
		&fakeFSProber{files: []string{"/BDMV/index.bdmv"}},
		&fakeBDProber{err: errors.New("bd_info crashed")},
		nil, // SystemCNFProber not needed for this case
		nil, nil,
		"/dev/sr0",
	)
	// Conservative: when bd_info is unavailable, default to BDMV. The
	// UHD handler's key-file precheck is the authoritative gate.
	if got != state.DiscTypeBDMV {
		t.Errorf("want BDMV (bd_info failure default), got %s", got)
	}
}

func TestRefineDiscType_DataWhenNoVideoMarkers(t *testing.T) {
	got := identify.RefineDiscType(
		context.Background(),
		state.DiscTypeData,
		&fakeFSProber{files: []string{"/README.TXT", "/ARCHIVE/PHOTO_001.JPG"}},
		&fakeBDProber{},
		nil, // SystemCNFProber not needed for this case
		nil, nil,
		"/dev/sr0",
	)
	if got != state.DiscTypeData {
		t.Errorf("want DATA, got %s", got)
	}
}

func TestRefineDiscType_PreservesAudioCD(t *testing.T) {
	// Audio CDs short-circuit before the fs probe; RefineDiscType
	// passes them through unchanged.
	got := identify.RefineDiscType(
		context.Background(),
		state.DiscTypeAudioCD,
		nil,
		nil,
		nil, // SystemCNFProber not needed for this case
		nil, nil,
		"/dev/sr0",
	)
	if got != state.DiscTypeAudioCD {
		t.Errorf("want AUDIO_CD, got %s", got)
	}
}

// fakeSystemCNFProber returns a fixed SystemCNF (or nil with err).
type fakeSystemCNFProber struct {
	info *identify.SystemCNF
	err  error
}

func (f *fakeSystemCNFProber) Probe(_ context.Context, _ string) (*identify.SystemCNF, error) {
	return f.info, f.err
}

func TestRefineDiscType_PSX(t *testing.T) {
	got := identify.RefineDiscType(
		context.Background(),
		state.DiscTypeData,
		&fakeFSProber{files: []string{"/SYSTEM.CNF"}},
		&fakeBDProber{},
		&fakeSystemCNFProber{info: &identify.SystemCNF{BootCode: "SCUS_004.34", IsPS2: false}},
		nil, nil,
		"/dev/sr0",
	)
	if got != state.DiscTypePSX {
		t.Errorf("want PSX, got %s", got)
	}
}

func TestRefineDiscType_PS2(t *testing.T) {
	got := identify.RefineDiscType(
		context.Background(),
		state.DiscTypeData,
		&fakeFSProber{files: []string{"/SYSTEM.CNF"}},
		&fakeBDProber{},
		&fakeSystemCNFProber{info: &identify.SystemCNF{BootCode: "SCES_500.51", IsPS2: true}},
		nil, nil,
		"/dev/sr0",
	)
	if got != state.DiscTypePS2 {
		t.Errorf("want PS2, got %s", got)
	}
}

func TestRefineDiscType_DataWhenSystemCNFUnreadable(t *testing.T) {
	got := identify.RefineDiscType(
		context.Background(),
		state.DiscTypeData,
		&fakeFSProber{files: []string{"/SYSTEM.CNF"}},
		&fakeBDProber{},
		&fakeSystemCNFProber{err: errors.New("isoinfo crashed")},
		nil, nil,
		"/dev/sr0",
	)
	if got != state.DiscTypeData {
		t.Errorf("want DATA (system.cnf unreadable fallback), got %s", got)
	}
}

type fakeSaturnProber struct {
	info *identify.SaturnInfo
	err  error
}

func (f *fakeSaturnProber) Probe(_ context.Context, _ string) (*identify.SaturnInfo, error) {
	return f.info, f.err
}

func TestRefineDiscType_Saturn(t *testing.T) {
	got := identify.RefineDiscType(
		context.Background(),
		state.DiscTypeData,
		&fakeFSProber{files: []string{}},
		&fakeBDProber{},
		nil,
		&fakeSaturnProber{info: &identify.SaturnInfo{ProductNumber: "MK-81088"}},
		nil,
		"/dev/sr0",
	)
	if got != state.DiscTypeSAT {
		t.Fatalf("got %q, want SAT", got)
	}
}

// TestRefineDiscType_FSErrorStillRunsRawProbes covers discs with no ISO9660
// filesystem (isoinfo fails): the raw-sector probes must still run.
func TestRefineDiscType_FSErrorStillRunsRawProbes(t *testing.T) {
	got := identify.RefineDiscType(
		context.Background(),
		state.DiscTypeData,
		&fakeFSProber{err: errors.New("isoinfo: no ISO9660 volume")},
		&fakeBDProber{},
		nil,
		&fakeSaturnProber{err: identify.ErrNotSaturn},
		&fakeCDGameProber{dt: state.DiscType3DO, ok: true},
		"/dev/sr0",
	)
	if got != state.DiscType3DO {
		t.Fatalf("got %q, want 3DO", got)
	}
}

func TestRefineDiscType_DataFallback(t *testing.T) {
	got := identify.RefineDiscType(
		context.Background(),
		state.DiscTypeData,
		&fakeFSProber{files: []string{"/random.txt"}},
		&fakeBDProber{},
		nil,
		&fakeSaturnProber{err: identify.ErrNotSaturn},
		nil,
		"/dev/sr0",
	)
	if got != state.DiscTypeData {
		t.Fatalf("got %q, want DATA", got)
	}
}

func TestRefineDiscType_ProbeErrorsFallthrough(t *testing.T) {
	got := identify.RefineDiscType(
		context.Background(),
		state.DiscTypeData,
		&fakeFSProber{files: []string{}},
		&fakeBDProber{},
		nil,
		&fakeSaturnProber{err: errors.New("io")},
		nil,
		"/dev/sr0",
	)
	if got != state.DiscTypeData {
		t.Fatalf("got %q, want DATA on probe-error", got)
	}
}

type fakeCDGameProber struct {
	dt state.DiscType
	ok bool
}

func (f *fakeCDGameProber) Probe(_ context.Context, _ string) (state.DiscType, bool) {
	return f.dt, f.ok
}

// TestRefineDiscType_CDGame_Match verifies that when all earlier probers miss
// and the CD-game prober matches, the matched disc type is returned.
func TestRefineDiscType_CDGame_Match(t *testing.T) {
	got := identify.RefineDiscType(
		context.Background(),
		state.DiscTypeData,
		&fakeFSProber{files: []string{}},
		&fakeBDProber{},
		nil,
		&fakeSaturnProber{err: identify.ErrNotSaturn},
		&fakeCDGameProber{dt: state.DiscTypeSegaCD, ok: true},
		"/dev/sr0",
	)
	if got != state.DiscTypeSegaCD {
		t.Fatalf("got %q, want SEGA_CD", got)
	}
}

// TestRefineDiscType_CDGame_Miss verifies that when the CD-game prober returns
// (_, false) the result is DATA (fall-through preserved).
func TestRefineDiscType_CDGame_Miss(t *testing.T) {
	got := identify.RefineDiscType(
		context.Background(),
		state.DiscTypeData,
		&fakeFSProber{files: []string{}},
		&fakeBDProber{},
		nil,
		&fakeSaturnProber{err: identify.ErrNotSaturn},
		&fakeCDGameProber{dt: "", ok: false},
		"/dev/sr0",
	)
	if got != state.DiscTypeData {
		t.Fatalf("got %q, want DATA", got)
	}
}

// TestRefineDiscType_CDGame_EarlierProberWins verifies that when an earlier
// prober matches (Saturn), the CD-game prober is not consulted and does not
// override the result.
func TestRefineDiscType_CDGame_EarlierProberWins(t *testing.T) {
	// fakeCDGameProber would return SegaCD — but Saturn fires first.
	got := identify.RefineDiscType(
		context.Background(),
		state.DiscTypeData,
		&fakeFSProber{files: []string{}},
		&fakeBDProber{},
		nil,
		&fakeSaturnProber{info: &identify.SaturnInfo{ProductNumber: "MK-81088"}},
		&fakeCDGameProber{dt: state.DiscTypeSegaCD, ok: true},
		"/dev/sr0",
	)
	if got != state.DiscTypeSAT {
		t.Fatalf("got %q, want SAT (saturn probe wins before cd-game prober)", got)
	}
}

func TestClassifier_Interface(t *testing.T) {
	c := identify.NewClassifier(identify.ClassifierConfig{
		CDInfoBackoff: []time.Duration{}, // disable retries to keep test fast
	})
	if c == nil {
		t.Fatal("nil classifier")
	}
	_, _ = c.Classify(context.Background(), "/dev/null")

	_, err := identify.NewClassifier(identify.ClassifierConfig{
		CDInfoBin:     "/usr/bin/false",
		CDInfoBackoff: []time.Duration{},
	}).Classify(context.Background(), "/dev/null")
	if err == nil {
		t.Errorf("want error from /usr/bin/false")
	}
	if errors.Is(err, identify.ErrUnknownDiscType) {
		t.Errorf("classifier should not treat exec failure as unknown type")
	}
}
