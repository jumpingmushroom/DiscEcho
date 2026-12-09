package api_test

import (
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
