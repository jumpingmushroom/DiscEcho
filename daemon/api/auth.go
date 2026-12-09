package api

import (
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"strings"
)

// SessionCookieName is the cookie the webui holds after POST /api/auth.
const SessionCookieName = "discecho_session"

// SessionValue derives the cookie value from the token so the raw token never
// sits in the browser, and rotating the token invalidates old cookies.
func SessionValue(token string) string {
	m := hmac.New(sha256.New, []byte(token))
	m.Write([]byte("discecho-session"))
	return hex.EncodeToString(m.Sum(nil))
}

// authenticated checks Bearer first, then the session cookie. An empty Token
// means auth is disabled (the LAN-only default).
func (h *Handlers) authenticated(r *http.Request) (ok, viaCookie bool) {
	if h.Token == "" {
		return true, false
	}
	if hdr := r.Header.Get("Authorization"); strings.HasPrefix(hdr, "Bearer ") {
		tok := strings.TrimSpace(strings.TrimPrefix(hdr, "Bearer "))
		// Constant-time compare to avoid leaking token length / prefix
		// match progress through response timing.
		if subtle.ConstantTimeCompare([]byte(tok), []byte(h.Token)) == 1 {
			return true, false
		}
	}
	if c, err := r.Cookie(SessionCookieName); err == nil {
		if subtle.ConstantTimeCompare([]byte(c.Value), []byte(SessionValue(h.Token))) == 1 {
			return true, true
		}
	}
	return false, false
}

// Authenticate requires a valid Bearer token or session cookie when Token is
// non-empty. Cookie-authed mutations also need X-DiscEcho: SameSite ignores
// ports, so another app on the same host could otherwise ride the cookie.
func (h *Handlers) Authenticate(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ok, viaCookie := h.authenticated(r)
		if !ok {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		if viaCookie {
			switch r.Method {
			case http.MethodGet, http.MethodHead, http.MethodOptions:
			default:
				if r.Header.Get("X-DiscEcho") == "" {
					writeError(w, http.StatusForbidden, "missing X-DiscEcho header")
					return
				}
			}
		}
		next.ServeHTTP(w, r)
	})
}

// sessionCookie builds the session cookie; maxAge < 0 clears it. Secure only
// when the request arrived over TLS so plain-HTTP LAN installs still work.
func sessionCookie(r *http.Request, value string, maxAge int) *http.Cookie {
	return &http.Cookie{
		Name:     SessionCookieName,
		Value:    value,
		Path:     "/api",
		MaxAge:   maxAge,
		HttpOnly: true,
		SameSite: http.SameSiteStrictMode,
		Secure:   r.TLS != nil,
	}
}

// GetAuth reports whether auth is required and whether the caller passes it.
func (h *Handlers) GetAuth(w http.ResponseWriter, r *http.Request) {
	ok, _ := h.authenticated(r)
	writeJSON(w, http.StatusOK, map[string]bool{"required": h.Token != "", "authenticated": ok})
}

// PostAuth exchanges the token for the session cookie. The body is never logged.
func (h *Handlers) PostAuth(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Token string `json:"token"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4<<10) // unauthenticated endpoint
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	if h.Token == "" {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if body.Token == "" || subtle.ConstantTimeCompare([]byte(body.Token), []byte(h.Token)) != 1 {
		writeError(w, http.StatusUnauthorized, "invalid token")
		return
	}
	http.SetCookie(w, sessionCookie(r, SessionValue(h.Token), 90*24*60*60))
	w.WriteHeader(http.StatusNoContent)
}

// DeleteAuth clears the session cookie.
func (h *Handlers) DeleteAuth(w http.ResponseWriter, r *http.Request) {
	http.SetCookie(w, sessionCookie(r, "", -1))
	w.WriteHeader(http.StatusNoContent)
}
