package api_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jumpingmushroom/DiscEcho/daemon/api"
	"github.com/jumpingmushroom/DiscEcho/daemon/state"
)

func TestListJobs_Empty(t *testing.T) {
	h := apitestServer(t)
	req := httptest.NewRequest(http.MethodGet, "/api/jobs", nil)
	w := httptest.NewRecorder()
	h.ListJobs(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("status %d", w.Code)
	}
	if got := w.Body.String(); got != "null\n" && got != "[]\n" {
		t.Errorf("body=%q", got)
	}
}

func TestListJobs_FilterByState(t *testing.T) {
	h := apitestServer(t)
	drv := seedDrive(t, h)
	prof := seedProfile(t, h)
	disc := seedDisc(t, h, drv.ID)
	j := &state.Job{
		DiscID: disc.ID, DriveID: drv.ID, ProfileID: prof.ID,
		State: state.JobStateQueued,
	}
	if err := h.Store.CreateJob(context.Background(), j); err != nil {
		t.Fatal(err)
	}

	req := httptest.NewRequest(http.MethodGet, "/api/jobs?state=queued", nil)
	w := httptest.NewRecorder()
	h.ListJobs(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("status %d", w.Code)
	}
	var jobs []state.Job
	if err := json.Unmarshal(w.Body.Bytes(), &jobs); err != nil {
		t.Fatal(err)
	}
	if len(jobs) != 1 {
		t.Errorf("count: %d", len(jobs))
	}

	// Filter that excludes
	req2 := httptest.NewRequest(http.MethodGet, "/api/jobs?state=done", nil)
	w2 := httptest.NewRecorder()
	h.ListJobs(w2, req2)
	if w2.Code != http.StatusOK {
		t.Fatalf("status %d", w2.Code)
	}
	var jobs2 []state.Job
	if err := json.Unmarshal(w2.Body.Bytes(), &jobs2); err != nil {
		t.Fatal(err)
	}
	if len(jobs2) != 0 {
		t.Errorf("count: %d", len(jobs2))
	}
}

func TestGetJob_OK(t *testing.T) {
	h := apitestServer(t)
	drv := seedDrive(t, h)
	prof := seedProfile(t, h)
	disc := seedDisc(t, h, drv.ID)
	j := &state.Job{DiscID: disc.ID, DriveID: drv.ID, ProfileID: prof.ID}
	if err := h.Store.CreateJob(context.Background(), j); err != nil {
		t.Fatal(err)
	}

	r := chi.NewRouter()
	r.Get("/api/jobs/{id}", h.GetJob)

	req := httptest.NewRequest(http.MethodGet, "/api/jobs/"+j.ID, nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("status %d", w.Code)
	}
	var got api.JobDetail
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.Job.ID != j.ID {
		t.Errorf("job id: got %s want %s", got.Job.ID, j.ID)
	}
	if len(got.Job.Steps) != 8 {
		t.Errorf("steps: %d", len(got.Job.Steps))
	}
	if got.Disc.ID != disc.ID {
		t.Errorf("disc id: got %s want %s", got.Disc.ID, disc.ID)
	}
}

