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
