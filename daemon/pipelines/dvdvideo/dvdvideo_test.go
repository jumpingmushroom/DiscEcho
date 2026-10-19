package dvdvideo_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/jumpingmushroom/DiscEcho/daemon/identify"
	"github.com/jumpingmushroom/DiscEcho/daemon/pipelines"
	"github.com/jumpingmushroom/DiscEcho/daemon/pipelines/dvdvideo"
	"github.com/jumpingmushroom/DiscEcho/daemon/pipelines/testutil"
	"github.com/jumpingmushroom/DiscEcho/daemon/state"
	"github.com/jumpingmushroom/DiscEcho/daemon/tools"
)

func TestIsMovieProfile_SelectionMode(t *testing.T) {
	cases := []struct {
		name     string
		profile  *state.Profile
		wantMain bool
	}{
		{
			name: "explicit main_feature wins regardless of format",
			profile: &state.Profile{
				Format:  "MKV",
				Options: map[string]any{"dvd_selection_mode": "main_feature"},
			},
			wantMain: true,
		},
		{
			name: "explicit per_title wins regardless of format",
			profile: &state.Profile{
				Format:  "MP4",
				Options: map[string]any{"dvd_selection_mode": "per_title"},
			},
			wantMain: false,
		},
		{
			name:     "legacy fallback: MP4 format with no option → main_feature",
			profile:  &state.Profile{Format: "MP4", Options: map[string]any{}},
			wantMain: true,
		},
		{
			name:     "legacy fallback: MKV format with no option → per_title",
			profile:  &state.Profile{Format: "MKV", Options: map[string]any{}},
			wantMain: false,
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := dvdvideo.IsMovieProfile(c.profile); got != c.wantMain {
				t.Errorf("IsMovieProfile = %v, want %v", got, c.wantMain)
			}
		})
	}
}

type fakeProber struct {
	info *identify.DVDInfo
	err  error
}

func (f *fakeProber) Probe(_ context.Context, _ string) (*identify.DVDInfo, error) {
	return f.info, f.err
}

type fakeTMDB struct {
	cands []state.Candidate
	err   error
}

func (f *fakeTMDB) SearchMovie(_ context.Context, _ string) ([]state.Candidate, error) {
	return f.cands, f.err
}
func (f *fakeTMDB) SearchTV(_ context.Context, _ string) ([]state.Candidate, error) {
	return nil, nil
}
func (f *fakeTMDB) SearchBoth(_ context.Context, _ string) ([]state.Candidate, error) {
	return f.cands, f.err
}
func (f *fakeTMDB) MovieRuntime(_ context.Context, _ int) (int, error) { return 0, nil }
func (f *fakeTMDB) SeasonEpisodes(_ context.Context, _, _ int) ([]identify.EpisodeInfo, error) {
	return nil, nil
}
func (f *fakeTMDB) MovieDetails(_ context.Context, _ int) (identify.DiscMetadata, error) {
	return identify.DiscMetadata{}, nil
}
func (f *fakeTMDB) TVDetails(_ context.Context, _ int) (identify.DiscMetadata, error) {
	return identify.DiscMetadata{}, nil
}
func (f *fakeTMDB) Reconfigure(_ identify.TMDBConfig) {}

// fakeHandBrake satisfies tools.Tool for the transcode step AND
// dvdvideo.HandBrakeScanner for the post-rip title enumeration.
// On Run: writes a fake output file at args' --output path so the
// move step has something to relocate.
type fakeHandBrake struct {
	scanTitles []tools.HandBrakeTitle
	scanErr    error
	encodeErr  error
	calls      []encodeCall
}

type encodeCall struct {
	args    []string
	workdir string
}

func (f *fakeHandBrake) Name() string { return "handbrake" }
func (f *fakeHandBrake) Run(_ context.Context, args []string, _ map[string]string,
	workdir string, _ tools.Sink) error {
	f.calls = append(f.calls, encodeCall{args: args, workdir: workdir})
	if f.encodeErr != nil {
		return f.encodeErr
	}
	for i, a := range args {
		if a == "--output" && i+1 < len(args) {
			_ = os.WriteFile(args[i+1], []byte("fake"), 0o644)
		}
	}
	return nil
}

func (f *fakeHandBrake) Scan(_ context.Context, _ string) ([]tools.HandBrakeTitle, error) {
	return f.scanTitles, f.scanErr
}

// fakeDVDBackup satisfies dvdvideo.DVDMirror. On Mirror it creates an
// `<outDir>/<label>/VIDEO_TS/` stub so the transcode step's input path
// exists; the path it returns is the parent that HandBrake reads.
type fakeDVDBackup struct {
	label string
	err   error
	calls []string
}

func (f *fakeDVDBackup) Mirror(_ context.Context, _ string, outDir string, _ tools.Sink) (string, error) {
	f.calls = append(f.calls, outDir)
	if f.err != nil {
		return "", f.err
	}
	label := f.label
	if label == "" {
		label = "DISC_LABEL"
	}
	dst := filepath.Join(outDir, label, "VIDEO_TS")
	if err := os.MkdirAll(dst, 0o755); err != nil {
		return "", err
	}
	// Touch one VOB so the dir feels real to anything that pokes it.
	_ = os.WriteFile(filepath.Join(dst, "VTS_01_1.VOB"), []byte("stub"), 0o644)
	return filepath.Join(outDir, label), nil
}

func TestDVD_DiscType(t *testing.T) {
	h := dvdvideo.New(dvdvideo.Deps{Tools: tools.NewRegistry()})
	if h.DiscType() != state.DiscTypeDVD {
		t.Errorf("got %s", h.DiscType())
	}
}

func TestDVD_Identify_GoodLabel(t *testing.T) {
	h := dvdvideo.New(dvdvideo.Deps{
		Prober: &fakeProber{info: &identify.DVDInfo{VolumeLabel: "BLADE_RUNNER_2049"}},
		TMDB: &fakeTMDB{cands: []state.Candidate{
			{Source: "TMDB", Title: "Blade Runner 2049", Year: 2017, Confidence: 80, TMDBID: 1, MediaType: "movie"},
		}},
		Tools: tools.NewRegistry(),
	})

	disc, cands, err := h.Identify(context.Background(), &state.Drive{DevPath: "/dev/sr0"})
	if err != nil {
		t.Fatal(err)
	}
	if disc.Type != state.DiscTypeDVD {
		t.Errorf("type: %s", disc.Type)
	}
	if disc.Title != "Blade Runner 2049" || disc.Year != 2017 {
		t.Errorf("disc: %+v", disc)
	}
	if disc.MetadataProvider != "TMDB" || disc.MetadataID != "1" {
		t.Errorf("metadata: %s/%s", disc.MetadataProvider, disc.MetadataID)
	}
	if len(cands) != 1 || cands[0].MediaType != "movie" {
		t.Errorf("cands: %+v", cands)
	}
}

