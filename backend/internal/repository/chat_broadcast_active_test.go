package repository

import (
	"context"
	"os"
	"testing"

	"github.com/google/uuid"
	"notorious-backend/internal/database"
)

// Use a dedicated, empty database with the user and chat migrations applied.
func TestBroadcastActiveRecipients(t *testing.T) {
	url := os.Getenv("CHAT_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("set CHAT_TEST_DATABASE_URL to a dedicated local test database")
	}
	ctx := context.Background()
	db, err := database.NewPostgresDB(url)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	lock, err := db.Pool.Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Release()
	if _, err := lock.Exec(ctx, `SELECT pg_advisory_lock(84484311)`); err != nil {
		t.Fatal(err)
	}
	defer lock.Exec(ctx, `SELECT pg_advisory_unlock(84484311)`)

	admin, active, inactive, excluded := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	for _, u := range []struct {
		id     uuid.UUID
		role   string
		active bool
	}{{admin, "admin", true}, {active, "user", true}, {inactive, "user", false}, {excluded, "user", true}} {
		_, err := db.Pool.Exec(ctx, `INSERT INTO users (id,email,password_hash,name,role,is_active) VALUES ($1,$2,'test','test',$3,$4)`, u.id, u.id.String()+"@example.invalid", u.role, u.active)
		if err != nil {
			t.Fatal(err)
		}
	}
	defer db.Pool.Exec(ctx, `DELETE FROM users WHERE id = ANY($1::uuid[])`, []uuid.UUID{admin, active, inactive, excluded})

	repo := NewChatRepository(db)
	broadcast, skipped, err := repo.SaveBroadcastWithExclusions(ctx, admin, "announcement", []uuid.UUID{excluded})
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []uuid.UUID{inactive, excluded} {
		if _, ok := skipped[id]; !ok {
			t.Fatalf("recipient %s was not excluded from live delivery", id)
		}
	}
	if _, ok := skipped[active]; ok {
		t.Fatal("active recipient was excluded")
	}
	for _, tc := range []struct {
		id   uuid.UUID
		want int
	}{{active, 1}, {inactive, 0}, {excluded, 0}} {
		list, err := repo.GetBroadcasts(ctx, tc.id, 50)
		if err != nil || len(list) != tc.want {
			t.Fatalf("recipient %s: announcements %d, want %d, error %v", tc.id, len(list), tc.want, err)
		}
		_, unread, err := repo.GetUnreadCount(ctx, tc.id)
		if err != nil || unread != tc.want {
			t.Fatalf("recipient %s: unread %d, want %d, error %v", tc.id, unread, tc.want, err)
		}
	}
	if _, err := db.Pool.Exec(ctx, `UPDATE users SET is_active = true WHERE id = $1`, inactive); err != nil {
		t.Fatal(err)
	}
	list, err := repo.GetBroadcasts(ctx, inactive, 50)
	if err != nil || len(list) != 0 {
		t.Fatalf("reactivated user received earlier announcement: %+v, %v", list, err)
	}
	later, err := repo.SaveBroadcast(ctx, admin, "later", nil)
	if err != nil {
		t.Fatal(err)
	}
	list, err = repo.GetBroadcasts(ctx, inactive, 50)
	if err != nil || len(list) != 1 || list[0].ID != later.ID || later.ID == broadcast.ID {
		t.Fatalf("reactivated user did not receive later announcement: %+v, %v", list, err)
	}
}