func TestGetJob_NotFound(t *testing.T) {
	h := apitestServer(t)
	r := chi.NewRouter()
	r.Get("/api/jobs/{id}", h.GetJob)

	req := httptest.NewRequest(http.MethodGet, "/api/jobs/nope", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusNotFound {
		t.Errorf("status %d", w.Code)
	}
}

func TestListJobLogs_FiltersByStep(t *testing.T) {
	h := apitestServer(t)
	drv := seedDrive(t, h)
	prof := seedProfile(t, h)
	disc := seedDisc(t, h, drv.ID)
	j := &state.Job{DiscID: disc.ID, DriveID: drv.ID, ProfileID: prof.ID}
	ctx := context.Background()
	if err := h.Store.CreateJob(ctx, j); err != nil {
		t.Fatal(err)
	}

	now := time.Now()
	lines := []state.LogLine{
		{JobID: j.ID, T: now, Step: state.StepRip, Level: state.LogLevelInfo, Message: "r1"},
		{JobID: j.ID, T: now.Add(time.Millisecond), Step: state.StepRip, Level: state.LogLevelInfo, Message: "r2"},
		{JobID: j.ID, T: now.Add(2 * time.Millisecond), Step: state.StepTranscode, Level: state.LogLevelInfo, Message: "t1"},
	}
	for _, l := range lines {
		if err := h.Store.AppendLogLine(ctx, l); err != nil {
			t.Fatal(err)
		}
	}

	r := chi.NewRouter()
	r.Get("/api/jobs/{id}/logs", h.ListJobLogs)

	req := httptest.NewRequest(http.MethodGet, "/api/jobs/"+j.ID+"/logs?step=rip", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("status %d", w.Code)
	}
	var got api.JobLogsResponse
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.Total != 2 || len(got.Lines) != 2 {
		t.Errorf("rip filter: total=%d len=%d", got.Total, len(got.Lines))
	}
	if got.Lines[0].Message != "r1" || got.Lines[1].Message != "r2" {
		t.Errorf("rip order: %+v", got.Lines)
	}

	// No filter returns everything, oldest first.
	req2 := httptest.NewRequest(http.MethodGet, "/api/jobs/"+j.ID+"/logs", nil)
	w2 := httptest.NewRecorder()
	r.ServeHTTP(w2, req2)
	var all api.JobLogsResponse
	if err := json.Unmarshal(w2.Body.Bytes(), &all); err != nil {
		t.Fatal(err)
	}
	if all.Total != 3 || len(all.Lines) != 3 {
		t.Errorf("unfiltered: total=%d len=%d", all.Total, len(all.Lines))
	}
}

func TestListJobLogs_NotFound(t *testing.T) {
	h := apitestServer(t)
	r := chi.NewRouter()
	r.Get("/api/jobs/{id}/logs", h.ListJobLogs)

	req := httptest.NewRequest(http.MethodGet, "/api/jobs/nope/logs", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusNotFound {
		t.Errorf("status %d", w.Code)
	}
}

// Regression: the response echoed the requested limit even though the
// store caps a page at 2000 lines.
func TestListJobLogs_ReportsEffectiveLimit(t *testing.T) {
	h := apitestServer(t)
	drv := seedDrive(t, h)
	prof := seedProfile(t, h)
	disc := seedDisc(t, h, drv.ID)
	j := &state.Job{DiscID: disc.ID, DriveID: drv.ID, ProfileID: prof.ID}
	if err := h.Store.CreateJob(context.Background(), j); err != nil {
		t.Fatal(err)
	}
	r := chi.NewRouter()
	r.Get("/api/jobs/{id}/logs", h.ListJobLogs)

	req := httptest.NewRequest(http.MethodGet, "/api/jobs/"+j.ID+"/logs?limit=999999", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	var resp api.JobLogsResponse
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if resp.Limit != 2000 {
		t.Errorf("limit = %d, want 2000 (store cap)", resp.Limit)
	}
}

func TestDeleteJob_TerminalSucceedsAndPrunesOrphanDisc(t *testing.T) {
	h := apitestServer(t)
	drv := seedDrive(t, h)
	prof := seedProfile(t, h)
	disc := seedDisc(t, h, drv.ID)
	ctx := context.Background()
	// Seed a second, newer disc on the same drive so the disc under
	// test is no longer the drive's most-recent — i.e. it counts as
	// "ejected" and the orphan-delete is allowed to fire.
	newer := &state.Disc{
		DriveID: drv.ID, Type: state.DiscTypeAudioCD, Title: "newer",
		CreatedAt: disc.CreatedAt.Add(time.Second),
	}
	if err := h.Store.CreateDisc(ctx, newer); err != nil {
		t.Fatal(err)
	}
	j := &state.Job{
		DiscID: disc.ID, DriveID: drv.ID, ProfileID: prof.ID,
		State: state.JobStateDone,
	}
	if err := h.Store.CreateJob(ctx, j); err != nil {
		t.Fatal(err)
	}
	if err := h.Store.UpdateJobState(ctx, j.ID, state.JobStateDone, ""); err != nil {
		t.Fatal(err)
	}

	r := chi.NewRouter()
	r.Delete("/api/jobs/{id}", h.DeleteJob)

	req := httptest.NewRequest(http.MethodDelete, "/api/jobs/"+j.ID, nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusNoContent {
		t.Fatalf("status %d body=%s", w.Code, w.Body.String())
	}

	if _, err := h.Store.GetJob(ctx, j.ID); err == nil {
		t.Errorf("job still exists after delete")
	}
	if _, err := h.Store.GetDisc(ctx, disc.ID); err == nil {
		t.Errorf("orphan disc still exists after delete")
	}
}

// Deleting the last job for a disc that's still the drive's most-recent
// (proxy for "physically still inserted") must keep the disc row so the
// dashboard's awaiting-decision card and a follow-up /start don't 404.
func TestDeleteJob_KeepsDiscWhenStillInDrive(t *testing.T) {
	h := apitestServer(t)
	drv := seedDrive(t, h)
	prof := seedProfile(t, h)
	disc := seedDisc(t, h, drv.ID)
	j := &state.Job{
		DiscID: disc.ID, DriveID: drv.ID, ProfileID: prof.ID,
		State: state.JobStateFailed,
	}
	ctx := context.Background()
	if err := h.Store.CreateJob(ctx, j); err != nil {
		t.Fatal(err)
	}
	if err := h.Store.UpdateJobState(ctx, j.ID, state.JobStateFailed, "boom"); err != nil {
		t.Fatal(err)
	}

	r := chi.NewRouter()
	r.Delete("/api/jobs/{id}", h.DeleteJob)

	req := httptest.NewRequest(http.MethodDelete, "/api/jobs/"+j.ID, nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusNoContent {
		t.Fatalf("status %d body=%s", w.Code, w.Body.String())
	}

	if _, err := h.Store.GetJob(ctx, j.ID); err == nil {
		t.Errorf("job still exists after delete")
	}
	if _, err := h.Store.GetDisc(ctx, disc.ID); err != nil {
		t.Errorf("disc should be preserved (still in drive), got err: %v", err)
	}
}

func TestDeleteJob_RunningReturnsConflict(t *testing.T) {
	h := apitestServer(t)
	drv := seedDrive(t, h)
	prof := seedProfile(t, h)
	disc := seedDisc(t, h, drv.ID)
	j := &state.Job{DiscID: disc.ID, DriveID: drv.ID, ProfileID: prof.ID}
	ctx := context.Background()
	if err := h.Store.CreateJob(ctx, j); err != nil {
		t.Fatal(err)
	}
	if err := h.Store.UpdateJobState(ctx, j.ID, state.JobStateRunning, ""); err != nil {
		t.Fatal(err)
	}

	r := chi.NewRouter()
	r.Delete("/api/jobs/{id}", h.DeleteJob)

	req := httptest.NewRequest(http.MethodDelete, "/api/jobs/"+j.ID, nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusConflict {
		t.Errorf("status %d body=%s", w.Code, w.Body.String())
	}
}

// A done rip whose transcode child is still queued must not be deletable:
// the parent_job_id cascade would silently delete the child.
func TestDeleteJob_ParentWithQueuedChildReturnsConflict(t *testing.T) {
	h := apitestServer(t)
	drv := seedDrive(t, h)
	prof := seedProfile(t, h)
	disc := seedDisc(t, h, drv.ID)
	ctx := context.Background()
	parent := &state.Job{DiscID: disc.ID, DriveID: drv.ID, ProfileID: prof.ID}
	if err := h.Store.CreateJob(ctx, parent); err != nil {
		t.Fatal(err)
	}
	if err := h.Store.UpdateJobState(ctx, parent.ID, state.JobStateDone, ""); err != nil {
		t.Fatal(err)
	}
	child := &state.Job{DiscID: disc.ID, ProfileID: prof.ID,
		Kind: state.JobKindTranscode, ParentJobID: parent.ID}
	if err := h.Store.CreateJob(ctx, child); err != nil {
		t.Fatal(err)
	}

	r := chi.NewRouter()
	r.Delete("/api/jobs/{id}", h.DeleteJob)
	req := httptest.NewRequest(http.MethodDelete, "/api/jobs/"+parent.ID, nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusConflict {
		t.Fatalf("status %d body=%s", w.Code, w.Body.String())
	}
	if _, err := h.Store.GetJob(ctx, child.ID); err != nil {
		t.Errorf("child job should survive: %v", err)
	}
}

func TestDeleteJob_NotFound(t *testing.T) {
	h := apitestServer(t)
	r := chi.NewRouter()
	r.Delete("/api/jobs/{id}", h.DeleteJob)

	req := httptest.NewRequest(http.MethodDelete, "/api/jobs/nope", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusNotFound {
		t.Errorf("status %d", w.Code)
	}
}

// TestRetryTranscode_FailurePaths covers every validation branch on
// the retry endpoint without needing a wired Compute pool. The happy
// path is exercised by the Unraid production smoke (local container
// has no optical drive).
func TestRetryTranscode_FailurePaths(t *testing.T) {
	h := apitestServer(t)
	r := chi.NewRouter()
	r.Post("/api/jobs/{id}/retry-transcode", h.RetryTranscode)

	drv := seedDrive(t, h)
	prof := seedProfile(t, h)
	disc := seedDisc(t, h, drv.ID)
	ctx := context.Background()

	// 404 — unknown ID.
	{
		req := httptest.NewRequest(http.MethodPost, "/api/jobs/nope/retry-transcode", nil)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != http.StatusNotFound {
			t.Errorf("404 want, got %d body=%s", w.Code, w.Body.String())
		}
	}

	// 422 — rip-kind job, not a transcode.
	ripJob := &state.Job{
		DiscID: disc.ID, DriveID: drv.ID, ProfileID: prof.ID,
		Kind: state.JobKindRip, State: state.JobStateFailed,
	}
	if err := h.Store.CreateJob(ctx, ripJob); err != nil {
		t.Fatal(err)
	}
	{
		req := httptest.NewRequest(http.MethodPost, "/api/jobs/"+ripJob.ID+"/retry-transcode", nil)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != http.StatusUnprocessableEntity {
			t.Errorf("422 want, got %d body=%s", w.Code, w.Body.String())
		}
	}

	// 409 — transcode-kind in a non-retryable state (done).
	doneTrans := &state.Job{
		DiscID: disc.ID, ProfileID: prof.ID,
		Kind: state.JobKindTranscode, ParentJobID: ripJob.ID,
		SpoolPath: "/tmp/whatever", State: state.JobStateDone,
	}
	if err := h.Store.CreateJob(ctx, doneTrans); err != nil {
		t.Fatal(err)
	}
	{
		req := httptest.NewRequest(http.MethodPost, "/api/jobs/"+doneTrans.ID+"/retry-transcode", nil)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != http.StatusConflict {
			t.Errorf("409 want, got %d body=%s", w.Code, w.Body.String())
		}
	}

	// 422 — failed transcode with empty spool_path.
	noSpool := &state.Job{
		DiscID: disc.ID, ProfileID: prof.ID,
		Kind: state.JobKindTranscode, ParentJobID: ripJob.ID,
		SpoolPath: "", State: state.JobStateFailed,
	}
	if err := h.Store.CreateJob(ctx, noSpool); err != nil {
		t.Fatal(err)
	}
	{
		req := httptest.NewRequest(http.MethodPost, "/api/jobs/"+noSpool.ID+"/retry-transcode", nil)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != http.StatusUnprocessableEntity {
			t.Errorf("422 want (no spool), got %d body=%s", w.Code, w.Body.String())
		}
	}

	// 410 — failed transcode whose spool dir no longer exists.
	goneSpool := &state.Job{
		DiscID: disc.ID, ProfileID: prof.ID,
		Kind: state.JobKindTranscode, ParentJobID: ripJob.ID,
		SpoolPath: "/nonexistent/spool/path/" + ripJob.ID, State: state.JobStateFailed,
	}
	if err := h.Store.CreateJob(ctx, goneSpool); err != nil {
		t.Fatal(err)
	}
	{
		req := httptest.NewRequest(http.MethodPost, "/api/jobs/"+goneSpool.ID+"/retry-transcode", nil)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != http.StatusGone {
			t.Errorf("410 want (spool gone), got %d body=%s", w.Code, w.Body.String())
		}
	}
}
