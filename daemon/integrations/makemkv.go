package integrations

import "github.com/jumpingmushroom/DiscEcho/daemon/settings"

// MakeMKVAdapter returns a Reconfigure that rewrites
// <dataDir>/settings.conf with the supplied beta_key (and mirrors it
// into the .MakeMKV/ subdirectory that makemkvcon actually loads).
// A set→empty transition (credential deleted) strips app_Key from those
// files; an empty key at boot leaves them alone so a key registered by
// hand survives restarts. Writer errors propagate so the API surface
// can return a 502 if the disk is read-only. The registry serialises
// Reconfigure calls, so prev needs no lock.
func MakeMKVAdapter(dataDir string) Reconfigure {
	prev := ""
	return func(creds map[string]string) error {
		key := creds["beta_key"]
		var err error
		if key == "" && prev != "" {
			err = settings.RemoveMakeMKVBetaKey(dataDir)
		} else {
			err = settings.WriteMakeMKVBetaKey(dataDir, key)
		}
		if err == nil {
			prev = key
		}
		return err
	}
}