func TestDVD_Identify_GarbageLabel(t *testing.T) {
	h := dvdvideo.New(dvdvideo.Deps{
		Prober: &fakeProber{info: &identify.DVDInfo{VolumeLabel: "DVD_VIDEO"}},
		TMDB:   &fakeTMDB{},
		Tools:  tools.NewRegistry(),
	})
	_, _, err := h.Identify(context.Background(), &state.Drive{DevPath: "/dev/sr0"})
	if !errors.Is(err, pipelines.ErrNoCandidates) {
		t.Errorf("want ErrNoCandidates, got %v", err)
	}
}

func TestDVD_Identify_TMDBEmpty(t *testing.T) {
	h := dvdvideo.New(dvdvideo.Deps{
		Prober: &fakeProber{info: &identify.DVDInfo{VolumeLabel: "OBSCURE_MOVIE_X"}},
		TMDB:   &fakeTMDB{cands: nil},
		Tools:  tools.NewRegistry(),
	})
	_, _, err := h.Identify(context.Background(), &state.Drive{DevPath: "/dev/sr0"})
	if !errors.Is(err, pipelines.ErrNoCandidates) {
		t.Errorf("want ErrNoCandidates, got %v", err)
	}
}

func TestDVD_Plan(t *testing.T) {
	h := dvdvideo.New(dvdvideo.Deps{Tools: tools.NewRegistry()})
	plan := h.Plan(&state.Disc{Type: state.DiscTypeDVD},
		&state.Profile{DiscType: state.DiscTypeDVD})

	if len(plan) != 8 {
		t.Fatalf("want 8 steps, got %d", len(plan))
	}
	skipped := 0
	for _, s := range plan {
		if s.Skip {
			skipped++
			if s.ID != state.StepCompress {
				t.Errorf("only compress should be skipped, got %s", s.ID)
			}
		}
	}
	if skipped != 1 {
		t.Errorf("want 1 skipped step, got %d", skipped)
	}
}

func TestDVD_Run_MovieEndToEnd(t *testing.T) {
	libRoot := t.TempDir()

	hb := &fakeHandBrake{scanTitles: []tools.HandBrakeTitle{
		{Number: 1, DurationSeconds: 7000},
	}}
	bk := &fakeDVDBackup{label: "ARRIVAL"}
	apprise := tools.NewMockTool("apprise", []tools.MockEvent{})
	eject := tools.NewMockTool("eject", []tools.MockEvent{})
	reg := tools.NewRegistry()
	reg.Register(hb)
	reg.Register(apprise)
	reg.Register(eject)

	h := dvdvideo.New(dvdvideo.Deps{
		Tools:                    reg,
		LibraryRoot:              libRoot,
		WorkRoot:                 t.TempDir(),
		LibraryProbe:             func(string) error { return nil },
		DVDBackup:                bk,
		HandBrakeScanner:         hb,
		MinEncodedBytesPerSecond: -1, // fake encoder writes a stub byte
	})

	drv := &state.Drive{ID: "drv-1", DevPath: "/dev/sr0"}
	disc := &state.Disc{
		ID: "disc-1", Type: state.DiscTypeDVD, DriveID: "drv-1",
		Title: "Arrival", Year: 2016,
		MetadataID: "329865", MetadataProvider: "TMDB",
		Candidates: []state.Candidate{
			{Source: "TMDB", Title: "Arrival", Year: 2016, MediaType: "movie", TMDBID: 329865, Confidence: 80},
		},
	}
	prof := &state.Profile{
		DiscType: state.DiscTypeDVD, Engine: "HandBrake", Format: "MP4",
		OutputPathTemplate: `{{.Title}} ({{.Year}})/{{.Title}} ({{.Year}}).mp4`,
	}

	sink := testutil.NewRecordingSink()
	if err := h.Run(context.Background(), drv, disc, prof, sink); err != nil {
		t.Fatalf("Run: %v", err)
	}

	if len(bk.calls) != 1 {
		t.Errorf("dvdbackup calls: want 1, got %d", len(bk.calls))
	}
	if len(hb.calls) != 1 {
		t.Errorf("encode calls: want 1, got %d", len(hb.calls))
	}
	// HandBrake's --input must point at the local mirror, not /dev/sr0.
	// MP4 (movie) profile must pass --main-feature (lets HandBrake's
	// IFO-aware detection pick the title) and must NOT pass --title.
	if len(hb.calls) > 0 {
		args := hb.calls[0].args
		var hasMainFeature, hasTitle bool
		for i, a := range args {
			if a == "--input" && i+1 < len(args) && args[i+1] == drv.DevPath {
				t.Errorf("HandBrake --input is %s; want local mirror path", args[i+1])
			}
			if a == "--main-feature" {
				hasMainFeature = true
			}
			if a == "--title" {
				hasTitle = true
			}
		}
		if !hasMainFeature {
			t.Errorf("movie profile: HandBrake args missing --main-feature: %v", args)
		}
		if hasTitle {
			t.Errorf("movie profile: HandBrake args should not include --title (let --main-feature pick): %v", args)
		}
	}

	expected := filepath.Join(libRoot, "Arrival (2016)", "Arrival (2016).mp4")
	if _, err := os.Stat(expected); err != nil {
		matches, _ := filepath.Glob(filepath.Join(libRoot, "*", "*.mp4"))
		t.Errorf("expected %s, found: %v", expected, matches)
	}
}

