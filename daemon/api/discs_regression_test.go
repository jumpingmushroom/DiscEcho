package api_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jumpingmushroom/DiscEcho/daemon/api"
	"github.com/jumpingmushroom/DiscEcho/daemon/identify"
	"github.com/jumpingmushroom/DiscEcho/daemon/pipelines"
	"github.com/jumpingmushroom/DiscEcho/daemon/state"
)

func postStart(h *api.Handlers, discID string, body []byte) *httptest.ResponseRecorder {
	r := chi.NewRouter()
	r.Post("/api/discs/{id}/start", h.StartDisc)
	req := httptest.NewRequest(http.MethodPost, "/api/discs/"+discID+"/start", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

// waitJobsTerminal drains stub jobs so the orchestrator cleanup doesn't race.
func waitJobsTerminal(t *testing.T, h *api.Handlers) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		active := false
		js, _ := h.Store.ListJobs(context.Background(), state.JobFilter{})
		for _, j := range js {
			if j.State != state.JobStateDone && j.State != state.JobStateFailed {
				active = true
			}
		}
		if !active {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// Regression: StartDisc replaced metadata_json with the picked candidate's
// extended blob (wiping scan results + IGDB enrichment), and the title_ids
// branch then rebuilt the blob from the stale disc copy, dropping the
// extended data it had just written.
func TestStartDisc_MergesMetadataBlob(t *testing.T) {
	reg := pipelines.NewRegistry()
	reg.Register(&stubDiscHandler{})
	h := apitestServerWithOrch(t, reg)
	h.TMDB = &fakeTMDBForAPI{movieDetails: identify.DiscMetadata{Director: "Jeff Tremaine"}}

	drv := seedDrive(t, h)
	prof := seedProfile(t, h)
	disc := seedDisc(t, h, drv.ID)
	ctx := context.Background()
	if err := h.Store.UpdateDiscCandidates(ctx, disc.ID, []state.Candidate{
		{Source: "TMDB", Title: "Jackass", Year: 2002, TMDBID: 1, MediaType: "movie"},
	}); err != nil {
		t.Fatal(err)
	}
	if err := h.Store.UpdateDiscMetadataBlob(ctx, disc.ID,
		`{"scan":{"titles":[{"id":1}]},"cover_url":"https://x/c.jpg"}`); err != nil {
		t.Fatal(err)
	}

	w := postStart(h, disc.ID, mustJSON(t, map[string]any{
		"profile_id": prof.ID, "candidate_index": 0, "title_ids": []int{1},
	}))
	if w.Code != http.StatusOK {
		t.Fatalf("status %d: %s", w.Code, w.Body.String())
	}
	waitJobsTerminal(t, h)

	got, err := h.Store.GetDisc(ctx, disc.ID)
	if err != nil {
		t.Fatal(err)
	}
	var blob map[string]any
	if err := json.Unmarshal([]byte(got.MetadataJSON), &blob); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"scan", "cover_url", "director", "selected_title_ids"} {
		if _, ok := blob[k]; !ok {
			t.Errorf("metadata_json missing %q: %s", k, got.MetadataJSON)
		}
	}
}

// freshIdentifyStub returns a fixed identify result with a metadata blob.
type freshIdentifyStub struct {
	stubDiscHandlerForType
	fresh *state.Disc
}

func (s *freshIdentifyStub) Identify(context.Context, *state.Drive) (*state.Disc, []state.Candidate, error) {
	return s.fresh, nil, nil
}

// Regression: SetDiscType (and forceReidentify, same tail) merged
// title/year/provider/id from the fresh identify but dropped its
// metadata_json and never triggered IGDB enrichment.
func TestSetDiscType_PersistsFreshBlobAndEnriches(t *testing.T) {
	reg := pipelines.NewRegistry()
	reg.Register(&freshIdentifyStub{
		stubDiscHandlerForType: stubDiscHandlerForType{dt: state.DiscTypePSX},
		fresh: &state.Disc{Type: state.DiscTypePSX, Title: "Game", MetadataID: "SLUS-00001",
			MetadataJSON: `{"system":"Sony PlayStation","serial":"SLUS-00001"}`},
	})
	h := apitestServer(t)
	h.Pipelines = reg
	type call struct {
		id    string
		dt    state.DiscType
		title string
	}
	enriched := make(chan call, 1)
	h.EnrichGameDisc = func(id string, dt state.DiscType, title string) { enriched <- call{id, dt, title} }

	drv := seedDrive(t, h)
	disc := seedDiscOfType(t, h, drv.ID, state.DiscTypeData)
	ctx := context.Background()
	if err := h.Store.UpdateDiscMetadataBlob(ctx, disc.ID, `{"scan":{"titles":[]}}`); err != nil {
		t.Fatal(err)
	}

	r := chi.NewRouter()
	r.Post("/api/discs/{id}/type", h.SetDiscType)
	req := httptest.NewRequest(http.MethodPost, "/api/discs/"+disc.ID+"/type",
		bytes.NewReader(mustJSON(t, map[string]any{"type": "PSX"})))
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("status %d: %s", w.Code, w.Body.String())
	}

	got, err := h.Store.GetDisc(ctx, disc.ID)
	if err != nil {
		t.Fatal(err)
	}
	var blob map[string]any
	if err := json.Unmarshal([]byte(got.MetadataJSON), &blob); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"scan", "system", "serial"} {
		if _, ok := blob[k]; !ok {
			t.Errorf("metadata_json missing %q: %s", k, got.MetadataJSON)
		}
	}
	select {
	case c := <-enriched:
		if c.id != disc.ID || c.dt != state.DiscTypePSX || c.title != "Game" {
			t.Errorf("enrich called with %+v", c)
		}
	case <-time.After(2 * time.Second):
		t.Error("IGDB enrichment not triggered")
	}
}

