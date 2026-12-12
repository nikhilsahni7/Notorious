package repository

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"notorious-backend/internal/database"
	"notorious-backend/internal/models"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// ErrUserNotFound is returned when a user lookup by ID or email finds no matching row.
var ErrUserNotFound = errors.New("user not found")

type UserRepository struct {
	db *database.DB
}

func NewUserRepository(db *database.DB) *UserRepository {
	return &UserRepository{db: db}
}

func (r *UserRepository) Create(ctx context.Context, user *models.User) error {
	normalizedEmail := strings.ToLower(strings.TrimSpace(user.Email))
	normalizedPhone := strings.TrimSpace(user.Phone)

	platform := strings.ToLower(strings.TrimSpace(user.Platform))
	if platform == "" {
		platform = "knotorious"
	}
	user.Platform = platform

	query := `
		INSERT INTO users (email, password_hash, name, phone, role, region, platform, daily_search_limit, is_active, device_limit)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
		RETURNING id, created_at, updated_at, searches_used_today, last_reset_date
	`

	return r.db.Pool.QueryRow(ctx, query,
		normalizedEmail,
		user.PasswordHash,
		user.Name,
		normalizedPhone,
		user.Role,
		user.Region,
		platform,
		user.DailySearchLimit,
		user.IsActive,
		user.DeviceLimit,
	).Scan(&user.ID, &user.CreatedAt, &user.UpdatedAt, &user.SearchesUsedToday, &user.LastResetDate)
}

func (r *UserRepository) GetByEmail(ctx context.Context, email string) (*models.User, error) {
	var user models.User
	query := `
		SELECT id, email, password_hash, name, COALESCE(phone, '') as phone, role, daily_search_limit,
		       searches_used_today, is_active, COALESCE(linked_search_enabled, false) as linked_search_enabled,
		       created_at, updated_at, last_reset_date,
		       COALESCE(last_search_query, '') as last_search_query,
		       COALESCE(region, 'pan-india') as region,
		       COALESCE(platform, 'knotorious') as platform,
		       device_limit
		FROM users
		WHERE lower(trim(email)) = lower(trim($1))
	`

	err := r.db.Pool.QueryRow(ctx, query, email).Scan(
		&user.ID,
		&user.Email,
		&user.PasswordHash,
		&user.Name,
		&user.Phone,
		&user.Role,
		&user.DailySearchLimit,
		&user.SearchesUsedToday,
		&user.IsActive,
		&user.LinkedSearchEnabled,
		&user.CreatedAt,
		&user.UpdatedAt,
		&user.LastResetDate,
		&user.LastSearchQuery,
		&user.Region,
		&user.Platform,
		&user.DeviceLimit,
	)

	if err == pgx.ErrNoRows {
		return nil, ErrUserNotFound
	}

	return &user, err
}

func (r *UserRepository) GetByID(ctx context.Context, id uuid.UUID) (*models.User, error) {
	var user models.User
	query := `
		SELECT id, email, password_hash, name, COALESCE(phone, '') as phone, role, daily_search_limit,
		       searches_used_today, is_active, COALESCE(linked_search_enabled, false) as linked_search_enabled,
		       created_at, updated_at, last_reset_date,
		       COALESCE(last_search_query, '') as last_search_query,
		       COALESCE(region, 'pan-india') as region,
		       COALESCE(platform, 'knotorious') as platform,
		       device_limit,
		       notification_prefs
		FROM users
		WHERE id = $1
	`

	err := r.db.Pool.QueryRow(ctx, query, id).Scan(
		&user.ID,
		&user.Email,
		&user.PasswordHash,
		&user.Name,
		&user.Phone,
		&user.Role,
		&user.DailySearchLimit,
		&user.SearchesUsedToday,
		&user.IsActive,
		&user.LinkedSearchEnabled,
		&user.CreatedAt,
		&user.UpdatedAt,
		&user.LastResetDate,
		&user.LastSearchQuery,
		&user.Region,
		&user.Platform,
		&user.DeviceLimit,
		&user.NotificationPrefs,
	)

	if err == pgx.ErrNoRows {
		return nil, ErrUserNotFound
	}

	return &user, err
}

