package auth

import "testing"

func TestResolveRequestPlatform(t *testing.T) {
	cases := []struct {
		name   string
		origin string
		header string
		body   string
		want   string
	}{
		{"knightout origin overrides spoofed header/body", "https://knightout.online", "knotorious", "knotorious", PlatformKnightOut},
		{"www knightout origin", "https://www.knightout.online", "", "", PlatformKnightOut},
		{"knotorious origin overrides spoofed header/body", "https://knotoriousai.online", "knightout", "knightout", PlatformKnotorious},
		{"localhost uses header", "http://localhost:3000", "knightout", "", PlatformKnightOut},
		{"localhost uses body when no header", "http://localhost:3000", "", "knightout", PlatformKnightOut},
		{"default fallback is knotorious", "", "", "", PlatformKnotorious},
	}
	for _, tc := range cases {
		if got := ResolveRequestPlatform(tc.origin, tc.header, tc.body); got != tc.want {
			t.Fatalf("%s: got %q, want %q", tc.name, got, tc.want)
		}
	}
}
