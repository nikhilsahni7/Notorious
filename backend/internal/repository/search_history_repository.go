package repository

import (
	"context"
	"encoding/json"
	"time"

	"notorious-backend/internal/database"
	"notorious-backend/internal/models"

	"github.com/google/uuid"
)

type SearchHistoryRepository struct {
	db *database.DB
}

func NewSearchHistoryRepository(db *database.DB) *SearchHistoryRepository {
	return &SearchHistoryRepository{db: db}
}

func (r *SearchHistoryRepository) Create(ctx context.Context, history *models.SearchHistory) error {
	topResultsJSON, err := json.Marshal(history.TopResults)
	if err != nil {
		return err
	}

	query := `
		INSERT INTO search_history (user_id, query, total_results, top_results)
		VALUES ($1, $2, $3, $4)
		RETURNING id, searched_at
	`

	return r.db.Pool.QueryRow(ctx, query,
		history.UserID,
		history.Query,
		history.TotalResults,
		topResultsJSON,
	).Scan(&history.ID, &history.SearchedAt)
}

func (r *SearchHistoryRepository) GetByUserID(ctx context.Context, userID uuid.UUID, limit, offset int) ([]*models.SearchHistory, error) {
	histories := make([]*models.SearchHistory, 0)
	query := `
		SELECT id, user_id, query, total_results, searched_at
		FROM search_history
		WHERE user_id = $1
		ORDER BY searched_at DESC
		LIMIT $2 OFFSET $3
	`

	rows, err := r.db.Pool.Query(ctx, query, userID, limit, offset)
	if err != nil {
		return histories, err
	}
	defer rows.Close()

	for rows.Next() {
		var history models.SearchHistory

		if err := rows.Scan(
			&history.ID,
			&history.UserID,
			&history.Query,
			&history.TotalResults,
			&history.SearchedAt,
		); err != nil {
			return histories, err
		}

		histories = append(histories, &history)
	}

	return histories, rows.Err()
}

func (r *SearchHistoryRepository) GetAllWithUsers(ctx context.Context, limit, offset int, search string) ([]*models.SearchHistoryWithUser, int, error) {
	histories := make([]*models.SearchHistoryWithUser, 0)

	countQuery := `
		SELECT COUNT(*)
		FROM search_history sh
		JOIN users u ON sh.user_id = u.id
		WHERE ($1 = '' OR u.email ILIKE $2 OR u.name ILIKE $2 OR sh.query ILIKE $2)
	`
	wildcardSearch := "%" + search + "%"
	var total int
	err := r.db.Pool.QueryRow(ctx, countQuery, search, wildcardSearch).Scan(&total)
	if err != nil {
		return nil, 0, err
	}

	query := `
		SELECT
			sh.id, sh.user_id, sh.query, sh.total_results, sh.searched_at,
			u.email, u.name
		FROM search_history sh
		JOIN users u ON sh.user_id = u.id
		WHERE ($3 = '' OR u.email ILIKE $4 OR u.name ILIKE $4 OR sh.query ILIKE $4)
		ORDER BY sh.searched_at DESC, sh.id DESC
		LIMIT $1 OFFSET $2
	`

	rows, err := r.db.Pool.Query(ctx, query, limit, offset, search, wildcardSearch)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	for rows.Next() {
		var history models.SearchHistoryWithUser

		if err := rows.Scan(
			&history.ID,
			&history.UserID,
			&history.Query,
			&history.TotalResults,
			&history.SearchedAt,
			&history.UserEmail,
			&history.UserName,
		); err != nil {
			return nil, 0, err
		}

		histories = append(histories, &history)
	}

	return histories, total, rows.Err()
}

// CountByUserID counts searches for a single user
func (r *SearchHistoryRepository) CountByUserID(ctx context.Context, userID uuid.UUID) (int, error) {
	var count int
	query := `SELECT COUNT(*) FROM search_history WHERE user_id = $1`
	err := r.db.Pool.QueryRow(ctx, query, userID).Scan(&count)
	return count, err
}

