package repository

import (
	"strings"
	"testing"
)

func TestUserStatusFilter(t *testing.T) {
	r := &UserRepository{}
	for _, tc := range []struct {
		status   string
		expected bool
	}{{"active", true}, {"inactive", false}} {
		where, args := r.buildListFilters("", "delhi-ncr", "person", tc.status)
		if !strings.Contains(where, "is_active = $3") || len(args) != 3 || args[2] != tc.expected {
			t.Fatalf("status %s: %s %#v", tc.status, where, args)
		}
	}
}
