package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"mime"
	"net"
	"net/http"
	"net/mail"
	"net/url"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"
	"golang.org/x/crypto/argon2"
)

// Fixed, versioned Argon2id parameters prevent stored encodings from choosing unbounded work.
const passwordPrefix = "$argon2id$v=19$m=65536,t=2,p=1$"
const sessionTTL = 24 * time.Hour
const sessionCookie = "pulse_session"

type ownerContextKey struct{}

func withOwner(ctx context.Context, id int64) context.Context {
	return context.WithValue(ctx, ownerContextKey{}, id)
}
func ownerID(ctx context.Context) int64 { id, _ := ctx.Value(ownerContextKey{}).(int64); return id }
func randomToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}
func hashPassword(password string) (string, error) {
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	key := argon2.IDKey([]byte(password), salt, 2, 64*1024, 1, 32)
	return passwordPrefix + base64.RawStdEncoding.EncodeToString(salt) + "$" + base64.RawStdEncoding.EncodeToString(key), nil
}
func verifyPassword(encoded, password string) (bool, error) {
	if !strings.HasPrefix(encoded, passwordPrefix) {
		return false, errors.New("unsupported password encoding")
	}
	parts := strings.Split(strings.TrimPrefix(encoded, passwordPrefix), "$")
	if len(parts) != 2 {
		return false, errors.New("invalid password encoding")
	}
	salt, err := base64.RawStdEncoding.DecodeString(parts[0])
	if err != nil || len(salt) != 16 {
		return false, errors.New("invalid salt")
	}
	want, err := base64.RawStdEncoding.DecodeString(parts[1])
	if err != nil || len(want) != 32 {
		return false, errors.New("invalid password hash")
	}
	got := argon2.IDKey([]byte(password), salt, 2, 64*1024, 1, 32)
	return subtle.ConstantTimeCompare(got, want) == 1, nil
}
func decodeJSON(w http.ResponseWriter, r *http.Request, out any) error {
	r.Body = http.MaxBytesReader(w, r.Body, 8192)
	d := json.NewDecoder(r.Body)
	d.DisallowUnknownFields()
	if err := d.Decode(out); err != nil {
		return err
	}
	if err := d.Decode(new(any)); err != io.EOF {
		return errors.New("expected one JSON value")
	}
	return nil
}
func respondJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(v); err != nil {
		slog.Error("encode HTTP response", "error", err)
	}
}

type User struct {
	ID    int64  `json:"id"`
	Email string `json:"email"`
}
type Session struct {
	User User   `json:"user"`
	CSRF string `json:"csrf_token"`
}
type sessionContextKey struct{}
type AuthHandler struct {
	pool          *pgxpool.Pool
	redis         *redis.Client
	secure        bool
	passwordSlots chan struct{}
}

