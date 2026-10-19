package identify_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jumpingmushroom/DiscEcho/daemon/identify"
	"github.com/jumpingmushroom/DiscEcho/daemon/state"
)

func TestIGDBClient_TokenCached(t *testing.T) {
	var tokenCalls int32
	tokenSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&tokenCalls, 1)
		// The secret must travel in the form body, never the URL query
		// (query strings land in access logs).
		if r.URL.RawQuery != "" {
			t.Errorf("token request has non-empty query %q — secret must be in the body", r.URL.RawQuery)
		}
		_ = r.ParseForm()
		if got := r.PostFormValue("client_secret"); got != "secret-pqr" {
			t.Errorf("client_secret in body = %q, want secret-pqr", got)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"access_token": "test-token-abc",
			"expires_in":   3600,
			"token_type":   "bearer",
		})
	}))
	defer tokenSrv.Close()

	apiSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer test-token-abc" {
			t.Errorf("Authorization = %q", got)
		}
		if got := r.Header.Get("Client-ID"); got != "client-id-xyz" {
			t.Errorf("Client-ID = %q", got)
		}
		_, _ = w.Write([]byte(`[{"id":1,"name":"Sly 3"}]`))
	}))
	defer apiSrv.Close()

	c := identify.NewIGDBClient(identify.IGDBConfig{
		ClientID:     "client-id-xyz",
		ClientSecret: "secret-pqr",
		BaseURL:      apiSrv.URL,
		TokenURL:     tokenSrv.URL,
		MinInterval:  time.Millisecond,
	})

	for i := 0; i < 3; i++ {
		if _, err := c.SearchGames(context.Background(), "sly", state.DiscTypePS2); err != nil {
			t.Fatalf("SearchGames iter %d: %v", i, err)
		}
	}
	if got := atomic.LoadInt32(&tokenCalls); got != 1 {
		t.Errorf("token endpoint called %d times, want 1 (cached)", got)
	}
}

func TestIGDBClient_NotConfigured(t *testing.T) {
	c := identify.NewIGDBClient(identify.IGDBConfig{}) // empty client_id/secret
	if c.Configured() {
		t.Error("Configured() = true, want false for empty credentials")
	}
	_, err := c.SearchGames(context.Background(), "sly", state.DiscTypePS2)
	if err == nil {
		t.Error("SearchGames returned nil error with no credentials")
	}
}

func TestIGDBClient_SearchGames_CandidateMapping(t *testing.T) {
	apiSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body := mustReadAll(t, r.Body)
		// Apicalypse body should filter by PS2 platform (id 8).
		if !strings.Contains(body, "where platforms = (8)") {
			t.Errorf("body lacks PS2 platform filter: %s", body)
		}
		_, _ = w.Write([]byte(`[
			{"id":12345,"name":"Sly 3: Honor Among Thieves","first_release_date":1130630400,
			 "cover":{"url":"//images.igdb.com/igdb/image/upload/t_thumb/abc.jpg"}}
		]`))
	}))
	defer apiSrv.Close()

	tokenSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "tok", "expires_in": 3600})
	}))
	defer tokenSrv.Close()

	c := identify.NewIGDBClient(identify.IGDBConfig{
		ClientID: "x", ClientSecret: "y",
		BaseURL: apiSrv.URL, TokenURL: tokenSrv.URL,
		MinInterval: time.Millisecond,
	})

	cands, err := c.SearchGames(context.Background(), "sly 3", state.DiscTypePS2)
	if err != nil {
		t.Fatalf("SearchGames: %v", err)
	}
	if len(cands) != 1 {
		t.Fatalf("len(cands) = %d, want 1", len(cands))
	}
	got := cands[0]
	if got.Source != "IGDB" {
		t.Errorf("Source = %q", got.Source)
	}
	if got.Title != "Sly 3: Honor Among Thieves" {
		t.Errorf("Title = %q", got.Title)
	}
	if got.Year != 2005 {
		t.Errorf("Year = %d, want 2005 (1130630400 unix = 2005-10-30)", got.Year)
	}
	if got.Confidence != 25 {
		t.Errorf("Confidence = %d, want 25 (below batch auto-confirm threshold)", got.Confidence)
	}
	if got.IGDBID != 12345 {
		t.Errorf("IGDBID = %d", got.IGDBID)
	}
}

