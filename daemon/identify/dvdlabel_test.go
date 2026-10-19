package identify_test

import (
	"sync"
	"testing"

	"github.com/jumpingmushroom/DiscEcho/daemon/identify"
)

func TestNormaliseDVDLabel(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want string
	}{
		{"underscore-separated movie", "BLADE_RUNNER_2049", "Blade Runner 2049"},
		{"dot-separated", "FRIENDS.S03.D2", "Friends S03 D2"},
		{"multiple spaces", "  multiple   spaces  ", "Multiple Spaces"},
		{"mixed case kept lowercase", "Some Movie", "Some Movie"},
		{"DVD_VIDEO is garbage", "DVD_VIDEO", ""},
		{"DVD VIDEO is garbage", "DVD VIDEO", ""},
		{"DVDVIDEO is garbage", "DVDVIDEO", ""},
		{"too short", "X", ""},
		{"3 chars too short", "FOO", ""},
		{"4 chars borderline ok", "ARGO", "Argo"},
		{"empty", "", ""},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := identify.NormaliseDVDLabel(tc.in)
			if got != tc.want {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}
}

// TestNormaliseDVDLabel_Concurrent guards against sharing a stateful
// cases.Caser across goroutines; run under -race.
func TestNormaliseDVDLabel_Concurrent(t *testing.T) {
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 50; j++ {
				if got := identify.NormaliseDVDLabel("BLADE_RUNNER_2049"); got != "Blade Runner 2049" {
					t.Errorf("got %q", got)
					return
				}
			}
		}()
	}
	wg.Wait()
}