func TestDVD_Run_SeriesMultiTitle(t *testing.T) {
	libRoot := t.TempDir()

	hb := &fakeHandBrake{scanTitles: []tools.HandBrakeTitle{
		{Number: 1, DurationSeconds: 1330},
		{Number: 2, DurationSeconds: 1318},
		{Number: 3, DurationSeconds: 42}, // < 5min — filtered
		{Number: 4, DurationSeconds: 1384},
	}}
	bk := &fakeDVDBackup{label: "FRIENDS_S01D1"}
	apprise := tools.NewMockTool("apprise", []tools.MockEvent{})
	eject := tools.NewMockTool("eject", []tools.MockEvent{})
	reg := tools.NewRegistry()
	reg.Register(hb)
	reg.Register(apprise)
	reg.Register(eject)

	h := dvdvideo.New(dvdvideo.Deps{
		Tools:                    reg,
		LibraryRoot:              libRoot,
		WorkRoot:                 t.TempDir(),
		LibraryProbe:             func(string) error { return nil },
		DVDBackup:                bk,
		HandBrakeScanner:         hb,
		MinEncodedBytesPerSecond: -1,
	})

	drv := &state.Drive{ID: "drv-1", DevPath: "/dev/sr0"}
	disc := &state.Disc{
		ID: "disc-2", Type: state.DiscTypeDVD, DriveID: "drv-1",
		Title: "Friends", Year: 1994,
		MetadataID: "1668", MetadataProvider: "TMDB",
		Candidates: []state.Candidate{
			{Source: "TMDB", Title: "Friends", Year: 1994, MediaType: "tv", TMDBID: 1668, Confidence: 90},
		},
	}
	prof := &state.Profile{
		DiscType: state.DiscTypeDVD, Engine: "HandBrake", Format: "MKV",
		Options: map[string]any{
			"min_title_seconds": 300.0,
			"season":            1.0,
		},
		OutputPathTemplate: `{{.Show}}/Season {{printf "%02d" .Season}}/{{.Show}} - S{{printf "%02d" .Season}}E{{printf "%02d" .EpisodeNumber}}.mkv`,
	}

	sink := testutil.NewRecordingSink()
	if err := h.Run(context.Background(), drv, disc, prof, sink); err != nil {
		t.Fatalf("Run: %v", err)
	}

	if len(bk.calls) != 1 {
		t.Errorf("dvdbackup calls: want 1, got %d", len(bk.calls))
	}
	if len(hb.calls) != 3 {
		t.Errorf("encode calls: want 3, got %d", len(hb.calls))
	}
	// Series profile: every encode call must pass --title N (NOT
	// --main-feature, which would collapse the whole series into one
	// encode of the longest title).
	for i, call := range hb.calls {
		var hasMainFeature, hasTitle bool
		for _, a := range call.args {
			if a == "--main-feature" {
				hasMainFeature = true
			}
			if a == "--title" {
				hasTitle = true
			}
		}
		if hasMainFeature {
			t.Errorf("series call[%d]: --main-feature should not be set on a series profile", i)
		}
		if !hasTitle {
			t.Errorf("series call[%d]: --title required on a series profile, args=%v", i, call.args)
		}
	}

	matches, _ := filepath.Glob(filepath.Join(libRoot, "Friends", "Season 01", "*.mkv"))
	sort.Strings(matches)
	if len(matches) != 3 {
		t.Fatalf("want 3 files, got %d: %v", len(matches), matches)
	}
	for i, m := range matches {
		want := filepath.Join(libRoot, "Friends", "Season 01",
			fmt.Sprintf("Friends - S01E%02d.mkv", i+1))
		if m != want {
			t.Errorf("file[%d]: got %s, want %s", i, m, want)
		}
	}
}

// Movie disc whose longest scanned title is below the feature floor
// (no play-all PGC, or incomplete mirror) must fail at transcode
// rather than handing a junk reference to --main-feature.
func TestDVD_Run_Movie_ShortLongestTitle_Fails(t *testing.T) {
	libRoot := t.TempDir()

	hb := &fakeHandBrake{scanTitles: []tools.HandBrakeTitle{
		{Number: 1, DurationSeconds: 428}, // 7m08
		{Number: 2, DurationSeconds: 312},
		{Number: 3, DurationSeconds: 95},
	}}
	bk := &fakeDVDBackup{label: "JACKASS"}
	reg := tools.NewRegistry()
	reg.Register(hb)
	reg.Register(tools.NewMockTool("apprise", nil))
	reg.Register(tools.NewMockTool("eject", nil))

	h := dvdvideo.New(dvdvideo.Deps{
		Tools:                    reg,
		LibraryRoot:              libRoot,
		WorkRoot:                 t.TempDir(),
		LibraryProbe:             func(string) error { return nil },
		DVDBackup:                bk,
		HandBrakeScanner:         hb,
		MinEncodedBytesPerSecond: -1,
	})

	err := h.Run(context.Background(),
		&state.Drive{ID: "drv", DevPath: "/dev/sr0"},
		&state.Disc{ID: "d", Type: state.DiscTypeDVD, Title: "Jackass", Year: 2002},
		&state.Profile{
			DiscType: state.DiscTypeDVD, Engine: "HandBrake", Format: "MP4",
			OutputPathTemplate: `{{.Title}}.mp4`,
		},
		testutil.NewRecordingSink())
	if err == nil {
		t.Fatal("want error when longest scanned title is below the floor, got nil")
	}
	if len(hb.calls) != 0 {
		t.Errorf("encode must not run when sanity check fails; calls=%d", len(hb.calls))
	}
}

// User can override the floor to rip legitimately-short content via
// the `min_feature_seconds` profile option.
func TestDVD_Run_Movie_ShortFloorOverride(t *testing.T) {
	libRoot := t.TempDir()

	hb := &fakeHandBrake{scanTitles: []tools.HandBrakeTitle{
		{Number: 1, DurationSeconds: 600}, // 10 min, below default 1200
	}}
	bk := &fakeDVDBackup{label: "PIXAR_SHORT"}
	reg := tools.NewRegistry()
	reg.Register(hb)
	reg.Register(tools.NewMockTool("apprise", nil))
	reg.Register(tools.NewMockTool("eject", nil))

	h := dvdvideo.New(dvdvideo.Deps{
		Tools:                    reg,
		LibraryRoot:              libRoot,
		WorkRoot:                 t.TempDir(),
		LibraryProbe:             func(string) error { return nil },
		DVDBackup:                bk,
		HandBrakeScanner:         hb,
		MinEncodedBytesPerSecond: -1,
	})

	if err := h.Run(context.Background(),
		&state.Drive{ID: "drv", DevPath: "/dev/sr0"},
		&state.Disc{ID: "d", Type: state.DiscTypeDVD, Title: "Short", Year: 2020},
		&state.Profile{
			DiscType: state.DiscTypeDVD, Engine: "HandBrake", Format: "MP4",
			Options:            map[string]any{"min_feature_seconds": 0.0},
			OutputPathTemplate: `{{.Title}}.mp4`,
		},
		testutil.NewRecordingSink()); err != nil {
		t.Fatalf("want override to allow short, got: %v", err)
	}
	if len(hb.calls) != 1 {
		t.Errorf("encode should have run once with override; got %d", len(hb.calls))
	}
}

