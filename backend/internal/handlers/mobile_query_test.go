package handlers

import "testing"

func TestExtractMobileNumberWithIndianCountryCode(t *testing.T) {
	for _, query := range []string{"+919999999999", "mobile:+919999999999", "alt:+919999999999"} {
		if got, ok := extractMobileNumber(query); !ok || got != "+919999999999" {
			t.Errorf("extractMobileNumber(%q) = %q, %t", query, got, ok)
		}
	}
	if _, ok := extractMobileNumber("mobile:+919999999999 AND name:Example"); ok {
		t.Error("multi-field query routed to phone-only search")
	}
}