func (r *UserRepository) Update(ctx context.Context, user *models.User) error {
	platform := strings.ToLower(strings.TrimSpace(user.Platform))
	if platform == "" {
		platform = "knotorious"
	}
	user.Platform = platform

	query := `
		UPDATE users
		SET name = $1, phone = $2, region = $3, platform = $4, daily_search_limit = $5, is_active = $6,
		    linked_search_enabled = $7, updated_at = $8, device_limit = $9
		WHERE id = $10
	`

	user.UpdatedAt = time.Now()
	_, err := r.db.Pool.Exec(ctx, query,
		user.Name,
		user.Phone,
		user.Region,
		platform,
		user.DailySearchLimit,
		user.IsActive,
		user.LinkedSearchEnabled,
		user.UpdatedAt,
		user.DeviceLimit,
		user.ID,
	)

	return err
}

func (r *UserRepository) UpdatePassword(ctx context.Context, userID uuid.UUID, passwordHash string) error {
	query := `UPDATE users SET password_hash = $1, updated_at = $2 WHERE id = $3`
	_, err := r.db.Pool.Exec(ctx, query, passwordHash, time.Now(), userID)
	return err
}

func (r *UserRepository) Delete(ctx context.Context, id uuid.UUID) error {
	query := `DELETE FROM users WHERE id = $1`
	_, err := r.db.Pool.Exec(ctx, query, id)
	return err
}

func (r *UserRepository) buildListFilters(role, region, search, status string) (string, []interface{}) {
	conditions := make([]string, 0)
	args := make([]interface{}, 0)
	argIdx := 1

	if role != "" {
		conditions = append(conditions, fmt.Sprintf("role = $%d", argIdx))
		args = append(args, role)
		argIdx++
	}

	if region != "" && region != "all" {
		conditions = append(conditions, fmt.Sprintf("COALESCE(region, 'pan-india') = $%d", argIdx))
		args = append(args, region)
		argIdx++
	}

	if search != "" {
		pattern := "%" + search + "%"
		conditions = append(conditions, fmt.Sprintf(
			"(name ILIKE $%d OR email ILIKE $%d OR COALESCE(phone, '') ILIKE $%d)",
			argIdx, argIdx, argIdx,
		))
		args = append(args, pattern)
		argIdx++
	}
	if status == "active" || status == "inactive" {
		conditions = append(conditions, fmt.Sprintf("is_active = $%d", argIdx))
		args = append(args, status == "active")
	}

	where := ""
	if len(conditions) > 0 {
		where = "WHERE " + strings.Join(conditions, " AND ")
	}

	return where, args
}

func (r *UserRepository) List(ctx context.Context, role, region, search, status, platform string, limit, offset int) ([]*models.User, int, error) {
	return r.ListSorted(ctx, role, region, search, status, platform, "", limit, offset)
}

func (r *UserRepository) ListSorted(ctx context.Context, role, region, search, status, platform, sortBy string, limit, offset int) ([]*models.User, int, error) {
	users := make([]*models.User, 0)
	where, args := r.buildListFilters(role, region, search, status)
	if platform != "" && platform != "all" {
		argIdx := len(args) + 1
		cond := fmt.Sprintf("COALESCE(platform, 'knotorious') = $%d", argIdx)
		if where == "" {
			where = "WHERE " + cond
		} else {
			where += " AND " + cond
		}
		args = append(args, platform)
	}

	countQuery := "SELECT COUNT(*) FROM users " + where
	var total int
	if err := r.db.Pool.QueryRow(ctx, countQuery, args...).Scan(&total); err != nil {
		return users, 0, err
	}

	orderClause := "ORDER BY created_at DESC"
	if sortBy == "knightout_first" {
		orderClause = "ORDER BY CASE WHEN COALESCE(platform, 'knotorious') = 'knightout' THEN 0 ELSE 1 END, created_at DESC"
	}

	argIdx := len(args) + 1
	query := fmt.Sprintf(`
		SELECT id, email, password_hash, name, COALESCE(phone, '') as phone, role, daily_search_limit,
		       searches_used_today, is_active, COALESCE(linked_search_enabled, false) as linked_search_enabled,
		       created_at, updated_at, last_reset_date,
		       COALESCE(last_search_query, '') as last_search_query,
		       COALESCE(region, 'pan-india') as region,
		       COALESCE(platform, 'knotorious') as platform,
		       device_limit
		FROM users
		%s
		%s
		LIMIT $%d OFFSET $%d
	`, where, orderClause, argIdx, argIdx+1)

	listArgs := append(append([]interface{}{}, args...), limit, offset)
	rows, err := r.db.Pool.Query(ctx, query, listArgs...)
	if err != nil {
		return users, 0, err
	}
	defer rows.Close()

	for rows.Next() {
		var user models.User
		if err := rows.Scan(
			&user.ID,
			&user.Email,
			&user.PasswordHash,
			&user.Name,
			&user.Phone,
			&user.Role,
			&user.DailySearchLimit,
			&user.SearchesUsedToday,
			&user.IsActive,
			&user.LinkedSearchEnabled,
			&user.CreatedAt,
			&user.UpdatedAt,
			&user.LastResetDate,
			&user.LastSearchQuery,
			&user.Region,
			&user.Platform,
			&user.DeviceLimit,
		); err != nil {
			return users, 0, err
		}
		users = append(users, &user)
	}

	return users, total, rows.Err()
}

