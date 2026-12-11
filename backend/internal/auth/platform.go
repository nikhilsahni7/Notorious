package auth

import (
	"net/url"
	"os"
	"strings"
)

const (
	PlatformKnotorious = "knotorious"
	PlatformKnightOut  = "knightout"
)

// NormalizePlatform validates and normalizes a platform identifier.
// Returns "" if raw is empty or unrecognized.
func NormalizePlatform(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case PlatformKnotorious:
		return PlatformKnotorious
	case PlatformKnightOut:
		return PlatformKnightOut
	default:
		return ""
	}
}

// ResolveRequestPlatform determines which platform a request belongs to.
// In browsers, the Origin header cannot be spoofed by client JS, so known
// production origins take strict precedence over X-Platform or body fields.
// On localhost / non-browser requests, falls back to headerPlatform -> bodyPlatform -> knotorious.
func ResolveRequestPlatform(origin, headerPlatform, bodyPlatform string) string {
	if p := platformFromOrigin(origin); p != "" {
		return p
	}
	if p := NormalizePlatform(headerPlatform); p != "" {
		return p
	}
	if p := NormalizePlatform(bodyPlatform); p != "" {
		return p
	}
	return PlatformKnotorious
}

func platformFromOrigin(origin string) string {
	origin = strings.TrimSpace(origin)
	if origin == "" {
		return ""
	}
	parsed, err := url.Parse(origin)
	if err != nil {
		return ""
	}
	host := strings.ToLower(parsed.Hostname())
	if host == "" {
		return ""
	}

	// Knight Out production domain + optional KNIGHTOUT_ORIGINS env overrides
	if host == "knightout.online" || strings.HasSuffix(host, ".knightout.online") {
		return PlatformKnightOut
	}
	if extra := strings.TrimSpace(os.Getenv("KNIGHTOUT_ORIGINS")); extra != "" {
		for _, item := range strings.Split(extra, ",") {
			if ep, err := url.Parse(strings.TrimSpace(item)); err == nil {
				if strings.EqualFold(ep.Hostname(), host) {
					return PlatformKnightOut
				}
			}
		}
	}

	// Knotorious production domains + optional KNOTORIOUS_ORIGINS env overrides
	if extra := strings.TrimSpace(os.Getenv("KNOTORIOUS_ORIGINS")); extra != "" {
		for _, item := range strings.Split(extra, ",") {
			if ep, err := url.Parse(strings.TrimSpace(item)); err == nil {
				if strings.EqualFold(ep.Hostname(), host) {
					return PlatformKnotorious
				}
			}
		}
	}
	knotoriousHosts := []string{
		"knotoriousai.online",
		"knotorious.us",
		"knotorious.sbs",
		"jobhuntworldknotorious.online",
		"notorious-sigma.vercel.app",
		"notoriousapp.netlify.app",
	}
	for _, kh := range knotoriousHosts {
		if host == kh || strings.HasSuffix(host, "."+kh) {
			return PlatformKnotorious
		}
	}

	return ""
}
