package repository

import (
	"context"
	"os"
	"testing"
	"time"

	"notorious-backend/internal/database"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestSearchMetricsLifecycle(t *testing.T) {
	url := os.Getenv("SEARCH_METRICS_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("set SEARCH_METRICS_TEST_DATABASE_URL for isolated PostgreSQL")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	metrics := NewSearchMetrics(&database.DB{Pool: pool})
	id := uuid.New()
	event := SearchMetric{ID: id, Started: time.Now(), Type: "linked_phone", Fields: []string{"mobile"}, Kind: "search", Version: "test", Outcome: "partial", Status: 200, FirstMS: 50, Partial: true}
	query := "mobile:9000000001"
	event.Query = &query
	metrics.Record(event)
	n := 42
	end := int64(1000)
	event.Count = &n
	event.CompletionMS = &end
	engine := 750
	event.EngineMS = &engine
	event.Outcome = "complete"
	event.Partial = false
	metrics.Record(event)
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		var outcome, savedQuery string
		var count, engineMS int
		err = pool.QueryRow(ctx, "SELECT outcome, result_count, opensearch_ms, query_text FROM search_metrics WHERE attempt_id=$1", id).Scan(&outcome, &count, &engineMS, &savedQuery)
		if err == nil && outcome == "complete" && count == 42 && engineMS == 750 && savedQuery == query {
			_, err = pool.Exec(ctx, "DELETE FROM search_metrics WHERE attempt_id=$1", id)
			if err != nil {
				t.Fatal(err)
			}
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("metric completion not persisted: %v", err)
}

func TestSearchMetricsRetention(t *testing.T) {
	url := os.Getenv("SEARCH_METRICS_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("set SEARCH_METRICS_TEST_DATABASE_URL for isolated PostgreSQL")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	now := time.Date(2026, 12, 8, 0, 0, 0, 0, time.UTC)
	oldID, newID := uuid.New(), uuid.New()
	for _, row := range []struct {
		id uuid.UUID
		at time.Time
	}{{oldID, now.AddDate(0, -2, -1)}, {newID, now.AddDate(0, -1, 0)}} {
		_, err = pool.Exec(ctx, `INSERT INTO search_metrics (attempt_id,started_at,search_type,field_names,request_kind,server_version,outcome,http_status,first_response_ms) VALUES ($1,$2,'regular','{}','search','test','complete',200,1)`, row.id, row.at)
		if err != nil {
			t.Fatal(err)
		}
	}
	defer pool.Exec(ctx, "DELETE FROM search_metrics WHERE attempt_id = ANY($1)", []uuid.UUID{oldID, newID})
	if err = pruneSearchMetrics(&database.DB{Pool: pool}, now); err != nil {
		t.Fatal(err)
	}
	var remaining int
	if err = pool.QueryRow(ctx, "SELECT count(*) FROM search_metrics WHERE attempt_id = ANY($1)", []uuid.UUID{oldID, newID}).Scan(&remaining); err != nil || remaining != 1 {
		t.Fatalf("remaining=%d err=%v", remaining, err)
	}
}
