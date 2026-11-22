package main

import (
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSessionStorageKeyHashesBearerToken(t *testing.T) {
	token := strings.Repeat("s", 43)
	sum := sha256.Sum256([]byte(token))
	want := "pulse:session:" + hex.EncodeToString(sum[:])
	if got := sessionKey(token); got != want || strings.Contains(got, token) {
		t.Fatalf("session key does not hash bearer token: %q", got)
	}
	if sessionKey(token) == sessionKey(strings.Repeat("t", 43)) {
		t.Fatal("different bearer tokens share key")
	}
}

func TestSessionMiddlewareRejectsInvalidCookieLengthBeforeStorage(t *testing.T) {
	for _, length := range []int{0, 1, 42, 44, 4096} {
		a := &AuthHandler{} // No Redis: malformed cookies must fail before storage access.
		h := a.Require(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Fatal("invalid cookie reached protected handler") }))
		r := httptest.NewRequest(http.MethodGet, "/", nil)
		r.AddCookie(&http.Cookie{Name: sessionCookie, Value: strings.Repeat("a", length)})
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != http.StatusUnauthorized {
			t.Errorf("length %d status=%d", length, w.Code)
		}
	}
}

func TestDecodeJSONRejectsOversizeOtherwiseValidBody(t *testing.T) {
	body := `{"email":"a"}` + strings.Repeat(" ", 8192)
	var value struct {
		Email string `json:"email"`
	}
	r := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(body))
	if err := decodeJSON(httptest.NewRecorder(), r, &value); err == nil {
		t.Fatal("oversize valid JSON body accepted")
	}
}

func TestCSRFFailsClosedWithoutSessionSecret(t *testing.T) {
	r := httptest.NewRequest(http.MethodPost, "/", nil)
	if validCSRF(r, Session{}) {
		t.Fatal("empty session and request tokens accepted")
	}
	r.Header.Set("X-CSRF-Token", "supplied")
	if validCSRF(r, Session{}) {
		t.Fatal("request token accepted without session secret")
	}
}

func TestLoginRejectsSimpleCrossSiteContentTypeBeforeStorage(t *testing.T) {
	a := &AuthHandler{}
	r := httptest.NewRequest(http.MethodPost, "http://monitor.example/auth/login", strings.NewReader(`{"email":"attacker@example.com","password":"long-password-123"}`))
	r.Header.Set("Content-Type", "text/plain")
	w := httptest.NewRecorder()
	a.Login(w, r)
	if w.Code != http.StatusUnsupportedMediaType {
		t.Fatalf("status=%d", w.Code)
	}
}

func TestLoginRejectsCrossOriginBeforeStorage(t *testing.T) {
	for _, origin := range []string{"https://attacker.example", "null", "http://monitor.example.evil", "http://user@monitor.example"} {
		t.Run(origin, func(t *testing.T) {
			a := &AuthHandler{}
			r := httptest.NewRequest(http.MethodPost, "http://monitor.example/auth/login", strings.NewReader(`{"email":"attacker@example.com","password":"long-password-123"}`))
			r.Header.Set("Content-Type", "application/json")
			r.Header.Set("Origin", origin)
			w := httptest.NewRecorder()
			a.Login(w, r)
			if w.Code != http.StatusForbidden {
				t.Fatalf("status=%d", w.Code)
			}
		})
	}
}
