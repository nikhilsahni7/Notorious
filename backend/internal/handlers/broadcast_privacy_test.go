package handlers

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"notorious-backend/internal/models"
)

func TestBroadcastVisibilityAndLivePayload(t *testing.T) {
	id, sender := uuid.New(), uuid.New()
	now := time.Now().UTC()
	b := models.ChatBroadcastWithStatus{ID: id, SenderID: sender, SenderName: "Admin", Content: "Announcement", SentAt: now, IsRead: true, ReadAt: &now}
	for _, tc := range []struct {
		name   string
		value  any
		expose bool
	}{
		{"user history", visibleBroadcasts([]models.ChatBroadcastWithStatus{b}, "user"), false},
		{"admin history", visibleBroadcasts([]models.ChatBroadcastWithStatus{b}, "admin"), true},
		{"live notification", models.WSBroadcastNotification{Broadcast: b.Public()}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			data, err := json.Marshal(tc.value)
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(string(data), sender.String()) != tc.expose || strings.Contains(string(data), `"sender_id"`) != tc.expose {
				t.Fatalf("sender ID visibility: %s", data)
			}
			for _, value := range []string{id.String(), "Announcement", "Admin", `"is_read":true`, `"read_at"`} {
				if !strings.Contains(string(data), value) {
					t.Fatalf("missing %s in %s", value, data)
				}
			}
		})
	}
}
