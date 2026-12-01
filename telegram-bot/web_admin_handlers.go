package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

type webPlan struct {
	Name   string `json:"name"`
	Price  int64  `json:"price_inr"`
	Limit  int    `json:"daily_limit"`
	Days   int    `json:"days"`
	Active bool   `json:"active"`
}
type webUser struct {
	ID        string     `json:"id"`
	Username  string     `json:"username"`
	FirstName string     `json:"first_name"`
	LastName  string     `json:"last_name"`
	Phone     string     `json:"phone"`
	Email     string     `json:"email"`
	Plan      string     `json:"plan"`
	Approved  bool       `json:"approved"`
	Blocked   bool       `json:"blocked"`
	Active    bool       `json:"active"`
	Limit     int        `json:"daily_limit"`
	Used      int        `json:"used_today"`
	Expires   *time.Time `json:"expires_at"`
	Created   time.Time  `json:"created_at"`
	Pending   int        `json:"pending_orders"`
}
type webOrder struct {
	ID             string     `json:"id"`
	UserID         string     `json:"user_id"`
	Username       string     `json:"username"`
	Plan           string     `json:"plan"`
	Amount         int64      `json:"amount_paise"`
	Limit          int        `json:"daily_limit"`
	Days           int        `json:"days"`
	Status         string     `json:"status"`
	Reference      string     `json:"reference"`
	Reviewing      bool       `json:"reviewing"`
	Created        time.Time  `json:"created_at"`
	CurrentPlan    string     `json:"current_plan"`
	CurrentExpires *time.Time `json:"current_expires_at"`
	CurrentActive  bool       `json:"current_active"`
}
type webHistory struct {
	ID              string    `json:"id"`
	UserID          string    `json:"user_id"`
	Username        string    `json:"username"`
	Kind            string    `json:"kind"`
	Query           string    `json:"query"`
	Outcome         string    `json:"outcome"`
	Count           *int      `json:"result_count"`
	Created         time.Time `json:"created_at"`
	ReportAvailable bool      `json:"report_available"`
}