// Series profile must bypass the movie feature floor — TV episodes
// are routinely 20 min or shorter.
func TestDVD_Run_Series_BelowFloor_OK(t *testing.T) {
	libRoot := t.TempDir()

	hb := &fakeHandBrake{scanTitles: []tools.HandBrakeTitle{
		{Number: 1, DurationSeconds: 620},
		{Number: 2, DurationSeconds: 600},
	}}
	bk := &fakeDVDBackup{label: "SITCOM_S01D1"}
	reg := tools.NewRegistry()
	reg.Register(hb)
	reg.Register(tools.NewMockTool("apprise", nil))
	reg.Register(tools.NewMockTool("eject", nil))

	h := dvdvideo.New(dvdvideo.Deps{
		Tools:                    reg,
		LibraryRoot:              libRoot,
		WorkRoot:                 t.TempDir(),
		LibraryProbe:             func(string) error { return nil },
		DVDBackup:                bk,
		HandBrakeScanner:         hb,
		MinEncodedBytesPerSecond: -1,
	})

	if err := h.Run(context.Background(),
		&state.Drive{ID: "drv", DevPath: "/dev/sr0"},
		&state.Disc{ID: "d", Type: state.DiscTypeDVD, Title: "Sitcom", Year: 1995},
		&state.Profile{
			DiscType: state.DiscTypeDVD, Engine: "HandBrake", Format: "MKV",
			Options:            map[string]any{"min_title_seconds": 300.0, "season": 1.0},
			OutputPathTemplate: `{{.Show}}/Season {{printf "%02d" .Season}}/{{.Show}} - S{{printf "%02d" .Season}}E{{printf "%02d" .EpisodeNumber}}.mkv`,
		},
		testutil.NewRecordingSink()); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if len(hb.calls) != 2 {
		t.Errorf("want 2 episode encodes, got %d", len(hb.calls))
	}
}

func TestDVD_Run_LibraryNotWritable(t *testing.T) {
	hb := &fakeHandBrake{scanTitles: []tools.HandBrakeTitle{{Number: 1, DurationSeconds: 7000}}}
	bk := &fakeDVDBackup{}
	reg := tools.NewRegistry()
	reg.Register(hb)
	reg.Register(tools.NewMockTool("apprise", nil))
	reg.Register(tools.NewMockTool("eject", nil))

	h := dvdvideo.New(dvdvideo.Deps{
		Tools:       reg,
		LibraryRoot: "/library",
		WorkRoot:    t.TempDir(),
		LibraryProbe: func(_ string) error {
			return errors.New("not writable")
		},
		DVDBackup:        bk,
		HandBrakeScanner: hb,
	})

	sink := testutil.NewRecordingSink()
	err := h.Run(context.Background(),
		&state.Drive{DevPath: "/dev/sr0"},
		&state.Disc{Type: state.DiscTypeDVD, Title: "x"},
		&state.Profile{OutputPathTemplate: `{{.Title}}.mp4`}, sink)
	if err == nil {
		t.Errorf("want error from probe failure")
	}
}

type recordingMetadataStore struct {
	calls []struct {
		id   string
		blob string
	}
}

func (r *recordingMetadataStore) UpdateDiscMetadataBlob(_ context.Context, id, blob string) error {
	r.calls = append(r.calls, struct {
		id   string
		blob string
	}{id, blob})
	return nil
}

func TestDVDPipeline_PersistsScanTitlesToMetadataBlob(t *testing.T) {
	libRoot := t.TempDir()
	store := &recordingMetadataStore{}
	hb := &fakeHandBrake{scanTitles: []tools.HandBrakeTitle{
		{Number: 1, DurationSeconds: 5099},
	}}
	bk := &fakeDVDBackup{label: "JACKASS"}
	reg := tools.NewRegistry()
	reg.Register(hb)
	reg.Register(tools.NewMockTool("apprise", []tools.MockEvent{}))
	reg.Register(tools.NewMockTool("eject", []tools.MockEvent{}))

	h := dvdvideo.New(dvdvideo.Deps{
		Tools:                    reg,
		LibraryRoot:              libRoot,
		WorkRoot:                 t.TempDir(),
		DVDBackup:                bk,
		HandBrakeScanner:         hb,
		MetadataStore:            store,
		MinEncodedBytesPerSecond: -1,
	})

	drv := &state.Drive{ID: "drv-1", DevPath: "/dev/sr0"}
	disc := &state.Disc{ID: "disc-1", Type: state.DiscTypeDVD, Title: "Jackass: The Movie", Year: 2002}
	prof := &state.Profile{
		Format:             "MKV",
		OutputPathTemplate: `{{.Title}} ({{.Year}})/{{.Title}} ({{.Year}}).mkv`,
		Options:            map[string]any{"dvd_selection_mode": "main_feature"},
	}

	if err := h.Run(context.Background(), drv, disc, prof, &testutil.RecordingSink{}); err != nil {
		t.Fatalf("run: %v", err)
	}

	if len(store.calls) == 0 {
		t.Fatalf("expected MetadataStore.UpdateDiscMetadataBlob to be called")
	}
	if !strings.Contains(store.calls[0].blob, `"dvd_titles"`) {
		t.Errorf("blob missing dvd_titles key: %s", store.calls[0].blob)
	}
}

func TestDVD_Run_NVENCSelectsHardwareEncoder(t *testing.T) {
	libRoot := t.TempDir()

	hb := &fakeHandBrake{scanTitles: []tools.HandBrakeTitle{
		{Number: 1, DurationSeconds: 7000},
	}}
	bk := &fakeDVDBackup{label: "ARRIVAL"}
	apprise := tools.NewMockTool("apprise", []tools.MockEvent{})
	eject := tools.NewMockTool("eject", []tools.MockEvent{})
	reg := tools.NewRegistry()
	reg.Register(hb)
	reg.Register(apprise)
	reg.Register(eject)

	h := dvdvideo.New(dvdvideo.Deps{
		Tools:                    reg,
		LibraryRoot:              libRoot,
		WorkRoot:                 t.TempDir(),
		LibraryProbe:             func(string) error { return nil },
		DVDBackup:                bk,
		HandBrakeScanner:         hb,
		MinEncodedBytesPerSecond: -1,
		NVENCAvailable:           true,
	})

	drv := &state.Drive{ID: "drv-1", DevPath: "/dev/sr0"}
	disc := &state.Disc{
		ID: "disc-1", Type: state.DiscTypeDVD, DriveID: "drv-1",
		Title: "Arrival", Year: 2016,
		MetadataID: "329865", MetadataProvider: "TMDB",
		Candidates: []state.Candidate{
			{Source: "TMDB", Title: "Arrival", Year: 2016, MediaType: "movie", TMDBID: 329865, Confidence: 80},
		},
	}
	prof := &state.Profile{
		DiscType: state.DiscTypeDVD, Engine: "HandBrake", Format: "MP4",
		VideoCodec:         "nvenc_h265",
		OutputPathTemplate: `{{.Title}} ({{.Year}})/{{.Title}} ({{.Year}}).mp4`,
	}

	sink := testutil.NewRecordingSink()
	if err := h.Run(context.Background(), drv, disc, prof, sink); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if len(hb.calls) != 1 {
		t.Fatalf("encode calls: want 1, got %d", len(hb.calls))
	}
	if gotEncoder := encoderFlag(hb.calls[0].args); gotEncoder != "nvenc_h265" {
		t.Errorf("--encoder: got %q, want nvenc_h265", gotEncoder)
	}
}