func TestIGDBClient_Reconfigure_ConcurrentWithSearch(t *testing.T) {
	// httptest server: responds slowly so the race window is wide enough
	// that the race detector will catch any unsynchronised access.
	var mu sync.Mutex
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		requests++
		mu.Unlock()
		time.Sleep(50 * time.Millisecond)
		switch r.URL.Path {
		case "/oauth2/token":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"access_token":"tok","expires_in":3600}`))
		default:
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`[]`))
		}
	}))
	defer server.Close()

	c := identify.NewIGDBClient(identify.IGDBConfig{
		ClientID: "a", ClientSecret: "b",
		BaseURL: server.URL, TokenURL: server.URL + "/oauth2/token",
		HTTPClient: server.Client(),
	})

	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		_, _ = c.SearchGames(context.Background(), "Q", state.DiscTypePSX)
	}()
	go func() {
		defer wg.Done()
		// Race Reconfigure against the in-flight search.
		time.Sleep(10 * time.Millisecond)
		c.Reconfigure(identify.IGDBConfig{
			ClientID: "c", ClientSecret: "d",
			BaseURL: server.URL, TokenURL: server.URL + "/oauth2/token",
			HTTPClient: server.Client(),
		})
	}()
	wg.Wait()
	// No assertion on requests — the point is `go test -race` not crashing.
}

func TestIGDBClient_GameDetails_Genres(t *testing.T) {
	apiSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body := mustReadAll(t, r.Body)
		if !strings.Contains(body, "genres.name") {
			t.Errorf("GameDetails body lacks genres.name field: %s", body)
		}
		_, _ = w.Write([]byte(`[
			{"id":12345,"name":"Gran Turismo","first_release_date":883612800,
			 "summary":"A racing sim.",
			 "cover":{"url":"//images.igdb.com/igdb/image/upload/t_thumb/abc.jpg"},
			 "platforms":[{"name":"PlayStation"}],
			 "genres":[{"name":"Racing"},{"name":"Simulator"}]}
		]`))
	}))
	defer apiSrv.Close()
	tokenSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "tok", "expires_in": 3600})
	}))
	defer tokenSrv.Close()

	c := identify.NewIGDBClient(identify.IGDBConfig{
		ClientID: "x", ClientSecret: "y",
		BaseURL: apiSrv.URL, TokenURL: tokenSrv.URL,
		MinInterval: time.Millisecond,
	})

	g, err := c.GameDetails(context.Background(), 12345)
	if err != nil {
		t.Fatalf("GameDetails: %v", err)
	}
	if len(g.Genres) != 2 || g.Genres[0] != "Racing" || g.Genres[1] != "Simulator" {
		t.Errorf("Genres = %v, want [Racing Simulator]", g.Genres)
	}
}

func TestIGDBClient_PlatformIDs_CDConsoles(t *testing.T) {
	// Each new CD console type must map to a platform ID and must not
	// produce "no platform mapping" from SearchGames.
	cases := []struct {
		dt   state.DiscType
		want int
	}{
		{state.DiscTypeSegaCD, 78},
		{state.DiscType3DO, 50},
		{state.DiscTypePCFX, 274},
		{state.DiscTypeJaguarCD, 410},
		{state.DiscTypeCDi, 117},
		{state.DiscTypePCECD, 150},
		{state.DiscTypeNeoCD, 136},
		{state.DiscTypeCD32, 114},
		{state.DiscTypeFMTowns, 118},
		{state.DiscTypePippin, 476},
	}

	for _, tc := range cases {
		tc := tc
		t.Run(string(tc.dt), func(t *testing.T) {
			// Verify the platform filter is in the Apicalypse body.
			wantFilter := fmt.Sprintf("where platforms = (%d)", tc.want)
			apiSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				body := mustReadAll(t, r.Body)
				if !strings.Contains(body, wantFilter) {
					t.Errorf("body lacks platform filter %q: %s", wantFilter, body)
				}
				_, _ = w.Write([]byte(`[]`))
			}))
			defer apiSrv.Close()
			tokenSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "tok", "expires_in": 3600})
			}))
			defer tokenSrv.Close()

			c := identify.NewIGDBClient(identify.IGDBConfig{
				ClientID: "x", ClientSecret: "y",
				BaseURL: apiSrv.URL, TokenURL: tokenSrv.URL,
				MinInterval: time.Millisecond,
			})

			_, err := c.SearchGames(context.Background(), "test", tc.dt)
			if err != nil {
				t.Errorf("SearchGames(%s): unexpected error: %v", tc.dt, err)
			}
		})
	}
}

func mustReadAll(t *testing.T, r interface{ Read(p []byte) (int, error) }) string {
	t.Helper()
	var sb strings.Builder
	buf := make([]byte, 4096)
	for {
		n, err := r.Read(buf)
		if n > 0 {
			sb.Write(buf[:n])
		}
		if err != nil {
			break
		}
	}
	return sb.String()
}

func TestIGDBClient_Reconfigure_SwapsCredentialsAndInvalidatesToken(t *testing.T) {
	// Capture every outbound request so we can assert on the credentials.
	var mu sync.Mutex
	var capturedClientIDs []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		// Token endpoint reads client_id from the form body.
		_ = r.ParseForm()
		if id := r.FormValue("client_id"); id != "" {
			capturedClientIDs = append(capturedClientIDs, id)
		}
		mu.Unlock()
		switch r.URL.Path {
		case "/oauth2/token":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"access_token":"tok","expires_in":3600}`))
		default:
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`[]`))
		}
	}))
	defer server.Close()

	c := identify.NewIGDBClient(identify.IGDBConfig{
		ClientID:     "first-id",
		ClientSecret: "first-secret",
		BaseURL:      server.URL,
		TokenURL:     server.URL + "/oauth2/token",
		HTTPClient:   server.Client(),
	})

	// Cause one token fetch with the first credentials.
	if _, err := c.SearchGames(context.Background(), "Q", state.DiscTypePSX); err != nil {
		t.Fatalf("first search: %v", err)
	}

	c.Reconfigure(identify.IGDBConfig{
		ClientID:     "second-id",
		ClientSecret: "second-secret",
		BaseURL:      server.URL,
		TokenURL:     server.URL + "/oauth2/token",
		HTTPClient:   server.Client(),
	})

	// Second call must re-authenticate against the token URL with the
	// new client_id (the cached token from the first call is gone).
	if _, err := c.SearchGames(context.Background(), "Q", state.DiscTypePSX); err != nil {
		t.Fatalf("second search: %v", err)
	}

	mu.Lock()
	defer mu.Unlock()
	if len(capturedClientIDs) < 2 {
		t.Fatalf("want at least 2 token requests, got %d (%v)", len(capturedClientIDs), capturedClientIDs)
	}
	if capturedClientIDs[0] != "first-id" {
		t.Errorf("first token request: client_id=%q want first-id", capturedClientIDs[0])
	}
	if capturedClientIDs[len(capturedClientIDs)-1] != "second-id" {
		t.Errorf("post-Reconfigure token request: client_id=%q want second-id", capturedClientIDs[len(capturedClientIDs)-1])
	}
}

// TestIGDBClient_RateLimit_ConcurrentCallersSpaced: concurrent callers
// must each reserve their own slot, so N calls take at least (N-1)
// intervals. Previously every waiter after the first slept the same
// single interval and then fired together.
func TestIGDBClient_RateLimit_ConcurrentCallersSpaced(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/oauth2/token" {
			_, _ = w.Write([]byte(`{"access_token":"tok","expires_in":3600}`))
			return
		}
		_, _ = w.Write([]byte(`[]`))
	}))
	defer server.Close()

	const n, interval = 4, 40 * time.Millisecond
	c := identify.NewIGDBClient(identify.IGDBConfig{
		ClientID: "a", ClientSecret: "b",
		BaseURL: server.URL, TokenURL: server.URL + "/oauth2/token",
		HTTPClient: server.Client(), MinInterval: interval,
	})
	start := time.Now()
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _ = c.SearchGames(context.Background(), "Q", state.DiscTypePSX)
		}()
	}
	wg.Wait()
	if elapsed := time.Since(start); elapsed < (n-1)*interval {
		t.Fatalf("%d concurrent calls took %v, want >= %v", n, elapsed, (n-1)*interval)
	}
}