func queryLimit(r *http.Request) (int, int) {
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	offset, _ := strconv.Atoi(r.URL.Query().Get("offset"))
	if limit < 1 || limit > 100 {
		limit = 25
	}
	if offset < 0 || offset > 1000000 {
		offset = 0
	}
	return limit, offset
}
func idValue(s string) (int64, error) {
	v, e := strconv.ParseInt(s, 10, 64)
	if e != nil || v <= 0 {
		return 0, errors.New("invalid id")
	}
	return v, nil
}
func webErr(rw http.ResponseWriter, e error) {
	var p *pgconn.PgError
	if errors.As(e, &p) && p.Code == "23505" {
		adminError(rw, 409, "This record already exists.")
		return
	}
	adminError(rw, 500, "The operation could not be completed.")
}
func auditWeb(ctx context.Context, tx pgx.Tx, actor int64, action, target, detail string) error {
	_, e := tx.Exec(ctx, `INSERT INTO web_admin_audit(admin_id,action,target,detail) VALUES($1,$2,$3,$4)`, actor, action, target, detail)
	return e
}
func (w *webAdmin) auditRead(ctx context.Context, actor int64, action, target string) error {
	_, e := w.app.db.Exec(ctx, `INSERT INTO web_admin_audit(admin_id,action,target) VALUES($1,$2,$3)`, actor, action, target)
	return e
}
func (w *webAdmin) dispatch(rw http.ResponseWriter, r *http.Request, actor int64) {
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	r = r.WithContext(ctx)
	path := strings.TrimPrefix(r.URL.Path, "/admin-api/")
	parts := strings.Split(strings.Trim(path, "/"), "/")
	if len(parts) == 0 {
		adminError(rw, 404, "Not found.")
		return
	}
	switch parts[0] {
	case "overview":
		if r.Method == "GET" {
			w.overview(rw, r)
			return
		}
	case "users":
		if len(parts) == 1 && r.Method == "GET" {
			w.users(rw, r)
			return
		}
		if len(parts) == 2 && r.Method == "GET" {
			w.user(rw, r, parts[1])
			return
		}
		if len(parts) == 3 && r.Method == "POST" {
			w.userAction(rw, r, actor, parts[1], parts[2])
			return
		}
	case "plans":
		if len(parts) == 1 && r.Method == "GET" {
			w.plans(rw, r)
			return
		}
		if len(parts) == 1 && r.Method == "POST" {
			w.savePlan(rw, r, actor, "")
			return
		}
		if len(parts) == 2 && r.Method == "PUT" {
			w.savePlan(rw, r, actor, parts[1])
			return
		}
	case "orders":
		if len(parts) == 1 && r.Method == "GET" {
			w.orders(rw, r)
			return
		}
		if len(parts) == 3 && r.Method == "POST" {
			w.orderAction(rw, r, actor, parts[1], parts[2])
			return
		}
	case "history":
		if len(parts) == 1 && r.Method == "GET" {
			w.history(rw, r, actor)
			return
		}
		if len(parts) == 3 && parts[2] == "result" && r.Method == "GET" {
			w.result(rw, r, actor, parts[1])
			return
		}
	case "audit":
		if r.Method == "GET" {
			w.audit(rw, r)
			return
		}
	}
	adminError(rw, 404, "Not found.")
}
func (w *webAdmin) overview(rw http.ResponseWriter, r *http.Request) {
	var total, active, blocked, trial, pending, rejected, searches int
	e := w.app.db.QueryRow(r.Context(), `SELECT (SELECT count(*) FROM bot_users),(SELECT count(*) FROM bot_users WHERE approved AND NOT blocked AND plan_expires_at>now()),(SELECT count(*) FROM bot_users WHERE blocked),(SELECT count(*) FROM bot_users WHERE NOT approved AND NOT blocked),(SELECT count(*) FROM payment_orders WHERE status='pending_review' AND NOT is_test),(SELECT count(*) FROM payment_orders WHERE status='rejected' AND NOT is_test),(SELECT count(*) FROM search_requests WHERE quota_day=(clock_timestamp() AT TIME ZONE 'Asia/Kolkata')::date)`).Scan(&total, &active, &blocked, &trial, &pending, &rejected, &searches)
	if e != nil {
		webErr(rw, e)
		return
	}
	adminJSON(rw, 200, map[string]int{"users": total, "active": active, "blocked": blocked, "trial": trial, "pending_orders": pending, "rejected_orders": rejected, "searches_today": searches})
}

const webUserSelect = `SELECT u.telegram_id::text,u.username,u.first_name,u.last_name,u.contact_phone,u.contact_email,u.plan_name,u.approved,u.blocked,COALESCE(u.approved AND u.plan_expires_at>now(),false),u.daily_limit,(SELECT count(*) FROM search_requests r WHERE r.telegram_id=u.telegram_id AND r.billing_kind='paid' AND r.quota_day=(clock_timestamp() AT TIME ZONE 'Asia/Kolkata')::date AND r.state IN ('charged','reserved','uncertain') AND r.created_at>COALESCE((SELECT reset_at FROM quota_resets q WHERE q.telegram_id=u.telegram_id AND q.quota_day=r.quota_day),'-infinity'::timestamptz)),u.plan_expires_at,u.created_at,(SELECT count(*) FROM payment_orders p WHERE p.user_id=u.telegram_id AND p.status='pending_review') FROM bot_users u `