// CountByRegion returns user counts grouped by region, optionally filtered by search/role.
func (r *UserRepository) CountByRegion(ctx context.Context, role, search, status string) (map[string]int, error) {
	where, args := r.buildListFilters(role, "", search, status)

	query := `
		SELECT COALESCE(region, 'pan-india') as region, COUNT(*)
		FROM users
		` + where + `
		GROUP BY COALESCE(region, 'pan-india')
	`

	rows, err := r.db.Pool.Query(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	counts := map[string]int{
		"all":       0,
		"pan-india": 0,
		"delhi-ncr": 0,
	}

	for rows.Next() {
		var region string
		var count int
		if err := rows.Scan(&region, &count); err != nil {
			return nil, err
		}
		counts[region] = count
		counts["all"] += count
	}

	return counts, rows.Err()
}

// ErrSearchLimitExceeded is returned by ConsumeSearchCredit when the user has
// already used their full daily search quota for the current IST day.
var ErrSearchLimitExceeded = errors.New("daily search limit exceeded")

// todayISTExpr is the SQL expression for the current calendar day in IST.
// The backend runs with no TZ configured (so the DB session is UTC), therefore
// every daily-limit decision must resolve "today" against Asia/Kolkata
// explicitly instead of the session date.
const todayISTExpr = `(now() AT TIME ZONE 'Asia/Kolkata')::date`

func (r *UserRepository) ResetDailyUsage(ctx context.Context, userID uuid.UUID) error {
	result, err := r.db.Pool.Exec(ctx, `UPDATE users SET searches_used_today = 0, last_reset_date = `+todayISTExpr+`, updated_at = now() WHERE id = $1`, userID)
	if err != nil {
		return err
	}
	if result.RowsAffected() == 0 {
		return ErrUserNotFound
	}
	return nil
}

// ConsumeSearchCredit atomically rolls the daily counter over to the current
// IST day when the stored reset date is stale, verifies the daily limit, and
// counts the search by incrementing the counter and storing the query.
//
// It is called only for searches that count towards the quota — searches that
// returned results and are not a repeat of the previous query. Zero-result and
// duplicate searches are free and use UpdateLastSearchQuery instead.
//
// Reset, limit check and increment live in a single UPDATE so concurrent
// searches cannot both observe the same usage and overshoot the limit. When no
// row is returned the limit has already been reached and no state changed; the
// caller maps ErrSearchLimitExceeded to HTTP 429.
func (r *UserRepository) ConsumeSearchCredit(ctx context.Context, userID uuid.UUID, query string) (used, limit int, err error) {
	sql := `
		UPDATE users
		SET searches_used_today = CASE
		        WHEN last_reset_date < ` + todayISTExpr + ` THEN 1
		        ELSE searches_used_today + 1
		    END,
		    last_reset_date = ` + todayISTExpr + `,
		    last_search_query = $2,
		    updated_at = NOW()
		WHERE id = $1
		  AND (last_reset_date < ` + todayISTExpr + `
		       OR searches_used_today < daily_search_limit)
		RETURNING searches_used_today, daily_search_limit
	`
	err = r.db.Pool.QueryRow(ctx, sql, userID, query).Scan(&used, &limit)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, 0, ErrSearchLimitExceeded
	}
	return used, limit, err
}

// UpdateLastSearchQuery records the user's most recent query for duplicate
// detection without touching the usage counter. Used by searches that do not
// count towards the quota (zero results, or a repeat of the previous query).
func (r *UserRepository) UpdateLastSearchQuery(ctx context.Context, userID uuid.UUID, query string) error {
	sql := `
		UPDATE users
		SET last_search_query = $1
		WHERE id = $2
	`
	_, err := r.db.Pool.Exec(ctx, sql, query, userID)
	return err
}

