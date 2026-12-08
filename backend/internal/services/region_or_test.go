package services

import "testing"

func TestRegionDoesNotMakeOROptional(t *testing.T) {
	for _, region := range []string{"pan-india", "delhi-ncr"} {
		query := map[string]any{"bool": map[string]any{"should": []map[string]any{buildFieldQuery("name", "Example"), buildFieldQuery("address", "Example Street")}}}
		got := addRegionFilter(query, region)["bool"].(map[string]any)
		if got["minimum_should_match"] != 1 || got["filter"] == nil {
			t.Fatalf("region %s lost a required constraint: %v", region, got)
		}
	}
}