func TestDVD_Run_NVENCFallsBackWhenGPUMissing(t *testing.T) {
	libRoot := t.TempDir()

	hb := &fakeHandBrake{scanTitles: []tools.HandBrakeTitle{
		{Number: 1, DurationSeconds: 7000},
	}}
	bk := &fakeDVDBackup{label: "ARRIVAL"}
	apprise := tools.NewMockTool("apprise", []tools.MockEvent{})
	eject := tools.NewMockTool("eject", []tools.MockEvent{})
	reg := tools.NewRegistry()
	reg.Register(hb)
	reg.Register(apprise)
	reg.Register(eject)

	h := dvdvideo.New(dvdvideo.Deps{
		Tools:                    reg,
		LibraryRoot:              libRoot,
		WorkRoot:                 t.TempDir(),
		LibraryProbe:             func(string) error { return nil },
		DVDBackup:                bk,
		HandBrakeScanner:         hb,
		MinEncodedBytesPerSecond: -1,
		NVENCAvailable:           false,
	})

	drv := &state.Drive{ID: "drv-1", DevPath: "/dev/sr0"}
	disc := &state.Disc{
		ID: "disc-1", Type: state.DiscTypeDVD, DriveID: "drv-1",
		Title: "Arrival", Year: 2016,
		MetadataID: "329865", MetadataProvider: "TMDB",
		Candidates: []state.Candidate{
			{Source: "TMDB", Title: "Arrival", Year: 2016, MediaType: "movie", TMDBID: 329865, Confidence: 80},
		},
	}
	prof := &state.Profile{
		DiscType: state.DiscTypeDVD, Engine: "HandBrake", Format: "MP4",
		VideoCodec:         "nvenc_h265",
		OutputPathTemplate: `{{.Title}} ({{.Year}})/{{.Title}} ({{.Year}}).mp4`,
	}

	sink := testutil.NewRecordingSink()
	if err := h.Run(context.Background(), drv, disc, prof, sink); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if gotEncoder := encoderFlag(hb.calls[0].args); gotEncoder != "x265" {
		t.Errorf("--encoder: got %q, want x265 (fallback)", gotEncoder)
	}
}

func encoderFlag(args []string) string {
	for i, a := range args {
		if a == "--encoder" && i+1 < len(args) {
			return args[i+1]
		}
	}
	return ""
}