func NewAuthHandler(pool *pgxpool.Pool, client *redis.Client, secure bool) *AuthHandler {
	return &AuthHandler{pool: pool, redis: client, secure: secure, passwordSlots: make(chan struct{}, 2)}
}
func sessionKey(token string) string {
	sum := sha256.Sum256([]byte(token))
	return "pulse:session:" + hex.EncodeToString(sum[:])
}
func (a *AuthHandler) credentials(w http.ResponseWriter, r *http.Request) (string, string, bool) {
	mediaType, _, mediaErr := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if mediaErr != nil || mediaType != "application/json" {
		http.Error(w, "application/json required", 415)
		return "", "", false
	}
	if origin := r.Header.Get("Origin"); origin != "" {
		u, err := url.Parse(origin)
		scheme := "http"
		if r.TLS != nil || a.secure {
			scheme = "https"
		}
		if err != nil || u.Scheme != scheme || u.Host != r.Host || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" {
			http.Error(w, "cross-origin authentication rejected", 403)
			return "", "", false
		}
	}
	var v struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}
	if err := decodeJSON(w, r, &v); err != nil {
		http.Error(w, "invalid JSON", 400)
		return "", "", false
	}
	email := strings.ToLower(strings.TrimSpace(v.Email))
	parsed, err := mail.ParseAddress(email)
	if err != nil || parsed.Address != email || len(email) > 254 || len(v.Password) < 12 || len(v.Password) > 128 {
		http.Error(w, "valid email and password of 12–128 bytes required", 400)
		return "", "", false
	}
	return email, v.Password, true
}
func (a *AuthHandler) acquirePassword(w http.ResponseWriter) bool {
	select {
	case a.passwordSlots <- struct{}{}:
		return true
	default:
		http.Error(w, "authentication busy; retry later", 429)
		return false
	}
}
func (a *AuthHandler) Register(w http.ResponseWriter, r *http.Request) {
	email, password, ok := a.credentials(w, r)
	if !ok {
		return
	}
	if !a.allowAuthAttempt(w, r) {
		return
	}
	if !a.acquirePassword(w) {
		return
	}
	defer func() { <-a.passwordSlots }()
	hash, err := hashPassword(password)
	if err != nil {
		http.Error(w, "internal server error", 500)
		return
	}
	var u User
	err = a.pool.QueryRow(r.Context(), "INSERT INTO users(email,password_hash) VALUES($1,$2) RETURNING id,email", email, hash).Scan(&u.ID, &u.Email)
	if err != nil {
		var pe *pgconn.PgError
		if errors.As(err, &pe) && pe.Code == "23505" {
			http.Error(w, "email unavailable", 409)
			return
		}
		slog.Error("register user", "error", err)
		http.Error(w, "internal server error", 500)
		return
	}
	respondJSON(w, 201, u)
}
func (a *AuthHandler) Login(w http.ResponseWriter, r *http.Request) {
	email, password, ok := a.credentials(w, r)
	if !ok {
		return
	}
	if !a.allowAuthAttempt(w, r) {
		return
	}
	if !a.acquirePassword(w) {
		return
	}
	defer func() { <-a.passwordSlots }()
	var u User
	var hash string
	err := a.pool.QueryRow(r.Context(), "SELECT id,email,password_hash FROM users WHERE email=$1", email).Scan(&u.ID, &u.Email, &hash)
	if errors.Is(err, pgx.ErrNoRows) { // Spend the same password work even when no account exists.
		hash = passwordPrefix + base64.RawStdEncoding.EncodeToString(make([]byte, 16)) + "$" + base64.RawStdEncoding.EncodeToString(make([]byte, 32))
	} else if err != nil {
		http.Error(w, "authentication unavailable", 503)
		return
	}
	valid, verifyErr := verifyPassword(hash, password)
	if verifyErr != nil || !valid || u.ID == 0 {
		http.Error(w, "invalid credentials", 401)
		return
	}
	token, err := randomToken()
	if err != nil {
		http.Error(w, "internal server error", 500)
		return
	}
	csrf, err := randomToken()
	if err != nil {
		http.Error(w, "internal server error", 500)
		return
	}
	session := Session{User: u, CSRF: csrf}
	data, err := json.Marshal(session)
	if err != nil {
		http.Error(w, "internal server error", 500)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), time.Second)
	defer cancel()
	if err := a.redis.Set(ctx, sessionKey(token), data, sessionTTL).Err(); err != nil {
		http.Error(w, "session storage unavailable", 503)
		return
	}
	// Re-login rotates the session and revokes an existing token only after the new session was stored.
	if old, err := r.Cookie(sessionCookie); err == nil && len(old.Value) == 43 {
		if err := a.redis.Del(ctx, sessionKey(old.Value)).Err(); err != nil {
			_ = a.redis.Del(ctx, sessionKey(token)).Err()
			http.Error(w, "session storage unavailable", 503)
			return
		}
	}
	http.SetCookie(w, &http.Cookie{Name: sessionCookie, Value: token, Path: "/", HttpOnly: true, Secure: a.secure, SameSite: http.SameSiteStrictMode, MaxAge: int(sessionTTL.Seconds())})
	w.Header().Set("Cache-Control", "no-store")
	respondJSON(w, 200, session)
}
func validCSRF(r *http.Request, s Session) bool {
	token := r.Header.Get("X-CSRF-Token")
	return token != "" && subtle.ConstantTimeCompare([]byte(token), []byte(s.CSRF)) == 1
}
func (a *AuthHandler) Require(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		cookie, err := r.Cookie(sessionCookie)
		if err != nil || len(cookie.Value) != 43 {
			http.Error(w, "authentication required", 401)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), time.Second)
		defer cancel()
		data, err := a.redis.Get(ctx, sessionKey(cookie.Value)).Bytes()
		if errors.Is(err, redis.Nil) {
			http.Error(w, "session expired", 401)
			return
		}
		if err != nil {
			http.Error(w, "session storage unavailable", 503)
			return
		}
		var session Session
		if json.Unmarshal(data, &session) != nil || session.User.ID <= 0 || session.CSRF == "" {
			http.Error(w, "invalid session", 401)
			return
		}
		if r.Method != "GET" && r.Method != "HEAD" && !validCSRF(r, session) {
			http.Error(w, "invalid CSRF token", 403)
			return
		}
		ctx = context.WithValue(withOwner(r.Context(), session.User.ID), sessionContextKey{}, session)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}
func (a *AuthHandler) Me(w http.ResponseWriter, r *http.Request) {
	s, _ := r.Context().Value(sessionContextKey{}).(Session)
	respondJSON(w, 200, s)
}
func (a *AuthHandler) Logout(w http.ResponseWriter, r *http.Request) {
	cookie, err := r.Cookie(sessionCookie)
	if err != nil {
		http.Error(w, "authentication required", 401)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), time.Second)
	defer cancel()
	if err := a.redis.Del(ctx, sessionKey(cookie.Value)).Err(); err != nil {
		http.Error(w, "session storage unavailable", 503)
		return
	}
	http.SetCookie(w, &http.Cookie{Name: sessionCookie, Value: "", Path: "/", HttpOnly: true, Secure: a.secure, SameSite: http.SameSiteStrictMode, MaxAge: -1})
	w.WriteHeader(204)
}

// Fixed window throttle is shared across application instances. Forwarded headers
// are deliberately ignored until a trusted reverse-proxy configuration exists.
func (a *AuthHandler) allowAuthAttempt(w http.ResponseWriter, r *http.Request) bool {
	ip, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		ip = r.RemoteAddr
	}
	sum := sha256.Sum256([]byte(ip))
	key := "pulse:auth-limit:" + hex.EncodeToString(sum[:])
	ctx, cancel := context.WithTimeout(r.Context(), time.Second)
	defer cancel()
	const script = `local n=redis.call('INCR',KEYS[1]); if n==1 then redis.call('EXPIRE',KEYS[1],300) end; return n`
	n, err := a.redis.Eval(ctx, script, []string{key}).Int()
	if err != nil {
		http.Error(w, "authentication unavailable", 503)
		return false
	}
	if n > 30 {
		w.Header().Set("Retry-After", "300")
		http.Error(w, "too many authentication attempts", 429)
		return false
	}
	return true
}
