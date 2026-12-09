package api_test

import (
	"bufio"
	"context"
	"crypto/tls"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jumpingmushroom/DiscEcho/daemon/api"
)

func TestAuth_AcceptsValidToken(t *testing.T) {
	h := &api.Handlers{Token: "secret"}
	mux := http.NewServeMux()
	mux.Handle("/api/protected", h.Authenticate(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})))

	req := httptest.NewRequest(http.MethodGet, "/api/protected", nil)
	req.Header.Set("Authorization", "Bearer secret")
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Errorf("got %d", w.Code)
	}
}

func TestAuth_RejectsBadToken(t *testing.T) {
	h := &api.Handlers{Token: "secret"}
	handler := h.Authenticate(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	for _, hdr := range []string{"", "Bearer wrong", "Basic xyz", "secret"} {
		req := httptest.NewRequest(http.MethodGet, "/api/x", nil)
		if hdr != "" {
			req.Header.Set("Authorization", hdr)
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		if w.Code != http.StatusUnauthorized {
			t.Errorf("hdr=%q: want 401, got %d", hdr, w.Code)
		}
	}
}

func TestAuth_EmptyTokenAllowsAll(t *testing.T) {
	// When Token is empty (development), middleware is a passthrough.
	h := &api.Handlers{Token: ""}
	handler := h.Authenticate(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	req := httptest.NewRequest(http.MethodGet, "/api/x", nil)
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Errorf("empty token should allow, got %d", w.Code)
	}
}

func authedHandler() (*api.Handlers, http.Handler) {
	h := &api.Handlers{Token: "secret"}
	return h, h.Authenticate(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
}

func doWithCookie(handler http.Handler, method, value string, hdr map[string]string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, "/api/x", nil)
	req.AddCookie(&http.Cookie{Name: api.SessionCookieName, Value: value})
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	return w
}

func TestAuth_CookieAllowsGet(t *testing.T) {
	_, handler := authedHandler()
	if w := doWithCookie(handler, http.MethodGet, api.SessionValue("secret"), nil); w.Code != http.StatusOK {
		t.Errorf("got %d", w.Code)
	}
}

func TestAuth_CookiePOSTWithoutHeaderIs403(t *testing.T) {
	_, handler := authedHandler()
	w := doWithCookie(handler, http.MethodPost, api.SessionValue("secret"), nil)
	if w.Code != http.StatusForbidden {
		t.Fatalf("got %d", w.Code)
	}
	if !strings.Contains(w.Body.String(), "missing X-DiscEcho header") {
		t.Errorf("body %q", w.Body.String())
	}
}

func TestAuth_CookieMutationWithHeaderPasses(t *testing.T) {
	_, handler := authedHandler()
	for _, m := range []string{http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete} {
		w := doWithCookie(handler, m, api.SessionValue("secret"), map[string]string{"X-DiscEcho": "1"})
		if w.Code != http.StatusOK {
			t.Errorf("%s: got %d", m, w.Code)
		}
	}
}

func TestAuth_BearerPOSTNeedsNoCSRFHeader(t *testing.T) {
	_, handler := authedHandler()
	req := httptest.NewRequest(http.MethodPost, "/api/x", nil)
	req.Header.Set("Authorization", "Bearer secret")
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Errorf("got %d", w.Code)
	}
}

func TestAuth_CookieFromOldTokenRejected(t *testing.T) {
	_, handler := authedHandler()
	if w := doWithCookie(handler, http.MethodGet, api.SessionValue("old"), nil); w.Code != http.StatusUnauthorized {
		t.Errorf("got %d", w.Code)
	}
}

func TestAuth_GarbageCookieRejected(t *testing.T) {
	_, handler := authedHandler()
	if w := doWithCookie(handler, http.MethodGet, "abc", nil); w.Code != http.StatusUnauthorized {
		t.Errorf("got %d", w.Code)
	}
}

func TestSessionValue_StableAndNotToken(t *testing.T) {
	v := api.SessionValue("secret")
	if v != api.SessionValue("secret") || len(v) != 64 || strings.Contains(v, "secret") {
		t.Errorf("bad value %q", v)
	}
	if v == api.SessionValue("secret2") {
		t.Error("different tokens must differ")
	}
}

func authRouter(t *testing.T, token string) (*api.Handlers, http.Handler) {
	t.Helper()
	h := apitestServer(t)
	h.Token = token
	return h, api.NewRouter(h, nil)
}

func doAuth(rt http.Handler, method, body string, mod func(*http.Request)) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, "/api/auth", strings.NewReader(body))
	if mod != nil {
		mod(req)
	}
	w := httptest.NewRecorder()
	rt.ServeHTTP(w, req)
	return w
}

func TestPostAuth_RightTokenSetsCookie(t *testing.T) {
	_, rt := authRouter(t, "secret")
	w := doAuth(rt, http.MethodPost, `{"token":"secret"}`, nil)
	if w.Code != http.StatusNoContent {
		t.Fatalf("got %d", w.Code)
	}
	cs := w.Result().Cookies()
	if len(cs) != 1 {
		t.Fatalf("want 1 cookie, got %d", len(cs))
	}
	c := cs[0]
	if c.Name != "discecho_session" || c.Value != api.SessionValue("secret") ||
		!c.HttpOnly || c.SameSite != http.SameSiteStrictMode || c.Path != "/api" ||
		c.MaxAge != 7776000 || c.Secure {
		t.Errorf("bad cookie: %+v", c)
	}
}

func TestPostAuth_SecureOnlyOverTLS(t *testing.T) {
	h := apitestServer(t)
	h.Token = "secret"
	req := httptest.NewRequest(http.MethodPost, "/api/auth", strings.NewReader(`{"token":"secret"}`))
	req.TLS = &tls.ConnectionState{}
	w := httptest.NewRecorder()
	h.PostAuth(w, req)
	cs := w.Result().Cookies()
	if len(cs) != 1 || !cs[0].Secure {
		t.Errorf("want Secure cookie, got %+v", cs)
	}
}

