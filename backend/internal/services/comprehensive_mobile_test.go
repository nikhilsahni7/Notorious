package services

import (
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"

	"github.com/opensearch-project/opensearch-go/v3"
	"github.com/opensearch-project/opensearch-go/v3/opensearchapi"
	"notorious-backend/internal/config"
)

// The comprehensive mobile search must expand through alternate numbers
// discovered in the initial hits: the final query has to include master
// IDs learned from the alternates hop, not just the direct hits.
func TestComprehensiveMobileSearchExpandsAlternateIDs(t *testing.T) {
	var mu sync.Mutex
	var bodies []string
	transport := mockTransport(func(r *http.Request) (*http.Response, error) {
		raw, _ := io.ReadAll(r.Body)
		body := string(raw)
		mu.Lock()
		bodies = append(bodies, body)
		mu.Unlock()
		var resp string
		switch {
		case strings.Contains(body, `"terms":{"mobile":["7777777777"]}`) || strings.Contains(body, `"terms":{"alt":["7777777777"]}`):
			// Alternates hop: alt number resolves to a second master ID.
			resp = `{"took":1,"hits":{"total":{"value":1,"relation":"eq"},"hits":[{"_score":1,"_source":{"id":"MASTER-TWO"}}]}}`
		case strings.Contains(body, `"mobile"`):
			// Direct hop: one doc carrying an alt number and MASTER-ONE.
			resp = `{"took":1,"hits":{"total":{"value":1,"relation":"eq"},"hits":[{"_score":1,"_source":{"id":"MASTER-ONE","mobile":"9999999999","alt":"7777777777"}}]}}`
		default:
			// Comprehensive hop: echo one linked doc.
			resp = `{"took":1,"hits":{"total":{"value":1,"relation":"eq"},"hits":[{"_score":2,"_source":{"id":"MASTER-TWO","mobile":"7777777777"}}]}}`
		}
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": []string{"application/json"}}, Body: io.NopCloser(strings.NewReader(resp))}, nil
	})
	client, err := opensearchapi.NewClient(opensearchapi.Config{Client: opensearch.Config{Addresses: []string{"http://localhost:9200"}, Transport: transport}})
	if err != nil {
		t.Fatal(err)
	}
	svc := &OpenSearchService{api: client, cfg: &config.Config{OpenSearchIndices: []string{"people"}}}
	result, err := svc.ComprehensiveMobileSearch("9999999999", 50, "pan-india")
	if err != nil {
		t.Fatal(err)
	}
	if result.Hits.Total.Value != 1 {
		t.Fatalf("unexpected total: %+v", result.Hits.Total)
	}
	joined := strings.Join(bodies, "\n")
	if !strings.Contains(strings.ToLower(joined), "master-two") {
		t.Fatalf("comprehensive query missing alternates-hop master ID: %v", bodies)
	}
}
