package drive

import "strings"

// Uevent is a parsed kernel uevent: action plus key/value properties.
type Uevent struct {
	Action     string
	DevPath    string
	Subsystem  string
	DevName    string
	DevType    string
	Properties map[string]string
}

// ParseUevent splits a uevent payload (newline- OR NUL-separated
// key=value lines) into a Uevent. The first line in real kernel
// payloads is the bare event header (e.g. "change@/devices/...");
// it is tolerated and ignored.
func ParseUevent(payload string) (Uevent, bool) {
	if payload == "" {
		return Uevent{}, false
	}
	// Normalise: kernel uses \x00 separators, tests use \n.
	payload = strings.ReplaceAll(payload, "\x00", "\n")
	props := make(map[string]string, 8)
	for _, line := range strings.Split(payload, "\n") {
		if line == "" || !strings.Contains(line, "=") {
			continue
		}
		k, v, _ := strings.Cut(line, "=")
		props[k] = v
	}
	return ueventFromProperties(props), true
}

// ueventFromProperties lifts the well-known keys out of a uevent's
// property map. Shared by ParseUevent and the netlink watcher so both
// decode identically.
func ueventFromProperties(props map[string]string) Uevent {
	ev := Uevent{Properties: props}
	for k, v := range props {
		switch k {
		case "ACTION":
			ev.Action = v
		case "DEVPATH":
			ev.DevPath = v
		case "SUBSYSTEM":
			ev.Subsystem = v
		case "DEVNAME":
			// udevd-style events include the "/dev/" prefix; kernel-style
			// events don't. Normalize so callers can always build the
			// node path as "/dev/" + DevName.
			ev.DevName = strings.TrimPrefix(v, "/dev/")
		case "DEVTYPE":
			ev.DevType = v
		}
	}
	return ev
}

// IsOpticalMediaChange reports whether the event represents a
// disc-insert/remove on an optical drive (ID_CDROM=1, SUBSYSTEM=block,
// DISK_MEDIA_CHANGE=1).
func (e Uevent) IsOpticalMediaChange() bool {
	if e.Subsystem != "block" {
		return false
	}
	if e.Properties["ID_CDROM"] != "1" {
		return false
	}
	if e.Properties["DISK_MEDIA_CHANGE"] != "1" {
		return false
	}
	return true
}

// HasMedia reports whether a disc is loaded for this media-change event.
// udev's cdrom_id builtin sets ID_CDROM_MEDIA=1 only when media is present;
// on eject the same media-change event omits the key. Callers use this to
// tell an insertion (classify the disc) from a removal (settle the drive
// idle) — both arrive as IsOpticalMediaChange events.
func (e Uevent) HasMedia() bool {
	return e.Properties["ID_CDROM_MEDIA"] == "1"
}
