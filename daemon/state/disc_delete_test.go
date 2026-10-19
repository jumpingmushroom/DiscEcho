package state_test

import (
	"context"
	"testing"
)

func TestStore_DeleteDiscIfNoJobs(t *testing.T) {
	s := openStore(t)
	ctx := context.Background()
	drv := newDrive(t, s, "/dev/sr0")
	prof := newProfile(t, s, "CD-FLAC", "AUDIO_CD")

	orphan := newDisc(t, s, drv)
	ok, err := s.DeleteDiscIfNoJobs(ctx, orphan.ID)
	if err != nil || !ok {
		t.Fatalf("orphan: deleted=%v err=%v, want true", ok, err)
	}

	withJob := newDisc(t, s, drv)
	j := newJob(t, s, drv, prof, withJob)
	ok, err = s.DeleteDiscIfNoJobs(ctx, withJob.ID)
	if err != nil || ok {
		t.Fatalf("with job: deleted=%v err=%v, want false", ok, err)
	}
	// The job must survive (no cascade).
	if _, err := s.GetJob(ctx, j.ID); err != nil {
		t.Fatalf("job wiped: %v", err)
	}

	ok, err = s.DeleteDiscIfNoJobs(ctx, "missing")
	if err != nil || ok {
		t.Fatalf("missing: deleted=%v err=%v, want false", ok, err)
	}
}

func TestStore_DeleteOrphanDiscOnDrive(t *testing.T) {
	s := openStore(t)
	ctx := context.Background()
	drv := newDrive(t, s, "/dev/sr0")
	prof := newProfile(t, s, "CD-FLAC", "AUDIO_CD")

	kept := newDisc(t, s, drv)
	newJob(t, s, drv, prof, kept)
	orphan := newDisc(t, s, drv)

	got, err := s.DeleteOrphanDiscOnDrive(ctx, drv.ID)
	if err != nil || got != orphan.ID {
		t.Fatalf("got %q err=%v, want %q", got, err, orphan.ID)
	}
	if _, err := s.GetDisc(ctx, kept.ID); err != nil {
		t.Fatalf("disc with job history deleted: %v", err)
	}
	// Nothing left to drop.
	got, err = s.DeleteOrphanDiscOnDrive(ctx, drv.ID)
	if err != nil || got != "" {
		t.Fatalf("second call: got %q err=%v, want empty", got, err)
	}
	if got, err := s.DeleteOrphanDiscOnDrive(ctx, ""); err != nil || got != "" {
		t.Fatalf("empty drive id: got %q err=%v", got, err)
	}
}
