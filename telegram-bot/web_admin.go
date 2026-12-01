package main

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"math/big"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

type webAdmin struct {
	app    *app
	origin string
	secure bool
}
type adminKey struct{}

func newWebAdmin(a *app) (*webAdmin, error) {
	origin := strings.TrimRight(strings.TrimSpace(os.Getenv("WEB_ADMIN_ORIGIN")), "/")
	u, e := url.Parse(origin)
	if e != nil || u.Host == "" || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" || (u.Scheme != "https" && !(u.Scheme == "http" && (u.Hostname() == "127.0.0.1" || u.Hostname() == "localhost"))) {
		return nil, errors.New("WEB_ADMIN_ORIGIN must be an exact HTTPS origin (or localhost for development)")
	}
	return &webAdmin{app: a, origin: origin, secure: u.Scheme == "https"}, nil
}
func randomString(n int) (string, error) {
	b := make([]byte, n)
	if _, e := rand.Read(b); e != nil {
		return "", e
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}
func tokenHash(v string) []byte { h := sha256.Sum256([]byte(v)); return h[:] }
func (w *webAdmin) codeHash(id, code string) []byte {
	m := hmac.New(sha256.New, []byte(w.app.webhookSecret))
	fmt.Fprintf(m, "web-admin-code-v1\x00%s\x00%s", id, code)
	return m.Sum(nil)
}
func adminJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
func adminError(w http.ResponseWriter, status int, msg string) {
	adminJSON(w, status, map[string]string{"error": msg})
}
func adminBody(r *http.Request, v any) error {
	defer r.Body.Close()
	d := json.NewDecoder(http.MaxBytesReader(nil, r.Body, 32<<10))
	d.DisallowUnknownFields()
	if e := d.Decode(v); e != nil {
		return e
	}
	var more any
	if e := d.Decode(&more); e != io.EOF {
		return errors.New("extra or invalid input")
	}
	return nil
}
func (w *webAdmin) handler(rw http.ResponseWriter, r *http.Request) {
	rw.Header().Set("Cache-Control", "no-store")
	rw.Header().Set("X-Content-Type-Options", "nosniff")
	if r.Method != "GET" && r.Header.Get("Origin") != w.origin {
		adminError(rw, 403, "Invalid request origin.")
		return
	}
	switch r.URL.Path {
	case "/admin-api/login/start":
		if r.Method == "POST" {
			w.startLogin(rw, r)
			return
		}
	case "/admin-api/login/verify":
		if r.Method == "POST" {
			w.verifyLogin(rw, r)
			return
		}
	}
	actor, ok := w.auth(rw, r)
	if !ok {
		return
	}
	if r.Method != "GET" {
		cookie, e := r.Cookie("bot_admin_csrf")
		if e != nil || subtle.ConstantTimeCompare([]byte(cookie.Value), []byte(r.Header.Get("X-CSRF-Token"))) != 1 {
			adminError(rw, 403, "Invalid security token.")
			return
		}
	}
	r = r.WithContext(context.WithValue(r.Context(), adminKey{}, actor))
	switch {
	case r.URL.Path == "/admin-api/session" && r.Method == "GET":
		adminJSON(rw, 200, map[string]any{"admin_id": strconv.FormatInt(actor, 10)})
		return
	case r.URL.Path == "/admin-api/logout" && r.Method == "POST":
		w.logout(rw, r)
		return
	}
	w.dispatch(rw, r, actor)
}
func (w *webAdmin) cookie(name, value string, maxAge int, httpOnly bool) *http.Cookie {
	return &http.Cookie{Name: name, Value: value, Path: "/", MaxAge: maxAge, HttpOnly: httpOnly, Secure: w.secure, SameSite: http.SameSiteStrictMode}
}
func (w *webAdmin) startLogin(rw http.ResponseWriter, r *http.Request) {
	var in struct {
		AdminID string `json:"admin_id"`
	}
	if adminBody(r, &in) != nil {
		adminError(rw, 400, "Enter a valid administrator ID.")
		return
	}
	id, e := strconv.ParseInt(in.AdminID, 10, 64)
	if e != nil || id <= 0 {
		adminError(rw, 400, "Enter a valid administrator ID.")
		return
	}
	// Unknown IDs get the same response shape as configured administrators.
	challenge, e := randomString(24)
	if e != nil {
		adminError(rw, 500, "Unable to start sign-in.")
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	tx, e := w.app.db.Begin(ctx)
	if e != nil {
		adminError(rw, 503, "Sign-in unavailable. Try again.")
		return
	}
	defer tx.Rollback(ctx)
	// One shared lock makes both the global and per-ID limits atomic, including
	// unknown IDs, so repeated requests cannot race past the limits.
	if _, e = tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('bot-web-admin-login',0))`); e != nil {
		adminError(rw, 503, "Sign-in unavailable. Try again.")
		return
	}
	var perID, total int
	e = tx.QueryRow(ctx, `SELECT count(*) FILTER (WHERE admin_id=$1),count(*) FROM web_admin_challenges WHERE created_at>clock_timestamp()-interval '10 minutes'`, id).Scan(&perID, &total)
	if e != nil {
		adminError(rw, 503, "Sign-in unavailable. Try again.")
		return
	}
	if perID >= 3 || total >= 100 {
		adminError(rw, 429, "Too many attempts. Wait 10 minutes.")
		return
	}
	num, e := rand.Int(rand.Reader, big.NewInt(100000000))
	if e != nil {
		adminError(rw, 500, "Unable to start sign-in.")
		return
	}
	code := fmt.Sprintf("%08d", num.Int64())
	_, e = tx.Exec(ctx, `INSERT INTO web_admin_challenges(id,admin_id,code_hash,expires_at) VALUES($1,$2,$3,now()+interval '5 minutes')`, hex.EncodeToString(tokenHash(challenge)), id, w.codeHash(challenge, code))
	if e == nil {
		e = tx.Commit(ctx)
	}
	if e != nil {
		adminError(rw, 503, "Sign-in unavailable. Try again.")
		return
	}
	if w.app.admins[id] {
		if e = w.app.send(ctx, id, "Bot admin sign-in\n\nYour one-time code: "+code+"\n\nIt expires in 5 minutes. Never share it."); e != nil {
			log.Print("web admin sign-in notification failed")
		}
	}

	adminJSON(rw, 200, map[string]string{"challenge": challenge, "message": "If this ID is an administrator, a code has been sent to its Telegram account."})
}
func (w *webAdmin) verifyLogin(rw http.ResponseWriter, r *http.Request) {
	var in struct {
		Challenge string `json:"challenge"`
		Code      string `json:"code"`
	}
	if adminBody(r, &in) != nil || len(in.Challenge) != 32 || len(in.Code) != 8 {
		adminError(rw, 400, "Invalid or expired code.")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	tx, e := w.app.db.Begin(ctx)
	if e != nil {
		adminError(rw, 503, "Sign-in unavailable.")
		return
	}
	defer tx.Rollback(ctx)
	var id int64
	var expected []byte
	var attempts int
	var usable bool
	e = tx.QueryRow(ctx, `SELECT admin_id,code_hash,attempts,(used_at IS NULL AND expires_at>now()) FROM web_admin_challenges WHERE id=$1 FOR UPDATE`, hex.EncodeToString(tokenHash(in.Challenge))).Scan(&id, &expected, &attempts, &usable)
	if errors.Is(e, pgx.ErrNoRows) {
		adminError(rw, 401, "Invalid or expired code.")
		return
	}
	if e != nil {
		adminError(rw, 503, "Sign-in unavailable.")
		return
	}
	if !usable || attempts >= 5 || !w.app.admins[id] {
		adminError(rw, 401, "Invalid or expired code.")
		return
	}
	if subtle.ConstantTimeCompare(expected, w.codeHash(in.Challenge, in.Code)) != 1 {
		_, e = tx.Exec(ctx, `UPDATE web_admin_challenges SET attempts=attempts+1 WHERE id=$1`, hex.EncodeToString(tokenHash(in.Challenge)))
		if e == nil {
			e = tx.Commit(ctx)
		}
		if e != nil {
			adminError(rw, 503, "Sign-in unavailable.")
			return
		}
		adminError(rw, 401, "Invalid or expired code.")
		return
	}
	token, e := randomString(32)
	if e != nil {
		adminError(rw, 500, "Sign-in unavailable.")
		return
	}
	csrf, e := randomString(32)
	if e != nil {
		adminError(rw, 500, "Sign-in unavailable.")
		return
	}
	_, e = tx.Exec(ctx, `UPDATE web_admin_challenges SET used_at=now() WHERE id=$1`, hex.EncodeToString(tokenHash(in.Challenge)))
	if e == nil {
		_, e = tx.Exec(ctx, `INSERT INTO web_admin_sessions(token_hash,admin_id,csrf_hash,expires_at) VALUES($1,$2,$3,now()+interval '8 hours')`, tokenHash(token), id, tokenHash(csrf))
	}
	if e == nil {
		_, e = tx.Exec(ctx, `INSERT INTO web_admin_audit(admin_id,action) VALUES($1,'sign_in')`, id)
	}
	if e == nil {
		e = tx.Commit(ctx)
	}
	if e != nil {
		adminError(rw, 503, "Sign-in unavailable.")
		return
	}
	http.SetCookie(rw, w.cookie("bot_admin_session", token, 8*3600, true))
	http.SetCookie(rw, w.cookie("bot_admin_csrf", csrf, 8*3600, false))
	adminJSON(rw, 200, map[string]any{"admin_id": strconv.FormatInt(id, 10)})
}
func (w *webAdmin) auth(rw http.ResponseWriter, r *http.Request) (int64, bool) {
	session, e := r.Cookie("bot_admin_session")
	if e != nil {
		adminError(rw, 401, "Sign in to continue.")
		return 0, false
	}
	csrf, e := r.Cookie("bot_admin_csrf")
	if e != nil {
		adminError(rw, 401, "Sign in to continue.")
		return 0, false
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	var id int64
	e = w.app.db.QueryRow(ctx, `SELECT admin_id FROM web_admin_sessions WHERE token_hash=$1 AND csrf_hash=$2 AND revoked_at IS NULL AND expires_at>now()`, tokenHash(session.Value), tokenHash(csrf.Value)).Scan(&id)
	if e != nil && !errors.Is(e, pgx.ErrNoRows) {
		adminError(rw, 503, "Administrator session verification is temporarily unavailable.")
		return 0, false
	}
	if errors.Is(e, pgx.ErrNoRows) || !w.app.admins[id] {
		adminError(rw, 401, "Your session has expired. Sign in again.")
		return 0, false
	}
	return id, true
}
func (w *webAdmin) logout(rw http.ResponseWriter, r *http.Request) {
	c, _ := r.Cookie("bot_admin_session")
	if c != nil {
		_, _ = w.app.db.Exec(r.Context(), `UPDATE web_admin_sessions SET revoked_at=now() WHERE token_hash=$1`, tokenHash(c.Value))
	}
	http.SetCookie(rw, w.cookie("bot_admin_session", "", -1, true))
	http.SetCookie(rw, w.cookie("bot_admin_csrf", "", -1, false))
	adminJSON(rw, 200, map[string]bool{"ok": true})
}

// The separate admin archive does not extend customer CSV access. Retention is
// bounded and cleanup runs independently of search traffic while enabled.
func webAdminRetentionDays() int {
	if _, err := newWebAdmin(nil); err != nil {
		return 0
	}
	value := strings.TrimSpace(os.Getenv("WEB_ADMIN_RESULT_RETENTION_DAYS"))
	if value == "" {
		return 7
	}
	n, e := strconv.Atoi(value)
	if e != nil || n < 0 || n > 90 {
		return 0
	}
	return n
}
func (a *app) cleanWebAdminResults() {
	clean := func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if _, e := a.db.Exec(ctx, `DELETE FROM web_admin_results WHERE expires_at<=clock_timestamp()`); e != nil {
			log.Print("expired admin report cleanup failed")
		}
		if _, e := a.db.Exec(ctx, `DELETE FROM web_admin_challenges WHERE expires_at<clock_timestamp()-interval '1 day'`); e != nil {
			log.Print("expired admin sign-in cleanup failed")
		}
		if _, e := a.db.Exec(ctx, `DELETE FROM web_admin_sessions WHERE expires_at<clock_timestamp()-interval '7 days'`); e != nil {
			log.Print("expired admin session cleanup failed")
		}
	}
	clean()
	ticker := time.NewTicker(time.Hour)
	defer ticker.Stop()
	for range ticker.C {
		clean()
	}
}