func TestPostAuth_WrongTokenIs401NoCookie(t *testing.T) {
	_, rt := authRouter(t, "secret")
	w := doAuth(rt, http.MethodPost, `{"token":"nope"}`, nil)
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("got %d", w.Code)
	}
	if strings.TrimSpace(w.Body.String()) != `{"error":"invalid token"}` {
		t.Errorf("body %q", w.Body.String())
	}
	if len(w.Result().Cookies()) != 0 {
		t.Error("unexpected cookie")
	}
}

func TestPostAuth_PaddedTokenRejected(t *testing.T) {
	_, rt := authRouter(t, "secret")
	w := doAuth(rt, http.MethodPost, `{"token":" secret\n"}`, nil)
	if w.Code != http.StatusUnauthorized {
		t.Errorf("got %d", w.Code)
	}
}

func TestPostAuth_EmptyOrMissingTokenIs401(t *testing.T) {
	_, rt := authRouter(t, "secret")
	for _, body := range []string{`{"token":""}`, `{}`} {
		if w := doAuth(rt, http.MethodPost, body, nil); w.Code != http.StatusUnauthorized {
			t.Errorf("%s: got %d", body, w.Code)
		}
	}
}

func TestPostAuth_BadJSONIs400(t *testing.T) {
	_, rt := authRouter(t, "secret")
	if w := doAuth(rt, http.MethodPost, `{`, nil); w.Code != http.StatusBadRequest {
		t.Errorf("got %d", w.Code)
	}
}

func TestPostAuth_OversizedBodyIs400NoCookie(t *testing.T) {
	_, rt := authRouter(t, "secret")
	w := doAuth(rt, http.MethodPost, `{"token":"`+strings.Repeat("a", 5<<10)+`"}`, nil)
	if w.Code != http.StatusBadRequest {
		t.Errorf("got %d", w.Code)
	}
	if len(w.Result().Cookies()) != 0 {
		t.Error("unexpected cookie")
	}
}

func TestPostAuth_NoTokenConfigured(t *testing.T) {
	_, rt := authRouter(t, "")
	w := doAuth(rt, http.MethodPost, `{"token":"x"}`, nil)
	if w.Code != http.StatusNoContent || len(w.Result().Cookies()) != 0 {
		t.Errorf("got %d cookies=%d", w.Code, len(w.Result().Cookies()))
	}
}

func TestGetAuth_States(t *testing.T) {
	cases := []struct {
		name        string
		token       string
		mod         func(*http.Request)
		req, authed bool
	}{
		{"no creds", "secret", nil, true, false},
		{"cookie", "secret", func(r *http.Request) {
			r.AddCookie(&http.Cookie{Name: "discecho_session", Value: api.SessionValue("secret")})
		}, true, true},
		{"bearer", "secret", func(r *http.Request) { r.Header.Set("Authorization", "Bearer secret") }, true, true},
		{"open", "", nil, false, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, rt := authRouter(t, tc.token)
			w := doAuth(rt, http.MethodGet, "", tc.mod)
			if w.Code != http.StatusOK {
				t.Fatalf("got %d", w.Code)
			}
			var got struct{ Required, Authenticated bool }
			if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
				t.Fatal(err)
			}
			if got.Required != tc.req || got.Authenticated != tc.authed {
				t.Errorf("got %+v", got)
			}
		})
	}
}

func TestDeleteAuth_ClearsCookie(t *testing.T) {
	_, rt := authRouter(t, "secret")
	w := doAuth(rt, http.MethodDelete, "", nil)
	cs := w.Result().Cookies()
	if w.Code != http.StatusNoContent || len(cs) != 1 {
		t.Fatalf("got %d cookies=%d", w.Code, len(cs))
	}
	if cs[0].Name != "discecho_session" || cs[0].MaxAge >= 0 || cs[0].Path != "/api" {
		t.Errorf("bad cookie %+v", cs[0])
	}
}

func TestRouter_CookieAuthorizesStateAndEvents(t *testing.T) {
	h, _ := authRouter(t, "secret")
	srv := httptest.NewServer(api.NewRouter(h, nil))
	defer srv.Close()
	cookie := &http.Cookie{Name: "discecho_session", Value: api.SessionValue("secret")}

	get := func(ctx context.Context, path string) *http.Response {
		req, _ := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL+path, nil)
		req.AddCookie(cookie)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		return resp
	}

	resp := get(context.Background(), "/api/state")
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Errorf("state: got %d", resp.StatusCode)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	resp = get(ctx, "/api/events")
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("events: got %d", resp.StatusCode)
	}
	if _, err := bufio.NewReader(resp.Body).ReadString('\n'); err != nil {
		t.Errorf("read first line: %v", err)
	}
	cancel()
}

func TestRouter_AuthRoutesArePublic(t *testing.T) {
	_, rt := authRouter(t, "secret")
	if w := doAuth(rt, http.MethodGet, "", nil); w.Code != http.StatusOK {
		t.Errorf("GET: %d", w.Code)
	}
	if w := doAuth(rt, http.MethodDelete, "", nil); w.Code != http.StatusNoContent {
		t.Errorf("DELETE: %d", w.Code)
	}
	w := doAuth(rt, http.MethodPost, `{"token":"bad"}`, nil)
	var body map[string]string
	if w.Code != http.StatusUnauthorized || json.Unmarshal(w.Body.Bytes(), &body) != nil || body["error"] != "invalid token" {
		t.Errorf("POST: %d %q", w.Code, w.Body.String())
	}
}
