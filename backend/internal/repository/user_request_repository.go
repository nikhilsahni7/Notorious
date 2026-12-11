package repository

import (
	"context"
	"time"

	"notorious-backend/internal/database"
	"notorious-backend/internal/models"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

type UserRequestRepository struct {
	db *database.DB
}

func NewUserRequestRepository(db *database.DB) *UserRequestRepository {
	return &UserRequestRepository{db: db}
}

func (r *UserRequestRepository) Create(ctx context.Context, req *models.UserRequest) error {
	if req.Platform == "" {
		req.Platform = "knotorious"
	}
	query := `
		INSERT INTO user_requests (
			email, name, phone, platform, requested_searches_per_day,
			ip_address, country, city, device_type, browser, os, user_agent
		)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12)
		RETURNING id, created_at, status
	`

	return r.db.Pool.QueryRow(ctx, query,
		req.Email,
		req.Name,
		req.Phone,
		req.Platform,
		req.RequestedSearchesPerDay,
		req.IPAddress,
		req.Country,
		req.City,
		req.DeviceType,
		req.Browser,
		req.OS,
		req.UserAgent,
	).Scan(&req.ID, &req.CreatedAt, &req.Status)
}

func (r *UserRequestRepository) GetByID(ctx context.Context, id uuid.UUID) (*models.UserRequest, error) {
	var req models.UserRequest
	query := `
		SELECT id, email, name, phone, COALESCE(platform, 'knotorious') as platform,
		       requested_searches_per_day, status, created_at, admin_notes,
		       ip_address, country, city, device_type, browser, os, user_agent
		FROM user_requests
		WHERE id = $1
	`

	err := r.db.Pool.QueryRow(ctx, query, id).Scan(
		&req.ID,
		&req.Email,
		&req.Name,
		&req.Phone,
		&req.Platform,
		&req.RequestedSearchesPerDay,
		&req.Status,
		&req.CreatedAt,
		&req.AdminNotes,
		&req.IPAddress,
		&req.Country,
		&req.City,
		&req.DeviceType,
		&req.Browser,
		&req.OS,
		&req.UserAgent,
	)

	if err == pgx.ErrNoRows {
		return nil, nil
	}

	return &req, err
}

func (r *UserRequestRepository) ListByStatus(ctx context.Context, status string, limit, offset int) ([]*models.UserRequest, error) {
	requests := make([]*models.UserRequest, 0)
	query := `
		SELECT id, email, name, phone, COALESCE(platform, 'knotorious') as platform,
		       requested_searches_per_day, status, created_at, admin_notes,
		       ip_address, country, city, device_type, browser, os, user_agent
		FROM user_requests
		WHERE status = $1
		ORDER BY created_at DESC
		LIMIT $2 OFFSET $3
	`

	rows, err := r.db.Pool.Query(ctx, query, status, limit, offset)
	if err != nil {
		return requests, err
	}
	defer rows.Close()

	for rows.Next() {
		var req models.UserRequest
		if err := rows.Scan(
			&req.ID,
			&req.Email,
			&req.Name,
			&req.Phone,
			&req.Platform,
			&req.RequestedSearchesPerDay,
			&req.Status,
			&req.CreatedAt,
			&req.AdminNotes,
			&req.IPAddress,
			&req.Country,
			&req.City,
			&req.DeviceType,
			&req.Browser,
			&req.OS,
			&req.UserAgent,
		); err != nil {
			return requests, err
		}
		requests = append(requests, &req)
	}

	return requests, rows.Err()
}

func (r *UserRequestRepository) CountByStatus(ctx context.Context, status string) (int, error) {
	var count int
	query := `SELECT COUNT(*) FROM user_requests WHERE status = $1`
	err := r.db.Pool.QueryRow(ctx, query, status).Scan(&count)
	return count, err
}

func (r *UserRequestRepository) UpdateStatus(ctx context.Context, id uuid.UUID, status string, adminNote *string, reviewedBy *uuid.UUID, reviewedAt *time.Time) error {
	query := `
		UPDATE user_requests
		SET status = $1, admin_note = $2, reviewed_by = $3, reviewed_at = $4, admin_notes = $2
		WHERE id = $5
	`
	_, err := r.db.Pool.Exec(ctx, query, status, adminNote, reviewedBy, reviewedAt, id)
	return err
}

func (r *UserRequestRepository) Delete(ctx context.Context, id uuid.UUID) error {
	query := `DELETE FROM user_requests WHERE id = $1`
	_, err := r.db.Pool.Exec(ctx, query, id)
	return err
}
