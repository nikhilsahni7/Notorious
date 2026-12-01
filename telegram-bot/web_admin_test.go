package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

type otpCapture struct {
	mu       sync.Mutex
	code     string
	messages []struct {
		Chat int64
		Text string
	}
}

func (x *otpCapture) RoundTrip(r *http.Request) (*http.Response, error) {
	var p struct {
		Text string `json:"text"`
		Chat int64  `json:"chat_id"`
	}
	_ = json.NewDecoder(r.Body).Decode(&p)
	x.mu.Lock()
	x.messages = append(x.messages, struct {
		Chat int64
		Text string
	}{p.Chat, p.Text})
	x.mu.Unlock()
	if v := regexp.MustCompile(`one-time code: ([0-9]{8})`).FindStringSubmatch(p.Text); len(v) > 1 {
		x.mu.Lock()
		x.code = v[1]
		x.mu.Unlock()
	}
	return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"ok":true}`)), Header: make(http.Header)}, nil
}
func (x *otpCapture) get() string { x.mu.Lock(); defer x.mu.Unlock(); return x.code }
func (x *otpCapture) received(chat int64, text string) bool {
	x.mu.Lock()
	defer x.mu.Unlock()
	for _, m := range x.messages {
		if m.Chat == chat && strings.Contains(m.Text, text) {
			return true
		}
	}
	return false
}
func TestWebAdminSecurityAndOperations(t *testing.T) {
	t.Setenv("WEB_ADMIN_ORIGIN", "https://panel.example")
	t.Setenv("WEB_ADMIN_RESULT_RETENTION_DAYS", "7")
	url := os.Getenv("PAYMENTS_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("set PAYMENTS_TEST_DATABASE_URL")
	}
	ctx := context.Background()
	base, e := pgxpool.New(ctx, url)
	if e != nil {
		t.Fatal(e)
	}
	defer base.Close()
	name := fmt.Sprintf("webadmin_test_%d", os.Getpid())
	if _, e = base.Exec(ctx, "CREATE SCHEMA "+name); e != nil {
		t.Fatal(e)
	}
	defer base.Exec(ctx, "DROP SCHEMA "+name+" CASCADE")
	cfg, e := pgxpool.ParseConfig(url)
	if e != nil {
		t.Fatal(e)
	}
	cfg.ConnConfig.RuntimeParams["search_path"] = name
	db, e := pgxpool.NewWithConfig(ctx, cfg)
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	if _, e = db.Exec(ctx, schema); e != nil {
		t.Fatal(e)
	}
	transport := &otpCapture{}
	a := &app{db: db, admins: map[int64]bool{999: true}, webhookSecret: strings.Repeat("s", 32), historyKey: []byte("01234567890123456789012345678901"), client: &http.Client{Transport: transport, Timeout: time.Second}}
	w := &webAdmin{app: a, origin: "https://panel.example", secure: true}
	request := func(method, path, body, origin string, cookies []*http.Cookie, csrf string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		if origin != "" {
			req.Header.Set("Origin", origin)
		}
		if csrf != "" {
			req.Header.Set("X-CSRF-Token", csrf)
		}
		for _, c := range cookies {
			req.AddCookie(c)
		}
		rec := httptest.NewRecorder()
		w.handler(rec, req)
		return rec
	}
	if r := request("GET", "/admin-api/users", "", "", nil, ""); r.Code != 401 {
		t.Fatalf("unauthenticated: %d", r.Code)
	}
	if r := request("POST", "/admin-api/login/start", `{"admin_id":"999"}`, "https://evil.example", nil, ""); r.Code != 403 {
		t.Fatalf("wrong origin: %d", r.Code)
	}
	r := request("POST", "/admin-api/login/start", `{"admin_id":"999"}`, w.origin, nil, "")
	if r.Code != 200 {
		t.Fatalf("start: %d %s", r.Code, r.Body.String())
	}
	var start struct {
		Challenge string `json:"challenge"`
	}
	if e = json.Unmarshal(r.Body.Bytes(), &start); e != nil || start.Challenge == "" {
		t.Fatal("challenge missing", e)
	}
	code := transport.get()
	if len(code) != 8 {
		t.Fatal("no OTP was sent to admin")
	}
	r = request("POST", "/admin-api/login/verify", fmt.Sprintf(`{"challenge":%q,"code":"11111111"}`, start.Challenge), w.origin, nil, "")
	if r.Code != 401 {
		t.Fatalf("wrong code: %d", r.Code)
	}
	r = request("POST", "/admin-api/login/verify", fmt.Sprintf(`{"challenge":%q,"code":%q}`, start.Challenge, code), w.origin, nil, "")
	if r.Code != 200 {
		t.Fatalf("verify: %d %s", r.Code, r.Body.String())
	}
	cookies := r.Result().Cookies()
	var csrf string
	for _, c := range cookies {
		if c.Name == "bot_admin_csrf" {
			csrf = c.Value
		}
		if c.Name == "bot_admin_session" && (!c.HttpOnly || !c.Secure) {
			t.Fatal("session cookie not protected")
		}
	}
	if csrf == "" {
		t.Fatal("missing csrf cookie")
	}
	if r = request("POST", "/admin-api/login/verify", fmt.Sprintf(`{"challenge":%q,"code":%q}`, start.Challenge, code), w.origin, nil, ""); r.Code != 401 {
		t.Fatal("OTP replay accepted")
	}
	if r = request("GET", "/admin-api/session", "", "", cookies, ""); r.Code != 200 {
		t.Fatalf("session: %d", r.Code)
	}
	if r = request("POST", "/admin-api/plans", `{"name":"Plus","price_inr":100,"daily_limit":10,"days":30,"active":true}`, w.origin, cookies, "wrong"); r.Code != 403 {
		t.Fatal("CSRF accepted")
	}
	if r = request("POST", "/admin-api/plans", `{"name":"Plus","price_inr":100,"daily_limit":10,"days":30,"active":true}`, w.origin, cookies, csrf); r.Code != 200 {
		t.Fatalf("plan: %d %s", r.Code, r.Body.String())
	}
	if _, e = db.Exec(ctx, `INSERT INTO bot_users(telegram_id,username) VALUES(1,'testuser'); INSERT INTO payment_orders(id,create_update_id,user_id,plan_name,amount_paise,daily_limit,plan_days,status,transaction_reference) VALUES(11,12,1,'Plus',10000,10,30,'pending_review','PAYREF123')`); e != nil {
		t.Fatal(e)
	}
	profileUpdate := func(raw string) {
		t.Helper()
		var u update
		if err := json.Unmarshal([]byte(raw), &u); err != nil {
			t.Fatal(err)
		}
		if err := a.handle(ctx, u); err != nil {
			t.Fatal(err)
		}
	}
	profileUpdate(`{"message":{"text":"Set email","from":{"id":1,"username":"testuser","first_name":"Test","last_name":"Person"}}}`)
	profileUpdate(`{"message":{"text":"person@example.com","from":{"id":1,"username":"testuser","first_name":"Test","last_name":"Person"}}}`)
	profileUpdate(`{"message":{"contact":{"user_id":2,"phone_number":"919999999999"},"from":{"id":1,"username":"testuser","first_name":"Test","last_name":"Person"}}}`)
	var phoneStored bool
	if e = db.QueryRow(ctx, `SELECT contact_phone IS NOT NULL FROM bot_users WHERE telegram_id=1`).Scan(&phoneStored); e != nil || phoneStored {
		t.Fatal("another user's contact was accepted", e)
	}
	profileUpdate(`{"message":{"contact":{"user_id":1,"phone_number":"919876543210"},"from":{"id":1,"username":"testuser","first_name":"Test","last_name":"Person"}}}`)
	var phoneCipher, emailCipher []byte
	if e = db.QueryRow(ctx, `SELECT contact_phone,contact_email FROM bot_users WHERE telegram_id=1`).Scan(&phoneCipher, &emailCipher); e != nil || bytes.Contains(phoneCipher, []byte("919876543210")) || bytes.Contains(emailCipher, []byte("person@example.com")) {
		t.Fatal("contact details not encrypted", e)
	}
	for _, search := range []string{"Test%20Person", "person%40example.com", "%2B919876543210"} {
		if r = request("GET", "/admin-api/users?q="+search, "", "", cookies, ""); r.Code != 200 || !bytes.Contains(r.Body.Bytes(), []byte(`"testuser"`)) {
			t.Fatalf("contact lookup %s: %d %s", search, r.Code, r.Body.String())
		}
	}
	if r = request("GET", "/admin-api/users/1", "", "", cookies, ""); r.Code != 200 || !bytes.Contains(r.Body.Bytes(), []byte(`"email":"person@example.com"`)) {
		t.Fatalf("profile detail: %d %s", r.Code, r.Body.String())
	}
	profileUpdate(`{"message":{"text":"Remove email","from":{"id":1,"username":"testuser","first_name":"Test","last_name":"Person"}}}`)
	if r = request("GET", "/admin-api/users?q=person%40example.com", "", "", cookies, ""); r.Code != 200 || bytes.Contains(r.Body.Bytes(), []byte(`"testuser"`)) {
		t.Fatal("removed email remains searchable")
	}
	if r = request("GET", "/admin-api/users?limit=25", "", "", cookies, ""); r.Code != 200 || !bytes.Contains(r.Body.Bytes(), []byte(`"testuser"`)) {
		t.Fatalf("users: %d %s", r.Code, r.Body.String())
	}
	if _, e = db.Exec(ctx, `INSERT INTO bot_users(telegram_id,username) VALUES(2,'paymenttest'); INSERT INTO payment_orders(id,create_update_id,user_id,plan_name,amount_paise,daily_limit,plan_days,status) VALUES(13,14,2,'Plus',10000,10,30,'awaiting_reference')`); e != nil {
		t.Fatal(e)
	}
	if e = a.submitPayment(ctx, 2, []string{"/paid", "13", "TESTREF123"}); e != nil {
		t.Fatal(e)
	}
	if _, e = db.Exec(ctx, `INSERT INTO payment_reference_ledger(reference_upper,order_id) VALUES('OLDREF123',13)`); e != nil {
		t.Fatal(e)
	}
	for _, tc := range []struct{ query, user string }{{"payref123", "testuser"}, {"testref123", "paymenttest"}, {"oldref123", "paymenttest"}} {
		if r = request("GET", "/admin-api/users?q="+tc.query, "", "", cookies, ""); r.Code != 200 || !bytes.Contains(r.Body.Bytes(), []byte(tc.user)) {
			t.Fatalf("reference lookup %s: %d %s", tc.query, r.Code, r.Body.String())
		}
	}
	if r = request("GET", "/admin-api/users?q=NOREF999", "", "", cookies, ""); r.Code != 200 || bytes.Contains(r.Body.Bytes(), []byte("paymenttest")) {
		t.Fatal("unrelated reference matched")
	}
	if !transport.received(999, "Payment request #13") || !transport.received(2, "Payment submitted") {
		t.Fatal("payment submission notifications missing")
	}
	if r = request("GET", "/admin-api/orders?status=pending_review", "", "", cookies, ""); r.Code != 200 || !bytes.Contains(r.Body.Bytes(), []byte(`"TESTREF123"`)) {
		t.Fatalf("pending payment missing: %d %s", r.Code, r.Body.String())
	}
	testApproval := `{"reference":"TESTREF123","plan":"Plus","amount_paise":10000,"daily_limit":10,"days":30,"replace":false,"current_plan":"Unassigned","current_expires_at":null}`
	if r = request("POST", "/admin-api/orders/13/approve", testApproval, w.origin, cookies, csrf); r.Code != 200 || !bytes.Contains(r.Body.Bytes(), []byte(`"notification_sent":true`)) {
		t.Fatalf("approval: %d %s", r.Code, r.Body.String())
	}
	if !transport.received(2, "plan is active") {
		t.Fatal("approval notification missing")
	}
	if _, e = db.Exec(ctx, `INSERT INTO bot_users(telegram_id) VALUES(3); INSERT INTO payment_orders(id,create_update_id,user_id,plan_name,amount_paise,daily_limit,plan_days,status,transaction_reference) VALUES(14,15,3,'Plus',10000,10,30,'pending_review','REJECT123')`); e != nil {
		t.Fatal(e)
	}
	reject := `{"reference":"REJECT123","plan":"Plus","amount_paise":10000,"daily_limit":10,"days":30,"reason":"Reference not found"}`
	if r = request("POST", "/admin-api/orders/14/reject", reject, w.origin, cookies, csrf); r.Code != 200 || !transport.received(3, "Reference not found") {
		t.Fatalf("rejection notification: %d %s", r.Code, r.Body.String())
	}
	stale := `{"reference":"WRONG123","plan":"Plus","amount_paise":10000,"daily_limit":10,"days":30,"replace":false,"current_plan":"Unassigned","current_expires_at":null}`
	if r = request("POST", "/admin-api/orders/11/approve", stale, w.origin, cookies, csrf); r.Code != 409 {
		t.Fatalf("stale reference approved: %d %s", r.Code, r.Body.String())
	}
	current := strings.Replace(stale, "WRONG123", "PAYREF123", 1)
	if r = request("POST", "/admin-api/orders/11/approve", current, w.origin, cookies, csrf); r.Code != 200 {
		t.Fatalf("approve: %d %s", r.Code, r.Body.String())
	}
	var approved bool
	if e = db.QueryRow(ctx, `SELECT approved FROM bot_users WHERE telegram_id=1`).Scan(&approved); e != nil || !approved {
		t.Fatal("payment not applied", e)
	}
	if r = request("POST", "/admin-api/users/1/block", `{}`, w.origin, cookies, csrf); r.Code != 200 {
		t.Fatalf("block: %d %s", r.Code, r.Body.String())
	}
	if r = request("POST", "/admin-api/users/1/assign", `{"plan":"Plus"}`, w.origin, cookies, csrf); r.Code != 200 {
		t.Fatalf("assign: %d %s", r.Code, r.Body.String())
	}
	var blocked bool
	var expiryBefore, expiryAfter time.Time
	if e = db.QueryRow(ctx, `SELECT blocked,plan_expires_at FROM bot_users WHERE telegram_id=1`).Scan(&blocked, &expiryBefore); e != nil || !blocked {
		t.Fatal("assign unexpectedly unblocked user", e)
	}
	if r = request("POST", "/admin-api/users/1/limit", `{"daily_limit":23}`, w.origin, cookies, csrf); r.Code != 200 {
		t.Fatalf("update limit: %d %s", r.Code, r.Body.String())
	}
	var limit int
	if e = db.QueryRow(ctx, `SELECT daily_limit,plan_expires_at FROM bot_users WHERE telegram_id=1`).Scan(&limit, &expiryAfter); e != nil || limit != 23 || !expiryBefore.Equal(expiryAfter) {
		t.Fatal("limit update changed expiry or failed", e)
	}
	if r = request("POST", "/admin-api/users/1/unblock", `{}`, w.origin, cookies, csrf); r.Code != 200 {
		t.Fatalf("unblock: %d %s", r.Code, r.Body.String())
	}
	// The admin archive is separate from the customer's midnight-limited CSV.
	a.searchURL = "https://search.example/search"
	a.client = &http.Client{Transport: searchFlowTransport{}, Timeout: time.Second}
	if e = a.handle(ctx, testSearchUpdate(t, 501, 1, "person@example.com")); e != nil {
		t.Fatal(e)
	}
	if e = a.deliverSearch(ctx, 501, 1); e != nil {
		t.Fatal(e)
	}
	var retention float64
	if e = db.QueryRow(ctx, `SELECT EXTRACT(EPOCH FROM (expires_at-clock_timestamp())) FROM web_admin_results WHERE update_id=501`).Scan(&retention); e != nil || retention < 6*86400 || retention > 7*86400 {
		t.Fatalf("unexpected admin retention: %v %v", retention, e)
	}
	if _, e = db.Exec(ctx, `UPDATE search_reports SET expires_at=now()-interval '1 minute' WHERE update_id=501`); e != nil {
		t.Fatal(e)
	}
	if r = request("GET", "/admin-api/history/501/result", "", "", cookies, ""); r.Code != 200 || !strings.Contains(r.Body.String(), "Example") {
		t.Fatalf("retained result unavailable: %d %s", r.Code, r.Body.String())
	}
	if _, e = db.Exec(ctx, `UPDATE web_admin_results SET expires_at=now()-interval '1 minute' WHERE update_id=501`); e != nil {
		t.Fatal(e)
	}
	if r = request("GET", "/admin-api/history/501/result", "", "", cookies, ""); r.Code != 404 {
		t.Fatal("expired admin result remained visible")
	}
	if r = request("POST", "/admin-api/logout", `{}`, w.origin, cookies, csrf); r.Code != 200 {
		t.Fatalf("logout: %d", r.Code)
	}
	if r = request("GET", "/admin-api/session", "", "", cookies, ""); r.Code != 401 {
		t.Fatal("revoked session accepted")
	}
}