// CountByUserIDs counts searches for multiple users in a single query
func (r *SearchHistoryRepository) CountByUserIDs(ctx context.Context, userIDs []uuid.UUID) (map[uuid.UUID]int, error) {
	counts := make(map[uuid.UUID]int)
	if len(userIDs) == 0 {
		return counts, nil
	}

	query := `
		SELECT user_id, COUNT(*)
		FROM search_history
		WHERE user_id = ANY($1)
		GROUP BY user_id
	`

	rows, err := r.db.Pool.Query(ctx, query, userIDs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	for rows.Next() {
		var userID uuid.UUID
		var count int
		if err := rows.Scan(&userID, &count); err != nil {
			return nil, err
		}
		counts[userID] = count
	}

	return counts, rows.Err()
}

// GetTodaySearches retrieves all searches from midnight to now in IST
func (r *SearchHistoryRepository) GetTodaySearches(ctx context.Context) ([]*models.SearchHistory, error) {
	histories := make([]*models.SearchHistory, 0)

	// searched_at is timestamptz (migration 017): render each instant in IST
	// and compare calendar days so "today" is the IST day, not the UTC day.
	query := `
		SELECT id, user_id, query, total_results, top_results, searched_at
		FROM search_history
		WHERE (searched_at AT TIME ZONE 'Asia/Kolkata')::date
		      = (now() AT TIME ZONE 'Asia/Kolkata')::date
		ORDER BY searched_at ASC
	`

	rows, err := r.db.Pool.Query(ctx, query)
	if err != nil {
		return histories, err
	}
	defer rows.Close()

	for rows.Next() {
		var history models.SearchHistory
		var topResultsJSON []byte

		if err := rows.Scan(
			&history.ID,
			&history.UserID,
			&history.Query,
			&history.TotalResults,
			&topResultsJSON,
			&history.SearchedAt,
		); err != nil {
			return histories, err
		}

		if err := json.Unmarshal(topResultsJSON, &history.TopResults); err != nil {
			return histories, err
		}

		histories = append(histories, &history)
	}

	return histories, rows.Err()
}

func (r *SearchHistoryRepository) CountAll(ctx context.Context) (int, error) {
	var count int
	query := `SELECT COUNT(*) FROM search_history`
	err := r.db.Pool.QueryRow(ctx, query).Scan(&count)
	return count, err
}

// GetTodaySearchesByUserID retrieves all searches for a user within a specific time range
func (r *SearchHistoryRepository) GetTodaySearchesByUserID(ctx context.Context, userID uuid.UUID, start, end time.Time) ([]*models.SearchHistory, error) {
	histories := make([]*models.SearchHistory, 0)

	query := `
		SELECT id, user_id, query, total_results, top_results, searched_at
		FROM search_history
		WHERE user_id = $1
		  AND searched_at >= $2
		  AND searched_at < $3
		ORDER BY searched_at ASC
	`

	// Pass the bounds in UTC. Against the old timestamp-without-time-zone
	// column the driver dropped the +05:30 offset, so an IST-midnight bound
	// landed 05:30 late and early-morning IST searches fell outside the day's
	// window (empty report before 05:30 IST). UTC keeps the same instant and is
	// also correct now that the column is timestamptz.
	rows, err := r.db.Pool.Query(ctx, query, userID, start.UTC(), end.UTC())
	if err != nil {
		return histories, err
	}
	defer rows.Close()

	for rows.Next() {
		var history models.SearchHistory
		var topResultsJSON []byte

		if err := rows.Scan(
			&history.ID,
			&history.UserID,
			&history.Query,
			&history.TotalResults,
			&topResultsJSON,
			&history.SearchedAt,
		); err != nil {
			return histories, err
		}

		if err := json.Unmarshal(topResultsJSON, &history.TopResults); err != nil {
			return histories, err
		}

		histories = append(histories, &history)
	}

	return histories, rows.Err()
}

func (r *SearchHistoryRepository) SetTotal(ctx context.Context, id uuid.UUID, total int) error {
	_, err := r.db.Pool.Exec(ctx, "UPDATE search_history SET total_results = $2 WHERE id = $1", id, total)
	return err
}