// scanningStub is a gated TitleScanner so ScanDisc can submit scan jobs.
type scanningStub struct{ stubDiscHandler }

func (s *scanningStub) ScanTitles(_ context.Context, _ *state.Drive, _ *state.Disc, _ *state.Profile, _ pipelines.EventSink) ([]pipelines.TitleInfo, error) {
	<-s.gate
	return nil, nil
}

// Regression: ScanDisc's active-job check wasn't serialized with
// StartDisc, so a racing Start + Scan could queue two drive-bound jobs.
func TestStartAndScanDisc_ConcurrentCreateOneJob(t *testing.T) {
	reg := pipelines.NewRegistry()
	stub := &scanningStub{stubDiscHandler{gate: make(chan struct{})}}
	reg.Register(stub)
	h := apitestServerWithOrch(t, reg)
	drv := seedDrive(t, h)
	prof := seedProfile(t, h)
	disc := seedDisc(t, h, drv.ID)

	r := chi.NewRouter()
	r.Post("/api/discs/{id}/start", h.StartDisc)
	r.Post("/api/discs/{id}/scan", h.ScanDisc)
	body := mustJSON(t, map[string]any{"profile_id": prof.ID, "candidate_index": -1})

	const n = 8
	var wg sync.WaitGroup
	release := make(chan struct{})
	for i := 0; i < n; i++ {
		path := "/start"
		if i%2 == 1 {
			path = "/scan"
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			req := httptest.NewRequest(http.MethodPost, "/api/discs/"+disc.ID+path, bytes.NewReader(body))
			<-release
			r.ServeHTTP(httptest.NewRecorder(), req)
		}()
	}
	close(release)
	wg.Wait()

	js, err := h.Store.ListJobs(context.Background(), state.JobFilter{})
	if err != nil {
		t.Fatal(err)
	}
	if len(js) != 1 {
		t.Errorf("want exactly 1 job from racing start+scan, got %d", len(js))
	}
	close(stub.gate)
	waitJobsTerminal(t, h)
}

// blockingRuntimeTMDB parks MovieRuntime until release is closed.
type blockingRuntimeTMDB struct {
	fakeTMDBForAPI
	entered chan struct{}
	release chan struct{}
}

func (b *blockingRuntimeTMDB) MovieRuntime(ctx context.Context, _ int) (int, error) {
	close(b.entered)
	select {
	case <-b.release:
	case <-ctx.Done():
	}
	return 0, nil
}

// Regression: startMu was held across TMDB calls, so one slow upstream
// blocked Start on every other disc/drive.
func TestStartDisc_SlowUpstreamDoesNotBlockOtherStarts(t *testing.T) {
	reg := pipelines.NewRegistry()
	reg.Register(&stubDiscHandler{})
	h := apitestServerWithOrch(t, reg)
	tm := &blockingRuntimeTMDB{entered: make(chan struct{}), release: make(chan struct{})}
	h.TMDB = tm

	drv := seedDrive(t, h)
	prof := seedProfile(t, h)
	slow := seedDisc(t, h, drv.ID)
	if err := h.Store.UpdateDiscCandidates(context.Background(), slow.ID, []state.Candidate{
		{Source: "TMDB", Title: "Slow", TMDBID: 1, MediaType: "movie"},
	}); err != nil {
		t.Fatal(err)
	}
	fast := seedDisc(t, h, drv.ID)

	slowDone := make(chan int)
	go func() {
		slowDone <- postStart(h, slow.ID, mustJSON(t, map[string]any{"profile_id": prof.ID, "candidate_index": 0})).Code
	}()
	<-tm.entered

	fastDone := make(chan int)
	go func() {
		fastDone <- postStart(h, fast.ID, mustJSON(t, map[string]any{"profile_id": prof.ID, "candidate_index": 0})).Code
	}()
	select {
	case code := <-fastDone:
		if code != http.StatusOK {
			t.Errorf("fast start status %d", code)
		}
	case <-time.After(5 * time.Second):
		t.Error("start on another disc blocked behind a slow TMDB call")
	}
	close(tm.release)
	if code := <-slowDone; code != http.StatusOK {
		t.Errorf("slow start status %d", code)
	}
	waitJobsTerminal(t, h)
}