func (w *webAdmin) scanWebUser(row pgx.Row) (webUser, error) {
	var u webUser
	var phone, email []byte
	e := row.Scan(&u.ID, &u.Username, &u.FirstName, &u.LastName, &phone, &email, &u.Plan, &u.Approved, &u.Blocked, &u.Active, &u.Limit, &u.Used, &u.Expires, &u.Created, &u.Pending)
	if e == nil {
		id, _ := strconv.ParseInt(u.ID, 10, 64)
		if len(phone) > 0 {
			u.Phone, e = w.app.decryptHistory(id, 0, "contact-phone", phone)
		}
		if e == nil && len(email) > 0 {
			u.Email, e = w.app.decryptHistory(id, 0, "contact-email", email)
		}
	}
	return u, e
}
func (w *webAdmin) users(rw http.ResponseWriter, r *http.Request) {
	l, o := queryLimit(r)
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	state := r.URL.Query().Get("status")
	reference, validReference := normalizeReference(q)
	if !validReference {
		reference = ""
	}
	rows, e := w.app.db.Query(r.Context(), webUserSelect+`WHERE ($1='' OR u.telegram_id::text ILIKE '%'||$1||'%' OR u.username ILIKE '%'||$1||'%' OR concat_ws(' ',u.first_name,u.last_name) ILIKE '%'||$1||'%' OR u.contact_phone_hash=$5 OR u.contact_email_hash=$6 OR ($7<>'' AND EXISTS(SELECT 1 FROM payment_orders p LEFT JOIN payment_reference_ledger l ON l.order_id=p.id AND l.reference_upper=$7 WHERE p.user_id=u.telegram_id AND NOT p.is_test AND (upper(p.transaction_reference)=$7 OR l.reference_upper=$7)))) AND ($2='' OR ($2='blocked' AND u.blocked) OR ($2='active' AND u.approved AND NOT u.blocked AND u.plan_expires_at>now()) OR ($2='inactive' AND NOT u.blocked AND (NOT u.approved OR COALESCE(u.plan_expires_at<=now(),true)))) ORDER BY u.created_at DESC,u.telegram_id DESC LIMIT $3 OFFSET $4`, q, state, l+1, o, w.app.contactHash("phone", normalizeContactPhone(q)), w.app.contactHash("email", normalizeContactEmail(q)), reference)
	if e != nil {
		webErr(rw, e)
		return
	}
	defer rows.Close()
	items := []webUser{}
	for rows.Next() {
		u, e := w.scanWebUser(rows)
		if e != nil {
			webErr(rw, e)
			return
		}
		items = append(items, u)
	}
	if e = rows.Err(); e != nil {
		webErr(rw, e)
		return
	}
	more := len(items) > l
	if more {
		items = items[:l]
	}
	adminJSON(rw, 200, map[string]any{"items": items, "has_more": more})
}
func (w *webAdmin) user(rw http.ResponseWriter, r *http.Request, idstr string) {
	id, e := idValue(idstr)
	if e != nil {
		adminError(rw, 400, "Invalid user ID.")
		return
	}
	u, e := w.scanWebUser(w.app.db.QueryRow(r.Context(), webUserSelect+`WHERE u.telegram_id=$1`, id))
	if errors.Is(e, pgx.ErrNoRows) {
		adminError(rw, 404, "User not found.")
		return
	}
	if e != nil {
		webErr(rw, e)
		return
	}
	adminJSON(rw, 200, u)
}
func (w *webAdmin) plans(rw http.ResponseWriter, r *http.Request) {
	rows, e := w.app.db.Query(r.Context(), `SELECT p.name,p.price_paise/100,p.daily_limit,p.days,p.active,(SELECT count(*) FROM bot_users u WHERE u.plan_name=p.name AND u.approved AND NOT u.blocked AND u.plan_expires_at>now()) FROM plans p ORDER BY p.price_paise,p.name`)
	if e != nil {
		webErr(rw, e)
		return
	}
	defer rows.Close()
	items := []map[string]any{}
	for rows.Next() {
		var p webPlan
		var users int
		if e = rows.Scan(&p.Name, &p.Price, &p.Limit, &p.Days, &p.Active, &users); e != nil {
			webErr(rw, e)
			return
		}
		items = append(items, map[string]any{"name": p.Name, "price_inr": p.Price, "daily_limit": p.Limit, "days": p.Days, "active": p.Active, "users": users})
	}
	if e = rows.Err(); e != nil {
		webErr(rw, e)
		return
	}
	adminJSON(rw, 200, map[string]any{"items": items})
}

var webPlanName = regexp.MustCompile(`^[A-Za-z0-9_-]{1,32}$`)

