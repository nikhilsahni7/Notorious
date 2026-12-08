package repository

import (
	"context"
	"log"
	"time"

	"notorious-backend/internal/database"

	"github.com/google/uuid"
)

type SearchMetric struct {
	ID                                    uuid.UUID
	UserID                                *uuid.UUID
	Started                               time.Time
	Type, Kind, Version, Outcome, Failure string
	Query                                 *string
	Fields                                []string
	Status                                int
	FirstMS                               int64
	EngineMS                              *int
	CompletionMS                          *int64
	Count                                 *int
	Partial                               bool
}

type SearchMetrics struct {
	events chan SearchMetric
}

func NewSearchMetrics(db *database.DB) *SearchMetrics {
	m := &SearchMetrics{events: make(chan SearchMetric, 4096)}
	go func() {
		for event := range m.events {
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			_, err := db.Pool.Exec(ctx, `
INSERT INTO search_metrics
(attempt_id,user_id,started_at,search_type,field_names,request_kind,server_version,outcome,failure_category,http_status,first_response_ms,opensearch_ms,completion_ms,result_count,partial,query_text)
VALUES ($1,$2,$3,$4,$5,$6,$7,$8,NULLIF($9,''),$10,$11,$12,$13,$14,$15,$16)
ON CONFLICT (attempt_id) DO UPDATE SET
outcome=EXCLUDED.outcome, failure_category=EXCLUDED.failure_category,
completion_ms=EXCLUDED.completion_ms, opensearch_ms=EXCLUDED.opensearch_ms, result_count=EXCLUDED.result_count,
partial=EXCLUDED.partial`, event.ID, event.UserID, event.Started, event.Type, event.Fields, event.Kind, event.Version, event.Outcome, event.Failure, event.Status, event.FirstMS, event.EngineMS, event.CompletionMS, event.Count, event.Partial, event.Query)
			cancel()
			if err != nil {
				log.Printf("Search metrics write failed: %v", err)
			}
		}
	}()
	go func() {
		ticker := time.NewTicker(time.Hour)
		defer ticker.Stop()
		for {
			if err := pruneSearchMetrics(db, time.Now()); err != nil {
				log.Printf("Search metrics retention failed: %v", err)
			}
			<-ticker.C
		}
	}()
	return m
}

func pruneSearchMetrics(db *database.DB, now time.Time) error {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	// Bound each pass to avoid a long transaction on a busy database.
	_, err := db.Pool.Exec(ctx, `
DELETE FROM search_metrics WHERE attempt_id IN (
    SELECT attempt_id FROM search_metrics WHERE started_at < $1
    ORDER BY started_at LIMIT 5000
)`, now.AddDate(0, -2, 0))
	return err
}

func (m *SearchMetrics) Record(event SearchMetric) {
	if m == nil {
		return
	}
	select {
	case m.events <- event:
	default:
		log.Print("Search metrics queue full: event dropped")
	}
}

type SearchMetricView struct {
	AccountID    *uuid.UUID `json:"account_id"`
	AccountName  *string    `json:"account_name"`
	AccountEmail *string    `json:"account_email"`
	Query        *string    `json:"query"`
	Started      time.Time  `json:"started_at"`
	Type         string     `json:"search_type"`
	Fields       []string   `json:"field_names"`
	Kind         string     `json:"request_kind"`
	Version      string     `json:"server_version"`
	Outcome      string     `json:"outcome"`
	Failure      *string    `json:"failure_category"`
	Status       int        `json:"http_status"`
	FirstMS      int64      `json:"first_response_ms"`
	EngineMS     *int       `json:"opensearch_ms"`
	CompletionMS *int64     `json:"completion_ms"`
	Count        *int       `json:"result_count"`
	Partial      bool       `json:"partial"`
}

func (r *SearchHistoryRepository) RecentMetrics(ctx context.Context, before time.Time, limit int) ([]SearchMetricView, error) {
	rows, err := r.db.Pool.Query(ctx, `
SELECT sm.user_id,u.name,u.email,sm.started_at,sm.search_type,sm.field_names,sm.request_kind,sm.server_version,sm.outcome,sm.failure_category,sm.http_status,sm.first_response_ms,sm.opensearch_ms,sm.completion_ms,sm.result_count,sm.partial,sm.query_text
FROM search_metrics sm LEFT JOIN users u ON u.id=sm.user_id
WHERE sm.started_at < $1 ORDER BY sm.started_at DESC LIMIT $2`, before, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]SearchMetricView, 0, limit)
	for rows.Next() {
		var m SearchMetricView
		if err := rows.Scan(&m.AccountID, &m.AccountName, &m.AccountEmail, &m.Started, &m.Type, &m.Fields, &m.Kind, &m.Version, &m.Outcome, &m.Failure, &m.Status, &m.FirstMS, &m.EngineMS, &m.CompletionMS, &m.Count, &m.Partial, &m.Query); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}