func TestDVDPipeline_EmitsMilestoneLogs(t *testing.T) {
	libRoot := t.TempDir()
	hb := &fakeHandBrake{scanTitles: []tools.HandBrakeTitle{
		{Number: 1, DurationSeconds: 5099},
	}}
	bk := &fakeDVDBackup{label: "TEST"}
	reg := tools.NewRegistry()
	reg.Register(hb)
	reg.Register(tools.NewMockTool("apprise", []tools.MockEvent{}))
	reg.Register(tools.NewMockTool("eject", []tools.MockEvent{}))

	h := dvdvideo.New(dvdvideo.Deps{
		Tools:                    reg,
		LibraryRoot:              libRoot,
		WorkRoot:                 t.TempDir(),
		DVDBackup:                bk,
		HandBrakeScanner:         hb,
		MinEncodedBytesPerSecond: -1,
	})

	disc := &state.Disc{ID: "disc-1", Type: state.DiscTypeDVD, Title: "Test Movie", Year: 2024}
	prof := &state.Profile{
		Format:             "MKV",
		OutputPathTemplate: `{{.Title}}.mkv`,
		Options:            map[string]any{"dvd_selection_mode": "main_feature"},
	}
	sink := testutil.NewRecordingSink()
	_ = h.Run(context.Background(), &state.Drive{DevPath: "/dev/sr0"}, disc, prof, sink)

	wantSubstrings := []string{
		"dvdbackup: mirroring",
		"dvdbackup: complete",
		"HandBrake: scanning titles",
		"HandBrake: scan complete",
		"HandBrake: encoding title",
		"HandBrake: title 1 complete",
		"move: →",
	}
	for _, want := range wantSubstrings {
		found := false
		for _, e := range sink.Snapshot() {
			if e.Kind == testutil.EventLog && strings.Contains(e.Message, want) {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("missing milestone log containing %q", want)
		}
	}
}

// hasFlag reports whether args contains the bare flag.
func hasFlag(args []string, flag string) bool {
	for _, a := range args {
		if a == flag {
			return true
		}
	}
	return false
}

// flagValue returns the argument following flag, or "" if absent.
func flagValue(args []string, flag string) string {
	for i, a := range args {
		if a == flag && i+1 < len(args) {
			return args[i+1]
		}
	}
	return ""
}

func TestDVD_Run_EncodeArgs_SubtitlesAndQualityDefaults(t *testing.T) {
	libRoot := t.TempDir()
	hb := &fakeHandBrake{scanTitles: []tools.HandBrakeTitle{{Number: 1, DurationSeconds: 7000}}}
	bk := &fakeDVDBackup{label: "PENGUINS"}
	reg := tools.NewRegistry()
	reg.Register(hb)
	reg.Register(tools.NewMockTool("apprise", nil))
	reg.Register(tools.NewMockTool("eject", nil))

	h := dvdvideo.New(dvdvideo.Deps{
		Tools:                    reg,
		LibraryRoot:              libRoot,
		WorkRoot:                 t.TempDir(),
		LibraryProbe:             func(string) error { return nil },
		DVDBackup:                bk,
		HandBrakeScanner:         hb,
		MinEncodedBytesPerSecond: -1,
		SubsLang:                 "eng", // must be ignored for an MKV profile
	})

	disc := &state.Disc{ID: "d", Type: state.DiscTypeDVD, Title: "March of the Penguins", Year: 2005}
	prof := &state.Profile{
		DiscType: state.DiscTypeDVD, Engine: "HandBrake", Format: "MKV",
		Options:            map[string]any{"dvd_selection_mode": "main_feature"},
		OutputPathTemplate: `{{.Title}}.mkv`,
	}

	if err := h.Run(context.Background(),
		&state.Drive{ID: "drv", DevPath: "/dev/sr0"}, disc, prof,
		testutil.NewRecordingSink()); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if len(hb.calls) != 1 {
		t.Fatalf("want 1 encode call, got %d", len(hb.calls))
	}
	args := hb.calls[0].args

	// Archival MKV keeps every subtitle track — no language filter.
	if !hasFlag(args, "--all-subtitles") {
		t.Errorf("MKV encode args missing --all-subtitles: %v", args)
	}
	if hasFlag(args, "--subtitle-lang-list") {
		t.Errorf("MKV encode args should not language-filter subtitles: %v", args)
	}
	// Defaults when the profile carries no quality_rf / encoder_preset.
	if v := flagValue(args, "--quality"); v != "18" {
		t.Errorf("--quality: want 18 (default), got %q", v)
	}
	if v := flagValue(args, "--encoder-preset"); v != "slow" {
		t.Errorf("--encoder-preset: want slow (default), got %q", v)
	}
}

func TestDVD_Run_EncodeArgs_ProfileOverridesQuality(t *testing.T) {
	libRoot := t.TempDir()
	hb := &fakeHandBrake{scanTitles: []tools.HandBrakeTitle{{Number: 1, DurationSeconds: 7000}}}
	bk := &fakeDVDBackup{label: "PENGUINS"}
	reg := tools.NewRegistry()
	reg.Register(hb)
	reg.Register(tools.NewMockTool("apprise", nil))
	reg.Register(tools.NewMockTool("eject", nil))

	h := dvdvideo.New(dvdvideo.Deps{
		Tools:                    reg,
		LibraryRoot:              libRoot,
		WorkRoot:                 t.TempDir(),
		LibraryProbe:             func(string) error { return nil },
		DVDBackup:                bk,
		HandBrakeScanner:         hb,
		MinEncodedBytesPerSecond: -1,
	})

	disc := &state.Disc{ID: "d", Type: state.DiscTypeDVD, Title: "Movie", Year: 2020}
	prof := &state.Profile{
		DiscType: state.DiscTypeDVD, Engine: "HandBrake", Format: "MKV",
		Options: map[string]any{
			"dvd_selection_mode": "main_feature",
			"quality_rf":         22,
			"encoder_preset":     "medium",
		},
		OutputPathTemplate: `{{.Title}}.mkv`,
	}

	if err := h.Run(context.Background(),
		&state.Drive{ID: "drv", DevPath: "/dev/sr0"}, disc, prof,
		testutil.NewRecordingSink()); err != nil {
		t.Fatalf("Run: %v", err)
	}
	args := hb.calls[0].args
	if v := flagValue(args, "--quality"); v != "22" {
		t.Errorf("--quality: want 22 (profile override), got %q", v)
	}
	if v := flagValue(args, "--encoder-preset"); v != "medium" {
		t.Errorf("--encoder-preset: want medium (profile override), got %q", v)
	}
}

// TestDVD_Run_MovieExtras_RipsMainPlusExtras verifies the
// include_extras profile path: HandBrake scan returns a main feature,
// one extras-band title, and a navigation loop; the encode set picks
// up main + the extra, the nav loop is dropped, the main lands at
// the top-level path and the extra at the duration-derived
// Jellyfin/Emby subfolder — the 480 s extra is between the 5-min and
// 30-min thresholds → "featurettes/Featurette 01.mkv".
func TestDVD_Run_MovieExtras_RipsMainPlusExtras(t *testing.T) {
	libRoot := t.TempDir()

	hb := &fakeHandBrake{scanTitles: []tools.HandBrakeTitle{
		{Number: 1, DurationSeconds: 5400}, // main feature (90 min)
		{Number: 2, DurationSeconds: 480},  // extra (8 min, within band)
		{Number: 3, DurationSeconds: 20},   // navigation loop (drop)
	}}
	bk := &fakeDVDBackup{label: "ARRIVAL"}
	reg := tools.NewRegistry()
	reg.Register(hb)
	reg.Register(tools.NewMockTool("apprise", []tools.MockEvent{}))
	reg.Register(tools.NewMockTool("eject", []tools.MockEvent{}))

	h := dvdvideo.New(dvdvideo.Deps{
		Tools:                    reg,
		LibraryRoot:              libRoot,
		WorkRoot:                 t.TempDir(),
		LibraryProbe:             func(string) error { return nil },
		DVDBackup:                bk,
		HandBrakeScanner:         hb,
		MinEncodedBytesPerSecond: -1, // fake encoder writes a stub byte
	})

	drv := &state.Drive{ID: "drv-1", DevPath: "/dev/sr0"}
	disc := &state.Disc{
		ID: "disc-extras", Type: state.DiscTypeDVD, DriveID: "drv-1",
		Title: "Arrival", Year: 2016,
		MetadataID: "329865", MetadataProvider: "TMDB",
		Candidates: []state.Candidate{
			{Source: "TMDB", Title: "Arrival", Year: 2016, MediaType: "movie", TMDBID: 329865, Confidence: 80},
		},
	}
	prof := &state.Profile{
		DiscType: state.DiscTypeDVD, Engine: "HandBrake", Format: "MKV",
		OutputPathTemplate: `{{.Title}} ({{.Year}})/{{.Title}} ({{.Year}}).mkv`,
		Options: map[string]any{
			"dvd_selection_mode": "main_feature",
			"include_extras":     true,
			"min_extra_seconds":  60,
			"extras_max_ratio":   90,
		},
	}

	sink := testutil.NewRecordingSink()
	if err := h.Run(context.Background(), drv, disc, prof, sink); err != nil {
		t.Fatalf("Run: %v", err)
	}

	// Two HandBrake encode calls: main + the one qualifying extra.
	// Nav loop (20s) is dropped before the encoder loop.
	if len(hb.calls) != 2 {
		t.Errorf("encode calls: want 2 (main + extra), got %d", len(hb.calls))
	}
	// Main encode uses --title 1 (extras flow forces explicit titles
	// instead of --main-feature so subsequent extras don't re-rip
	// the main).
	for i, c := range hb.calls {
		args := c.args
		if hasFlag(args, "--main-feature") {
			t.Errorf("call %d: extras flow should not use --main-feature: %v", i, args)
		}
		titleNum := flagValue(args, "--title")
		if titleNum == "" {
			t.Errorf("call %d: missing --title: %v", i, args)
		}
	}

	wantMain := filepath.Join(libRoot, "Arrival (2016)", "Arrival (2016).mkv")
	if _, err := os.Stat(wantMain); err != nil {
		t.Errorf("main feature missing at %s: %v", wantMain, err)
	}
	wantExtra := filepath.Join(libRoot, "Arrival (2016)", "featurettes", "Featurette 01.mkv")
	if _, err := os.Stat(wantExtra); err != nil {
		t.Errorf("extra missing at %s: %v", wantExtra, err)
	}
}

// fakeMakeMKV satisfies both dvdvideo.MakeMKVScanner and
// dvdvideo.MakeMKVRipper. Each Rip call writes a stub .mkv file into
// outDir named title<id>.mkv so the move step finds something to
// relocate; the byte size matches sizeByID[id] when set (defaults to
// 4 KB) so size-based extras detection has signal in tests that
// exercise the extras path.
type fakeMakeMKV struct {
	scanTitles []tools.MakeMKVTitle
	scanErr    error
	ripErr     error
	sizeByID   map[int]int
	scanCalls  int
	ripCalls   []fakeMakeMKVRipCall
}

type fakeMakeMKVRipCall struct {
	devPath string
	titleID int
	outDir  string
}

func (f *fakeMakeMKV) Scan(_ context.Context, _ string, _ tools.Sink) ([]tools.MakeMKVTitle, error) {
	f.scanCalls++
	return f.scanTitles, f.scanErr
}

func (f *fakeMakeMKV) Rip(_ context.Context, devPath string, titleID int, outDir string, _ tools.Sink) error {
	f.ripCalls = append(f.ripCalls, fakeMakeMKVRipCall{devPath: devPath, titleID: titleID, outDir: outDir})
	if f.ripErr != nil {
		return f.ripErr
	}
	size := 4 * 1024
	if f.sizeByID != nil {
		if s, ok := f.sizeByID[titleID]; ok {
			size = s
		}
	}
	body := make([]byte, size)
	for i := range body {
		body[i] = byte(titleID & 0xff)
	}
	return os.WriteFile(filepath.Join(outDir, fmt.Sprintf("title%02d.mkv", titleID)), body, 0o644)
}

func TestDVD_Run_MakeMKVPassthrough(t *testing.T) {
	libRoot := t.TempDir()

	mk := &fakeMakeMKV{scanTitles: []tools.MakeMKVTitle{
		{ID: 0, DurationSec: 7200}, // feature
		{ID: 1, DurationSec: 90},   // too short to be picked, no extras opt-in
	}}
	apprise := tools.NewMockTool("apprise", []tools.MockEvent{})
	eject := tools.NewMockTool("eject", []tools.MockEvent{})
	reg := tools.NewRegistry()
	reg.Register(apprise)
	reg.Register(eject)

	h := dvdvideo.New(dvdvideo.Deps{
		Tools:          reg,
		LibraryRoot:    libRoot,
		WorkRoot:       t.TempDir(),
		LibraryProbe:   func(string) error { return nil },
		MakeMKVScanner: mk,
		MakeMKVRipper:  mk,
	})

	drv := &state.Drive{ID: "drv-1", DevPath: "/dev/sr0"}
	disc := &state.Disc{
		ID: "disc-mk-1", Type: state.DiscTypeDVD, DriveID: "drv-1",
		Title: "Arrival", Year: 2016,
	}
	prof := &state.Profile{
		DiscType:           state.DiscTypeDVD,
		Engine:             "MakeMKV",
		Format:             "MKV",
		Container:          "MKV",
		VideoCodec:         "copy",
		Options:            map[string]any{"dvd_selection_mode": "main_feature"},
		OutputPathTemplate: `{{.Title}} ({{.Year}})/{{.Title}} ({{.Year}}).mkv`,
	}

	sink := testutil.NewRecordingSink()
	if err := h.Run(context.Background(), drv, disc, prof, sink); err != nil {
		t.Fatalf("Run: %v", err)
	}

	if mk.scanCalls != 1 {
		t.Errorf("MakeMKV.Scan calls: want 1, got %d", mk.scanCalls)
	}
	if len(mk.ripCalls) != 1 {
		t.Errorf("MakeMKV.Rip calls: want 1, got %d", len(mk.ripCalls))
	} else if mk.ripCalls[0].titleID != 0 {
		t.Errorf("rip title id: want 0 (longest), got %d", mk.ripCalls[0].titleID)
	}
	// Passthrough engine emits the transcode step as skipped — no
	// HandBrake invocation should reach the registry.
	wantSkipped := false
	for _, ev := range sink.Events {
		if ev.Kind == testutil.EventDone && ev.Step == state.StepTranscode {
			if v, _ := ev.Notes["skipped"].(bool); v {
				wantSkipped = true
			}
		}
	}
	if !wantSkipped {
		t.Errorf("transcode step should report skipped=true; events=%+v", sink.Events)
	}
	want := filepath.Join(libRoot, "Arrival (2016)", "Arrival (2016).mkv")
	if _, err := os.Stat(want); err != nil {
		t.Errorf("expected %s after passthrough rip: %v", want, err)
	}
}

func TestDVD_Run_MakeMKVPlusHandBrake_Movie(t *testing.T) {
	libRoot := t.TempDir()

	mk := &fakeMakeMKV{scanTitles: []tools.MakeMKVTitle{
		{ID: 0, DurationSec: 7000},
	}}
	hb := &fakeHandBrake{}
	apprise := tools.NewMockTool("apprise", []tools.MockEvent{})
	eject := tools.NewMockTool("eject", []tools.MockEvent{})
	reg := tools.NewRegistry()
	reg.Register(hb)
	reg.Register(apprise)
	reg.Register(eject)

	h := dvdvideo.New(dvdvideo.Deps{
		Tools:                    reg,
		LibraryRoot:              libRoot,
		WorkRoot:                 t.TempDir(),
		LibraryProbe:             func(string) error { return nil },
		MakeMKVScanner:           mk,
		MakeMKVRipper:            mk,
		MinEncodedBytesPerSecond: -1,
	})

	drv := &state.Drive{ID: "drv-1", DevPath: "/dev/sr0"}
	disc := &state.Disc{
		ID: "disc-mk-2", Type: state.DiscTypeDVD, DriveID: "drv-1",
		Title: "Arrival", Year: 2016,
	}
	prof := &state.Profile{
		DiscType:           state.DiscTypeDVD,
		Engine:             "MakeMKV+HandBrake",
		Format:             "MKV",
		Container:          "MKV",
		VideoCodec:         "x265",
		Options:            map[string]any{"dvd_selection_mode": "main_feature", "quality_rf": 20},
		OutputPathTemplate: `{{.Title}} ({{.Year}})/{{.Title}} ({{.Year}}).mkv`,
	}

	sink := testutil.NewRecordingSink()
	if err := h.Run(context.Background(), drv, disc, prof, sink); err != nil {
		t.Fatalf("Run: %v", err)
	}

	if len(mk.ripCalls) != 1 {
		t.Errorf("MakeMKV.Rip calls: want 1, got %d", len(mk.ripCalls))
	}
	if len(hb.calls) != 1 {
		t.Fatalf("HandBrake calls: want 1, got %d", len(hb.calls))
	}
	// HandBrake's --input must point at the MakeMKV rip output, not the
	// device. The fake MakeMKV ripper writes titleNN.mkv into ripDir;
	// HandBrake should read from there.
	args := hb.calls[0].args
	for i, a := range args {
		if a == "--input" && i+1 < len(args) {
			if !strings.HasSuffix(args[i+1], ".mkv") {
				t.Errorf("HandBrake --input is %q; want a .mkv rip output", args[i+1])
			}
			if args[i+1] == drv.DevPath {
				t.Errorf("HandBrake --input is the raw device; want the MakeMKV rip output")
			}
		}
	}
	want := filepath.Join(libRoot, "Arrival (2016)", "Arrival (2016).mkv")
	if _, err := os.Stat(want); err != nil {
		t.Errorf("expected %s after transcode: %v", want, err)
	}
}

func TestDVD_Run_MakeMKVPlusHandBrake_Series(t *testing.T) {
	libRoot := t.TempDir()

	mk := &fakeMakeMKV{scanTitles: []tools.MakeMKVTitle{
		{ID: 0, DurationSec: 1330},
		{ID: 1, DurationSec: 1318},
		{ID: 2, DurationSec: 42}, // < min_title_seconds — filtered
		{ID: 3, DurationSec: 1384},
	}}
	hb := &fakeHandBrake{}
	apprise := tools.NewMockTool("apprise", []tools.MockEvent{})
	eject := tools.NewMockTool("eject", []tools.MockEvent{})
	reg := tools.NewRegistry()
	reg.Register(hb)
	reg.Register(apprise)
	reg.Register(eject)

	h := dvdvideo.New(dvdvideo.Deps{
		Tools:                    reg,
		LibraryRoot:              libRoot,
		WorkRoot:                 t.TempDir(),
		LibraryProbe:             func(string) error { return nil },
		MakeMKVScanner:           mk,
		MakeMKVRipper:            mk,
		MinEncodedBytesPerSecond: -1,
	})

	drv := &state.Drive{ID: "drv-1", DevPath: "/dev/sr0"}
	disc := &state.Disc{
		ID: "disc-mk-3", Type: state.DiscTypeDVD, DriveID: "drv-1",
		Title: "Friends", Year: 1994,
	}
	prof := &state.Profile{
		DiscType:  state.DiscTypeDVD,
		Engine:    "MakeMKV+HandBrake",
		Format:    "MKV",
		Container: "MKV",
		Options: map[string]any{
			"min_title_seconds":  300,
			"dvd_selection_mode": "per_title",
			"season":             1,
		},
		OutputPathTemplate: `{{.Show}}/Season {{printf "%02d" .Season}}/{{.Show}} - S{{printf "%02d" .Season}}E{{printf "%02d" .EpisodeNumber}}.mkv`,
	}

	sink := testutil.NewRecordingSink()
	if err := h.Run(context.Background(), drv, disc, prof, sink); err != nil {
		t.Fatalf("Run: %v", err)
	}

	// Three titles meet the floor (1330, 1318, 1384 secs); the 42-sec
	// title is filtered out.
	if len(mk.ripCalls) != 3 {
		t.Errorf("series MakeMKV.Rip calls: want 3, got %d", len(mk.ripCalls))
	}
	if len(hb.calls) != 3 {
		t.Errorf("series HandBrake encodes: want 3, got %d", len(hb.calls))
	}
	for ep := 1; ep <= 3; ep++ {
		want := filepath.Join(libRoot, "Friends", "Season 01",
			fmt.Sprintf("Friends - S01E%02d.mkv", ep))
		if _, err := os.Stat(want); err != nil {
			t.Errorf("missing episode %d at %s", ep, want)
		}
	}
}

// Compile-time assertion that DVD satisfies SplittableHandler.
var _ pipelines.SplittableHandler = (*dvdvideo.Handler)(nil)

// HandBrake engine with 2+ encoded titles and a template that renders
// them all to one path used to fail at move with "destination exists".
func TestDVD_Run_HandBrake_CollidingPathsGetTitleSuffix(t *testing.T) {
	libRoot := t.TempDir()
	hb := &fakeHandBrake{scanTitles: []tools.HandBrakeTitle{
		{Number: 1, DurationSeconds: 1330},
		{Number: 2, DurationSeconds: 1318},
	}}
	reg := tools.NewRegistry()
	reg.Register(hb)
	reg.Register(tools.NewMockTool("apprise", []tools.MockEvent{}))
	reg.Register(tools.NewMockTool("eject", []tools.MockEvent{}))
	h := dvdvideo.New(dvdvideo.Deps{
		Tools:                    reg,
		LibraryRoot:              libRoot,
		WorkRoot:                 t.TempDir(),
		LibraryProbe:             func(string) error { return nil },
		DVDBackup:                &fakeDVDBackup{label: "SHOW"},
		HandBrakeScanner:         hb,
		MinEncodedBytesPerSecond: -1,
	})
	disc := &state.Disc{ID: "disc-c", Type: state.DiscTypeDVD, DriveID: "drv-1", Title: "Show", Year: 2001}
	prof := &state.Profile{
		DiscType: state.DiscTypeDVD, Engine: "HandBrake", Format: "MKV",
		Options:            map[string]any{"min_title_seconds": 300.0},
		OutputPathTemplate: `{{.Title}} ({{.Year}})/{{.Title}} ({{.Year}}).mkv`,
	}
	if err := h.Run(context.Background(), &state.Drive{ID: "drv-1", DevPath: "/dev/sr0"}, disc, prof, testutil.NewRecordingSink()); err != nil {
		t.Fatalf("Run: %v", err)
	}
	for _, name := range []string{"Show (2001)-title01.mkv", "Show (2001)-title02.mkv"} {
		if _, err := os.Stat(filepath.Join(libRoot, "Show (2001)", name)); err != nil {
			t.Errorf("expected %s: %v", name, err)
		}
	}
}

// Picked title IDs must come from the rip engine's own numbering:
// MakeMKV IDs are 0-based, HandBrake's 1-based, so a MakeMKV-engine
// profile must scan via MakeMKV.
func TestDVD_ScanTitles_EngineAware(t *testing.T) {
	mk := &fakeMakeMKV{scanTitles: []tools.MakeMKVTitle{{ID: 0, DurationSec: 7200}}}
	hb := &fakeHandBrake{scanTitles: []tools.HandBrakeTitle{{Number: 1, DurationSeconds: 7200}}}
	h := dvdvideo.New(dvdvideo.Deps{MakeMKVScanner: mk, HandBrakeScanner: hb})
	drv := &state.Drive{ID: "drv-1", DevPath: "/dev/sr0"}

	for _, tc := range []struct {
		engine string
		wantID int
	}{
		{"MakeMKV", 0},
		{"MakeMKV+HandBrake", 0},
		{"HandBrake", 1},
	} {
		got, err := h.ScanTitles(context.Background(), drv, nil, &state.Profile{Engine: tc.engine}, testutil.NewRecordingSink())
		if err != nil {
			t.Fatalf("%s: ScanTitles: %v", tc.engine, err)
		}
		if len(got) != 1 || got[0].ID != tc.wantID {
			t.Errorf("%s: want title id %d, got %+v", tc.engine, tc.wantID, got)
		}
	}
}

func TestDVD_ScanTitles_FailureNotFollowedByDone(t *testing.T) {
	h := dvdvideo.New(dvdvideo.Deps{})
	sink := testutil.NewRecordingSink()
	if _, err := h.ScanTitles(context.Background(), &state.Drive{DevPath: "/dev/sr0"}, nil, &state.Profile{Engine: "MakeMKV"}, sink); err == nil {
		t.Fatal("want error with no scanner configured")
	}
	for _, ev := range sink.Events {
		if ev.Kind == testutil.EventDone {
			t.Errorf("failed scan must not emit step done; events=%+v", sink.Events)
		}
	}
}
