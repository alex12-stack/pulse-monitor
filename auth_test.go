package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestPasswordHash(t *testing.T) {
	hash, err := hashPassword("a-long-password-123")
	if err != nil {
		t.Fatal(err)
	}
	if hash == "a-long-password-123" {
		t.Fatal("plaintext password")
	}
	ok, err := verifyPassword(hash, "a-long-password-123")
	if err != nil || !ok {
		t.Fatal("valid password rejected", err)
	}
	ok, err = verifyPassword(hash, "wrong-password")
	if err != nil || ok {
		t.Fatal("wrong password accepted", err)
	}
	for _, bad := range []string{"", "$argon2id$v=19$m=999999999,t=99,p=99$AAA$AAA", "$argon2id$v=19$m=65536,t=2,p=1$!$!"} {
		if _, err := verifyPassword(bad, "password"); err == nil {
			t.Fatal("bad hash accepted")
		}
	}
}
func TestDecodeJSONStrict(t *testing.T) {
	for _, body := range []string{`{"email":"a","unknown":1}`, `{"email":"a"} {}`, strings.Repeat("a", 9000)} {
		var v struct {
			Email string `json:"email"`
		}
		r := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(body))
		w := httptest.NewRecorder()
		if err := decodeJSON(w, r, &v); err == nil {
			t.Fatal("invalid JSON accepted")
		}
	}
}
func TestSessionMiddlewareRejectsMissingCookie(t *testing.T) {
	a := &AuthHandler{}
	called := false
	h := a.Require(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { called = true }))
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/monitors", nil))
	if w.Code != 401 || called {
		t.Fatal("unauthenticated request reached handler")
	}
}
func TestSessionCSRF(t *testing.T) {
	s := Session{CSRF: "secret"}
	r := httptest.NewRequest("POST", "/", nil)
	if validCSRF(r, s) {
		t.Fatal("missing token accepted")
	}
	r.Header.Set("X-CSRF-Token", "wrong")
	if validCSRF(r, s) {
		t.Fatal("wrong token accepted")
	}
	r.Header.Set("X-CSRF-Token", "secret")
	if !validCSRF(r, s) {
		t.Fatal("valid token rejected")
	}
}
func TestOwnerContext(t *testing.T) {
	ctx := withOwner(context.Background(), 42)
	if ownerID(ctx) != 42 || ownerID(context.Background()) != 0 {
		t.Fatal("owner context lost")
	}
}