// ResetAllDailyLimits zeroes every counter that belongs to an earlier IST day.
// The comparison is done against the IST date so a UTC session date no longer
// triggers (or misses) the reset around the 00:00–05:30 IST window.
func (r *UserRepository) ResetAllDailyLimits(ctx context.Context) error {
	query := `
		UPDATE users
		SET searches_used_today = 0, last_reset_date = ` + todayISTExpr + `
		WHERE last_reset_date < ` + todayISTExpr + `
	`
	_, err := r.db.Pool.Exec(ctx, query)
	return err
}

// GetNotificationPrefs returns the user's stored notification preference map.
func (r *UserRepository) GetNotificationPrefs(ctx context.Context, userID uuid.UUID) (map[string]bool, error) {
	query := `SELECT notification_prefs FROM users WHERE id = $1`
	var prefs map[string]bool
	err := r.db.Pool.QueryRow(ctx, query, userID).Scan(&prefs)
	if err != nil {
		return nil, fmt.Errorf("failed to get notification prefs: %w", err)
	}
	if prefs == nil {
		prefs = map[string]bool{}
	}
	return prefs, nil
}

// UpdateNotificationPrefs atomically merges partial preferences with what is
// already stored (jsonb || with the overlapping-key merge in SQL, so
// concurrent updates cannot lose keys).
func (r *UserRepository) UpdateNotificationPrefs(ctx context.Context, userID uuid.UUID, update map[string]bool) (map[string]bool, error) {
	marshaled, err := json.Marshal(update)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal notification prefs: %w", err)
	}
	query := `
		UPDATE users
		SET notification_prefs = COALESCE(notification_prefs, '{}'::jsonb) || $1::jsonb,
		    updated_at = NOW()
		WHERE id = $2
		RETURNING notification_prefs
	`
	var prefs map[string]bool
	err = r.db.Pool.QueryRow(ctx, query, marshaled, userID).Scan(&prefs)
	if err != nil {
		return nil, fmt.Errorf("failed to update notification prefs: %w", err)
	}
	return prefs, nil
}

// GetQuotaResetOptInIDs returns active users who explicitly opted in to the
// scheduled quota-reset notification (notification_prefs.'quota_reset' = true).
func (r *UserRepository) GetQuotaResetOptInIDs(ctx context.Context) ([]uuid.UUID, error) {
	query := `
		SELECT id FROM users
		WHERE is_active = TRUE
		AND notification_prefs->>'quota_reset' = 'true'
	`
	rows, err := r.db.Pool.Query(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("failed to list quota-reset opt-ins: %w", err)
	}
	defer rows.Close()

	ids := []uuid.UUID{}
	for rows.Next() {
		var id uuid.UUID
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("failed to scan user id: %w", err)
		}
		ids = append(ids, id)
	}
	return ids, nil
}

// BulkUpdateStatus updates the is_active status for multiple users at once
func (r *UserRepository) BulkUpdateStatus(ctx context.Context, userIDs []uuid.UUID, isActive bool) (int64, error) {
	query := `
		UPDATE users
		SET is_active = $1, updated_at = $2
		WHERE id = ANY($3)
	`
	result, err := r.db.Pool.Exec(ctx, query, isActive, time.Now(), userIDs)
	if err != nil {
		return 0, err
	}
	return result.RowsAffected(), nil
}

// BulkDelete deletes multiple non-admin users in a single statement.
func (r *UserRepository) BulkDelete(ctx context.Context, userIDs []uuid.UUID) (int64, error) {
	query := `
		DELETE FROM users
		WHERE id = ANY($1) AND role != 'admin'
	`
	result, err := r.db.Pool.Exec(ctx, query, userIDs)
	if err != nil {
		return 0, err
	}
	return result.RowsAffected(), nil
}

func (r *UserRepository) CountTotal(ctx context.Context) (int, error) {
	var count int
	query := `SELECT COUNT(*) FROM users`
	err := r.db.Pool.QueryRow(ctx, query).Scan(&count)
	return count, err
}

func (r *UserRepository) CountActive(ctx context.Context) (int, error) {
	var count int
	query := `SELECT COUNT(*) FROM users WHERE is_active = true`
	err := r.db.Pool.QueryRow(ctx, query).Scan(&count)
	return count, err
}
