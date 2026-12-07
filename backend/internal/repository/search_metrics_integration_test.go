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
	metrics.Record(event)
	n := 42
	end := int64(1000)
	event.Count = &n
	event.CompletionMS = &end
	event.Outcome = "complete"
	event.Partial = false
	metrics.Record(event)
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		var outcome string
		var count int
		err = pool.QueryRow(ctx, "SELECT outcome, result_count FROM search_metrics WHERE attempt_id=$1", id).Scan(&outcome, &count)
		if err == nil && outcome == "complete" && count == 42 {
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