func (w *webAdmin) savePlan(rw http.ResponseWriter, r *http.Request, actor int64, old string) {
	var p webPlan
	if adminBody(r, &p) != nil || !webPlanName.MatchString(p.Name) || p.Price < 1 || p.Price > 100000000 || p.Limit < 1 || p.Limit > 100000 || p.Days < 1 || p.Days > 3650 || (old != "" && !webPlanName.MatchString(old)) {
		adminError(rw, 400, "Check the plan name, price, allowance and validity.")
		return
	}
	tx, e := w.app.db.Begin(r.Context())
	if e != nil {
		webErr(rw, e)
		return
	}
	defer tx.Rollback(r.Context())
	if old == "" {
		_, e = tx.Exec(r.Context(), `INSERT INTO plans(name,price_paise,daily_limit,days,active) VALUES($1,$2,$3,$4,$5)`, p.Name, p.Price*100, p.Limit, p.Days, p.Active)
	} else {
		var tag pgconn.CommandTag
		tag, e = tx.Exec(r.Context(), `UPDATE plans SET name=$2,price_paise=$3,daily_limit=$4,days=$5,active=$6,updated_at=now() WHERE name=$1`, old, p.Name, p.Price*100, p.Limit, p.Days, p.Active)
		if e == nil && tag.RowsAffected() == 0 {
			adminError(rw, 404, "Plan not found.")
			return
		}
		if e == nil && old != p.Name {
			_, e = tx.Exec(r.Context(), `UPDATE bot_users SET plan_name=$2 WHERE plan_name=$1`, old, p.Name)
		}
	}
	if e == nil {
		e = auditWeb(r.Context(), tx, actor, "plan_saved", p.Name, "Plan terms changed; existing allowances and orders remain unchanged")
	}
	if e == nil {
		e = tx.Commit(r.Context())
	}
	if e != nil {
		webErr(rw, e)
		return
	}
	adminJSON(rw, 200, map[string]bool{"ok": true})
}
func (w *webAdmin) orders(rw http.ResponseWriter, r *http.Request) {
	l, o := queryLimit(r)
	status := r.URL.Query().Get("status")
	if status != "" && status != "awaiting_reference" && status != "pending_review" && status != "approved" && status != "rejected" {
		adminError(rw, 400, "Invalid status.")
		return
	}
	rows, e := w.app.db.Query(r.Context(), `SELECT p.id::text,p.user_id::text,u.username,p.plan_name,p.amount_paise,p.daily_limit,p.plan_days,p.status,COALESCE(p.transaction_reference,''),p.review_started_at IS NOT NULL,p.created_at,u.plan_name,u.plan_expires_at,COALESCE(u.approved AND u.plan_expires_at>now(),false) FROM payment_orders p JOIN bot_users u ON u.telegram_id=p.user_id WHERE NOT p.is_test AND ($1='' OR p.status=$1) ORDER BY CASE WHEN p.status='pending_review' THEN 0 ELSE 1 END,p.created_at DESC,p.id DESC LIMIT $2 OFFSET $3`, status, l+1, o)
	if e != nil {
		webErr(rw, e)
		return
	}
	defer rows.Close()
	items := []webOrder{}
	for rows.Next() {
		var v webOrder
		if e = rows.Scan(&v.ID, &v.UserID, &v.Username, &v.Plan, &v.Amount, &v.Limit, &v.Days, &v.Status, &v.Reference, &v.Reviewing, &v.Created, &v.CurrentPlan, &v.CurrentExpires, &v.CurrentActive); e != nil {
			webErr(rw, e)
			return
		}
		items = append(items, v)
	}
	if e = rows.Err(); e != nil {
		webErr(rw, e)
		return
	}
	more := len(items) > l
	if more {
		items = items[:l]
	}
	adminJSON(rw, 200, map[string]any{"items": items, "has_more": more})
}
func (w *webAdmin) userAction(rw http.ResponseWriter, r *http.Request, actor int64, idstr, action string) {
	id, e := idValue(idstr)
	if e != nil {
		adminError(rw, 400, "Invalid user ID.")
		return
	}
	var in struct {
		Plan       string `json:"plan"`
		DailyLimit int    `json:"daily_limit"`
		Days       int    `json:"days"`
	}
	if adminBody(r, &in) != nil {
		adminError(rw, 400, "Invalid request.")
		return
	}
	tx, e := w.app.db.Begin(r.Context())
	if e != nil {
		webErr(rw, e)
		return
	}
	defer tx.Rollback(r.Context())
	var exists int64
	e = tx.QueryRow(r.Context(), `SELECT telegram_id FROM bot_users WHERE telegram_id=$1 FOR UPDATE`, id).Scan(&exists)
	if errors.Is(e, pgx.ErrNoRows) {
		adminError(rw, 404, "User not found.")
		return
	}
	if e != nil {
		webErr(rw, e)
		return
	}
	detail := ""
	notice := ""
	switch action {
	case "block":
		_, e = tx.Exec(r.Context(), `UPDATE bot_users SET blocked=true WHERE telegram_id=$1`, id)
		notice = "Your account has been blocked. Contact support for help."
	case "unblock":
		_, e = tx.Exec(r.Context(), `UPDATE bot_users SET blocked=false WHERE telegram_id=$1`, id)
		notice = "Your account has been unblocked. Open My account to check your access."
	case "assign":
		if !webPlanName.MatchString(in.Plan) {
			adminError(rw, 400, "Select an active plan.")
			return
		}
		var tag pgconn.CommandTag
		tag, e = tx.Exec(r.Context(), `UPDATE bot_users SET approved=true,region='pan-india',plan_name=p.name,daily_limit=p.daily_limit,plan_expires_at=clock_timestamp()+(p.days*interval '1 day') FROM plans p WHERE telegram_id=$1 AND p.name=$2 AND p.active`, id, in.Plan)
		if e == nil && tag.RowsAffected() == 0 {
			adminError(rw, 404, "Active plan not found.")
			return
		}
		detail = "plan=" + in.Plan
		notice = "Your " + in.Plan + " plan is active. Open My account to check your allowance."
	case "custom":
		if in.DailyLimit < 1 || in.DailyLimit > 100000 || in.Days < 1 || in.Days > 3650 || !webPlanName.MatchString(in.Plan) {
			adminError(rw, 400, "Check the plan name, allowance and days.")
			return
		}
		_, e = tx.Exec(r.Context(), `UPDATE bot_users SET approved=true,region='pan-india',plan_name=$2,daily_limit=$3,plan_expires_at=clock_timestamp()+($4*interval '1 day') WHERE telegram_id=$1`, id, in.Plan, in.DailyLimit, in.Days)
		detail = fmt.Sprintf("plan=%s limit=%d days=%d", in.Plan, in.DailyLimit, in.Days)
		notice = "Your access has been updated. Open My account to check your allowance."
	case "limit":
		if in.DailyLimit < 1 || in.DailyLimit > 100000 {
			adminError(rw, 400, "Enter a daily limit between 1 and 100000.")
			return
		}
		_, e = tx.Exec(r.Context(), `UPDATE bot_users SET daily_limit=$2 WHERE telegram_id=$1`, id, in.DailyLimit)
		detail = fmt.Sprintf("daily limit=%d", in.DailyLimit)
		notice = "Your daily search allowance has been updated. Open My account to check it."
	case "reset":
		var busy bool
		e = tx.QueryRow(r.Context(), `SELECT EXISTS(SELECT 1 FROM search_requests WHERE telegram_id=$1 AND state='reserved')`, id).Scan(&busy)
		if e == nil && busy {
			adminError(rw, 409, "This user has a search in progress. Try again shortly.")
			return
		}
		if e == nil {
			_, e = tx.Exec(r.Context(), `INSERT INTO quota_resets(telegram_id,quota_day,reset_at,admin_id) VALUES($1,(clock_timestamp() AT TIME ZONE 'Asia/Kolkata')::date,clock_timestamp(),$2) ON CONFLICT(telegram_id,quota_day) DO UPDATE SET reset_at=excluded.reset_at,admin_id=excluded.admin_id`, id, actor)
		}
		detail = "Today’s allowance reset; history preserved"
	default:
		adminError(rw, 404, "Action not found.")
		return
	}
	if e == nil {
		e = auditWeb(r.Context(), tx, actor, "user_"+action, idstr, detail)
	}
	if e == nil {
		e = tx.Commit(r.Context())
	}
	if e != nil {
		webErr(rw, e)
		return
	}
	notified := true
	if notice != "" {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		notified = w.app.send(ctx, id, notice) == nil
	}
	adminJSON(rw, 200, map[string]any{"ok": true, "notification_sent": notified})
}
func (w *webAdmin) orderAction(rw http.ResponseWriter, r *http.Request, actor int64, idstr, action string) {
	id, e := idValue(idstr)
	if e != nil {
		adminError(rw, 400, "Invalid order ID.")
		return
	}
	var in struct {
		Reference      string     `json:"reference"`
		Plan           string     `json:"plan"`
		Amount         int64      `json:"amount_paise"`
		Limit          int        `json:"daily_limit"`
		Days           int        `json:"days"`
		Reason         string     `json:"reason"`
		Replace        bool       `json:"replace"`
		CurrentPlan    string     `json:"current_plan"`
		CurrentExpires *time.Time `json:"current_expires_at"`
		NewPlan        string     `json:"new_plan"`
	}
	if adminBody(r, &in) != nil {
		adminError(rw, 400, "Invalid request.")
		return
	}
	tx, e := w.app.db.Begin(r.Context())
	if e != nil {
		webErr(rw, e)
		return
	}
	defer tx.Rollback(r.Context())
	var o paymentOrder
	var reviewing bool
	e = tx.QueryRow(r.Context(), `SELECT id,user_id,plan_name,amount_paise,daily_limit,plan_days,status,COALESCE(transaction_reference,''),review_started_at IS NOT NULL FROM payment_orders WHERE id=$1 AND NOT is_test FOR UPDATE`, id).Scan(&o.ID, &o.UserID, &o.Plan, &o.Amount, &o.Limit, &o.Days, &o.Status, &o.Reference, &reviewing)
	if errors.Is(e, pgx.ErrNoRows) {
		adminError(rw, 404, "Order not found.")
		return
	}
	if e != nil {
		webErr(rw, e)
		return
	}
	if o.Status != "pending_review" {
		adminError(rw, 409, "This order is not awaiting review.")
		return
	}
	if in.Reference != o.Reference || in.Plan != o.Plan || in.Amount != o.Amount || in.Limit != o.Limit || in.Days != o.Days {
		adminError(rw, 409, "The payment details changed. Refresh and review the current reference and terms.")
		return
	}
	notice := ""
	detail := fmt.Sprintf("order=%d plan=%s amount=%d", id, o.Plan, o.Amount)
	switch action {
	case "plan":
		if !webPlanName.MatchString(in.NewPlan) {
			adminError(rw, 400, "Select an active plan.")
			return
		}
		var tag pgconn.CommandTag
		tag, e = tx.Exec(r.Context(), `UPDATE payment_orders o SET plan_name=p.name,amount_paise=p.price_paise,daily_limit=p.daily_limit,plan_days=p.days FROM plans p WHERE o.id=$1 AND p.name=$2 AND p.active AND p.price_paise>0`, id, in.NewPlan)
		if e == nil && tag.RowsAffected() == 0 {
			adminError(rw, 404, "Active plan not found.")
			return
		}
		detail += " corrected_plan=" + in.NewPlan
		notice = "Your payment request plan was updated. Open Payment status for details."
	case "review":
		if reviewing {
			adminError(rw, 409, "Review already started.")
			return
		}
		_, e = tx.Exec(r.Context(), `UPDATE payment_orders SET review_started_at=clock_timestamp() WHERE id=$1`, id)
		notice = "Payment review started. Your reference is locked while the administrator checks your payment."
	case "reject":
		reason := strings.TrimSpace(in.Reason)
		if len(reason) < 3 || len(reason) > 200 {
			adminError(rw, 400, "Enter a reason between 3 and 200 characters.")
			return
		}
		_, e = tx.Exec(r.Context(), `UPDATE payment_orders SET status='rejected',review_reason=$2,review_admin_id=$3,reviewed_at=now() WHERE id=$1`, id, reason, actor)
		detail += " reason=" + reason
		notice = "Payment not approved\n\n" + reason + "\n\nContact /support if you need help."
	case "approve":
		var blocked, active bool
		var oldPlan string
		var oldExpiry *time.Time
		e = tx.QueryRow(r.Context(), `SELECT blocked,COALESCE(approved AND plan_expires_at>now(),false),plan_name,plan_expires_at FROM bot_users WHERE telegram_id=$1 FOR UPDATE`, o.UserID).Scan(&blocked, &active, &oldPlan, &oldExpiry)
		if e != nil {
			break
		}
		if blocked {
			adminError(rw, 409, "This account is blocked.")
			return
		}
		if active {
			if !in.Replace || in.CurrentPlan != oldPlan || in.CurrentExpires == nil || oldExpiry == nil || !in.CurrentExpires.Equal(*oldExpiry) {
				adminError(rw, 409, "The user has an active plan. Refresh and confirm replacement; today’s usage carries over.")
				return
			}
		} else if in.Replace {
			adminError(rw, 409, "The user no longer has the active plan shown. Refresh and review.")
			return
		}
		_, e = tx.Exec(r.Context(), `UPDATE bot_users SET approved=true,region='pan-india',daily_limit=$2,plan_name=$3,plan_expires_at=now()+($4*interval '1 day') WHERE telegram_id=$1`, o.UserID, o.Limit, o.Plan, o.Days)
		if e == nil {
			_, e = tx.Exec(r.Context(), `UPDATE payment_orders SET status='approved',region='pan-india',review_admin_id=$2,reviewed_at=now() WHERE id=$1`, id, actor)
		}
		if active {
			detail += " replacement; daily usage retained"
		}
		notice = "Your " + o.Plan + " plan is active. Open My account to see your allowance."
	default:
		adminError(rw, 404, "Action not found.")
		return
	}
	if e == nil {
		e = auditWeb(r.Context(), tx, actor, "order_"+action, idstr, detail)
	}
	if e == nil {
		e = tx.Commit(r.Context())
	}
	if e != nil {
		webErr(rw, e)
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	notified := w.app.send(ctx, o.UserID, notice) == nil
	adminJSON(rw, 200, map[string]any{"ok": true, "notification_sent": notified})
}
func (w *webAdmin) history(rw http.ResponseWriter, r *http.Request, actor int64) {
	l, o := queryLimit(r)
	user := strings.TrimSpace(r.URL.Query().Get("user_id"))
	if user != "" {
		if _, e := idValue(user); e != nil {
			adminError(rw, 400, "Invalid user ID.")
			return
		}
	}
	if e := w.auditRead(r.Context(), actor, "history_view", user); e != nil {
		webErr(rw, e)
		return
	}
	rows, e := w.app.db.Query(r.Context(), `SELECT s.update_id::text,s.telegram_id::text,u.username,s.search_type,s.masked_value,s.encrypted_value,s.outcome,s.result_count,s.created_at,EXISTS(SELECT 1 FROM search_deliveries d WHERE d.update_id=s.update_id AND d.status='delivered' AND (EXISTS(SELECT 1 FROM web_admin_results a WHERE a.update_id=s.update_id AND a.expires_at>now()) OR EXISTS(SELECT 1 FROM search_reports r WHERE r.update_id=s.update_id AND r.expires_at>now() AND (s.created_at AT TIME ZONE 'Asia/Kolkata')::date=(clock_timestamp() AT TIME ZONE 'Asia/Kolkata')::date))) FROM search_requests s JOIN bot_users u ON u.telegram_id=s.telegram_id WHERE ($1='' OR s.telegram_id::text=$1) ORDER BY s.created_at DESC,s.update_id DESC LIMIT $2 OFFSET $3`, user, l+1, o)
	if e != nil {
		webErr(rw, e)
		return
	}
	defer rows.Close()
	items := []webHistory{}
	for rows.Next() {
		var h webHistory
		var encrypted []byte
		if e = rows.Scan(&h.ID, &h.UserID, &h.Username, &h.Kind, &h.Query, &encrypted, &h.Outcome, &h.Count, &h.Created, &h.ReportAvailable); e != nil {
			webErr(rw, e)
			return
		}
		if len(encrypted) > 0 {
			uid, _ := strconv.ParseInt(h.UserID, 10, 64)
			id, _ := strconv.ParseInt(h.ID, 10, 64)
			if v, x := w.app.decryptHistory(uid, id, h.Kind, encrypted); x == nil {
				h.Query = v
			} else {
				h.Query = "[Unable to decrypt]"
			}
		}
		items = append(items, h)
	}
	if e = rows.Err(); e != nil {
		webErr(rw, e)
		return
	}
	more := len(items) > l
	if more {
		items = items[:l]
	}
	adminJSON(rw, 200, map[string]any{"items": items, "has_more": more})
}
func (w *webAdmin) result(rw http.ResponseWriter, r *http.Request, actor int64, idstr string) {
	id, e := idValue(idstr)
	if e != nil {
		adminError(rw, 400, "Invalid search ID.")
		return
	}
	if e = w.auditRead(r.Context(), actor, "result_view", idstr); e != nil {
		webErr(rw, e)
		return
	}
	var uid int64
	var encrypted []byte
	e = w.app.db.QueryRow(r.Context(), `SELECT s.telegram_id,COALESCE(a.encrypted_result,r.encrypted_result) FROM search_requests s JOIN search_deliveries d ON d.update_id=s.update_id LEFT JOIN web_admin_results a ON a.update_id=s.update_id AND a.expires_at>now() LEFT JOIN search_reports r ON r.update_id=s.update_id AND r.expires_at>now() AND (s.created_at AT TIME ZONE 'Asia/Kolkata')::date=(clock_timestamp() AT TIME ZONE 'Asia/Kolkata')::date WHERE s.update_id=$1 AND d.status='delivered' AND (a.update_id IS NOT NULL OR r.update_id IS NOT NULL)`, id).Scan(&uid, &encrypted)
	if errors.Is(e, pgx.ErrNoRows) {
		adminError(rw, 404, "Result is unavailable or has expired.")
		return
	}
	if e != nil {
		webErr(rw, e)
		return
	}
	data, e := w.app.decryptDelivery(uid, id, encrypted)
	if e != nil || len(data) != 1 {
		adminError(rw, 500, "Result cannot be decrypted.")
		return
	}
	var v searchResult
	if e = json.Unmarshal([]byte(data[0]), &v); e != nil {
		adminError(rw, 500, "Result cannot be read.")
		return
	}
	adminJSON(rw, 200, v)
}
func (w *webAdmin) audit(rw http.ResponseWriter, r *http.Request) {
	l, o := queryLimit(r)
	rows, e := w.app.db.Query(r.Context(), `SELECT admin_id::text,action,target,detail,created_at FROM web_admin_audit ORDER BY created_at DESC,id DESC LIMIT $1 OFFSET $2`, l+1, o)
	if e != nil {
		webErr(rw, e)
		return
	}
	defer rows.Close()
	items := []map[string]any{}
	for rows.Next() {
		var actor, action, target, detail string
		var created time.Time
		if e = rows.Scan(&actor, &action, &target, &detail, &created); e != nil {
			webErr(rw, e)
			return
		}
		items = append(items, map[string]any{"admin_id": actor, "action": action, "target": target, "detail": detail, "created_at": created})
	}
	if e = rows.Err(); e != nil {
		webErr(rw, e)
		return
	}
	more := len(items) > l
	if more {
		items = items[:l]
	}
	adminJSON(rw, 200, map[string]any{"items": items, "has_more": more})
}
