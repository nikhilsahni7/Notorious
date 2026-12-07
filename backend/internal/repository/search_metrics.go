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
	Started                               time.Time
	Type, Kind, Version, Outcome, Failure string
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
(attempt_id,started_at,search_type,field_names,request_kind,server_version,outcome,failure_category,http_status,first_response_ms,opensearch_ms,completion_ms,result_count,partial)
VALUES ($1,$2,$3,$4,$5,$6,$7,NULLIF($8,''),$9,$10,$11,$12,$13,$14)
ON CONFLICT (attempt_id) DO UPDATE SET
outcome=EXCLUDED.outcome, failure_category=EXCLUDED.failure_category,
completion_ms=EXCLUDED.completion_ms, result_count=EXCLUDED.result_count,
partial=EXCLUDED.partial`, event.ID, event.Started, event.Type, event.Fields, event.Kind, event.Version, event.Outcome, event.Failure, event.Status, event.FirstMS, event.EngineMS, event.CompletionMS, event.Count, event.Partial)
			cancel()
			if err != nil {
				log.Printf("Search metrics write failed: %v", err)
			}
		}
	}()
	return m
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
	Started      time.Time `json:"started_at"`
	Type         string    `json:"search_type"`
	Fields       []string  `json:"field_names"`
	Kind         string    `json:"request_kind"`
	Version      string    `json:"server_version"`
	Outcome      string    `json:"outcome"`
	Failure      *string   `json:"failure_category"`
	Status       int       `json:"http_status"`
	FirstMS      int64     `json:"first_response_ms"`
	EngineMS     *int      `json:"opensearch_ms"`
	CompletionMS *int64    `json:"completion_ms"`
	Count        *int      `json:"result_count"`
	Partial      bool      `json:"partial"`
}

func (r *SearchHistoryRepository) RecentMetrics(ctx context.Context, before time.Time, limit int) ([]SearchMetricView, error) {
	rows, err := r.db.Pool.Query(ctx, `
SELECT started_at,search_type,field_names,request_kind,server_version,outcome,failure_category,http_status,first_response_ms,opensearch_ms,completion_ms,result_count,partial
FROM search_metrics WHERE started_at < $1 ORDER BY started_at DESC LIMIT $2`, before, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]SearchMetricView, 0, limit)
	for rows.Next() {
		var m SearchMetricView
		if err := rows.Scan(&m.Started, &m.Type, &m.Fields, &m.Kind, &m.Version, &m.Outcome, &m.Failure, &m.Status, &m.FirstMS, &m.EngineMS, &m.CompletionMS, &m.Count, &m.Partial); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}
