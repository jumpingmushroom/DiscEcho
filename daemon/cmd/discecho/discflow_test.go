package main

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/jumpingmushroom/DiscEcho/daemon/drive"
	"github.com/jumpingmushroom/DiscEcho/daemon/state"
)

func newDiscFlowTestStore(t *testing.T) *state.Store {
	t.Helper()
	dir := t.TempDir()
	db, err := state.Open(filepath.Join(dir, "t.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return state.NewStore(db)
}

// ejectUevent mirrors what udev emits when the tray is emptied: a real
// media-change (DISK_MEDIA_CHANGE=1, ID_CDROM=1) but with ID_CDROM_MEDIA
// absent because no disc is loaded.
func ejectUevent() drive.Uevent {
	return drive.Uevent{
		Action: "change", Subsystem: "block", DevName: "sr0",
		Properties: map[string]string{
			"SUBSYSTEM": "block", "ID_CDROM": "1",
			"DISK_MEDIA_CHANGE": "1", "DEVNAME": "sr0",
		},
	}
}

// Ejecting a disc fires a media-change uevent that carries no media. The
// daemon must settle the drive to idle and clear any stale error — not run
// classify against an empty tray (which fails with "cd-info: exit status 1"
// and used to flip the drive into the Error state).
func TestDiscFlow_Eject_SettlesIdleAndClearsError(t *testing.T) {
	store := newDiscFlowTestStore(t)
	ctx := context.Background()
	drv := &state.Drive{DevPath: "/dev/sr0", Model: "X", Bus: "sr0", State: state.DriveStateError, LastSeenAt: time.Now()}
	if err := store.UpsertDrive(ctx, drv); err != nil {
		t.Fatal(err)
	}
	if err := store.UpdateDriveLastError(ctx, drv.ID, "cd-info: exit status 1"); err != nil {
		t.Fatal(err)
	}

	df := &discFlow{store: store, bc: state.NewBroadcaster(), identifyDur: 5 * time.Second}
	df.handle(ejectUevent())

	got, err := store.GetDrive(ctx, drv.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.State != state.DriveStateIdle {
		t.Errorf("state = %q, want idle", got.State)
	}
	if got.LastError != "" {
		t.Errorf("last_error = %q, want cleared", got.LastError)
	}
}

// Physical eject (drive-button press) fires the same media-change uevent
// as the API eject path; the discflow handler must also drop the orphan
// awaiting-decision disc bound to the drive so the dashboard's computed
// Drive.CurrentDiscID stops resolving to a phantom card.
func TestDiscFlow_Eject_DropsOrphanDiscOnDrive(t *testing.T) {
	store := newDiscFlowTestStore(t)
	ctx := context.Background()
	drv := &state.Drive{DevPath: "/dev/sr0", Model: "X", Bus: "sr0", State: state.DriveStateIdle, LastSeenAt: time.Now()}
	if err := store.UpsertDrive(ctx, drv); err != nil {
		t.Fatal(err)
	}
	disc := &state.Disc{DriveID: drv.ID, Type: state.DiscTypeAudioCD, Title: "Orphan"}
	if err := store.CreateDisc(ctx, disc); err != nil {
		t.Fatal(err)
	}

	bc := state.NewBroadcaster()
	t.Cleanup(bc.Close)
	ch, cancel := bc.Subscribe(8)
	defer cancel()
	df := &discFlow{store: store, bc: bc, identifyDur: 5 * time.Second}
	df.handle(ejectUevent())

	if _, err := store.GetDisc(ctx, disc.ID); err == nil {
		t.Errorf("orphan disc still present after eject")
	}

	var sawDelete bool
	deadline := time.After(200 * time.Millisecond)
loop:
	for {
		select {
		case ev, ok := <-ch:
			if !ok {
				break loop
			}
			if ev.Name == "disc.deleted" {
				sawDelete = true
				break loop
			}
		case <-deadline:
			break loop
		}
	}
	if !sawDelete {
		t.Errorf("no disc.deleted broadcast for orphan disc on eject")
	}
}

type failingClassifier struct{}

func (failingClassifier) Classify(context.Context, string) (state.DiscType, error) {
	return "", errors.New("cd-info: exit status 1")
}

// Regression: failure paths after the `identifying` announcement released
// the drive in the DB but never published drive.changed, so the dashboard
// kept showing "Identifying…" until a reload.
func TestDiscFlow_ClassifyFailurePublishesDriveChanged(t *testing.T) {
	store := newDiscFlowTestStore(t)
	ctx := context.Background()
	drv := &state.Drive{DevPath: "/dev/sr0", Model: "X", Bus: "sr0", State: state.DriveStateIdle, LastSeenAt: time.Now()}
	if err := store.UpsertDrive(ctx, drv); err != nil {
		t.Fatal(err)
	}
	bc := state.NewBroadcaster()
	t.Cleanup(bc.Close)
	ch, cancel := bc.Subscribe(8)
	defer cancel()
	df := &discFlow{store: store, bc: bc, classifier: failingClassifier{}, identifyDur: 5 * time.Second}
	df.HandleManual("sr0")

	var states []string
	for {
		select {
		case ev := <-ch:
			if ev.Name != "drive.changed" {
				continue
			}
			p, _ := ev.Payload.(map[string]any)
			s, _ := p["state"].(string)
			states = append(states, s)
			if s == string(state.DriveStateError) {
				return
			}
		case <-time.After(time.Second):
			t.Fatalf("no drive.changed{error} after classify failure; saw %v", states)
		}
	}
}
