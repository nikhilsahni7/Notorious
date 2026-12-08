package services

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"

	"github.com/opensearch-project/opensearch-go/v3"
	"github.com/opensearch-project/opensearch-go/v3/opensearchapi"
	"notorious-backend/internal/config"
)

type mockTransport func(*http.Request) (*http.Response, error)

func (m mockTransport) RoundTrip(r *http.Request) (*http.Response, error) { return m(r) }
func TestTelegramSearchExpandsAlternatePhoneAndIDs(t *testing.T) {
	var mu sync.Mutex
	var queries []string
	transport := mockTransport(func(r *http.Request) (*http.Response, error) {
		var q map[string]interface{}
		if err := json.NewDecoder(r.Body).Decode(&q); err != nil {
			t.Error(err)
		}
		b, _ := json.Marshal(q)
		body := string(b)
		mu.Lock()
		queries = append(queries, body)
		mu.Unlock()
		// Route by content, not arrival order: the direct phone lookup gets
		// the rich response, expansion stages get the id-only response.
		result := `{"took":1,"hits":{"total":{"value":1,"relation":"eq"},"hits":[{"_score":1,"_source":{"id":"master123"}}]}}`
		if strings.Contains(body, `"mobile":"1234567890"`) {
			result = `{"took":1,"hits":{"total":{"value":1,"relation":"eq"},"hits":[{"_score":1,"_source":{"id":"master123","mobile":"1234567890","alt":"5555555555"}}]}}`
		}
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": []string{"application/json"}}, Body: io.NopCloser(strings.NewReader(result))}, nil
	})
	client, err := opensearchapi.NewClient(opensearchapi.Config{Client: opensearch.Config{Addresses: []string{"http://localhost:9200"}, Transport: transport}})
	if err != nil {
		t.Fatal(err)
	}
	svc := &OpenSearchService{api: client, cfg: &config.Config{OpenSearchIndices: []string{"people"}}}
	result, err := svc.TelegramSearch(context.Background(), "phone", "1234567890", "delhi-ncr")
	if err != nil {
		t.Fatal(err)
	}
	if result.Hits.Total.Value != 1 || len(queries) != 4 {
		t.Fatalf("unexpected result: %+v, %d queries", result, len(queries))
	}
	joined := strings.Join(queries, "\n")
	if !strings.Contains(joined, `"mobile":"1234567890"`) || !strings.Contains(joined, `"alt":"1234567890"`) {
		t.Fatalf("phone lookup must include mobile and alt: %v", queries)
	}
	if !strings.Contains(joined, `"terms":{"id":["master123"]}`) || !strings.Contains(joined, "5555555555") {
		t.Fatalf("alternate expansion missing: %v", queries)
	}
	if !strings.Contains(joined, "delhi-ncr") {
		t.Fatalf("region missing: %v", queries)
	}

}

func TestTelegramSearchTypesAndEmptyResults(t *testing.T) {
	for _, tc := range []struct{ kind, value, field string }{{"phone", "9876543210", "mobile"}, {"auto", "123456789012", "id"}, {"email", "user@example.com", "email"}, {"master_id", "master123", "id"}} {
		t.Run(tc.kind, func(t *testing.T) {
			calls := 0
			transport := mockTransport(func(r *http.Request) (*http.Response, error) {
				calls++
				data, _ := io.ReadAll(r.Body)
				if !strings.Contains(string(data), `"`+tc.field+`":"`+tc.value+`"`) {
					t.Errorf("wrong initial query: %s", data)
				}
				if tc.kind == "auto" && (!strings.Contains(string(data), `"mobile":"`+tc.value+`"`) || !strings.Contains(string(data), `"alt":"`+tc.value+`"`)) {
					t.Errorf("automatic lookup missing phone fields: %s", data)
				}
				return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": []string{"application/json"}}, Body: io.NopCloser(strings.NewReader(`{"hits":{"total":{"value":0,"relation":"eq"},"hits":[]}}`))}, nil
			})
			client, err := opensearchapi.NewClient(opensearchapi.Config{Client: opensearch.Config{Addresses: []string{"http://localhost:9200"}, Transport: transport}})
			if err != nil {
				t.Fatal(err)
			}
			svc := &OpenSearchService{api: client, cfg: &config.Config{OpenSearchIndices: []string{"people"}}}
			result, err := svc.TelegramSearch(context.Background(), tc.kind, tc.value, "pan-india")
			if err != nil || result.Hits.Total.Value != 0 || calls != 1 {
				t.Fatalf("unexpected: result=%v err=%v calls=%d", result, err, calls)
			}
		})
	}
}
func TestTelegramSearchRejectsIncompleteOpenSearch(t *testing.T) {
	for _, body := range []string{`{"timed_out":true,"hits":{"total":{"value":0,"relation":"eq"},"hits":[]}}`, `{"_shards":{"failed":1},"hits":{"total":{"value":0,"relation":"eq"},"hits":[]}}`} {
		transport := mockTransport(func(*http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": []string{"application/json"}}, Body: io.NopCloser(strings.NewReader(body))}, nil
		})
		client, err := opensearchapi.NewClient(opensearchapi.Config{Client: opensearch.Config{Addresses: []string{"http://localhost:9200"}, Transport: transport}})
		if err != nil {
			t.Fatal(err)
		}
		svc := &OpenSearchService{api: client, cfg: &config.Config{OpenSearchIndices: []string{"people"}}}
		if _, err = svc.TelegramSearch(context.Background(), "phone", "9876543210", "pan-india"); err == nil {
			t.Fatal("accepted partial search")
		}
	}
}

func TestTelegramSearchHandlesLargeDirectMatches(t *testing.T) {
	calls := 0
	transport := mockTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		var body map[string]interface{}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		if body["size"] != float64(maxDirectScan) {
			t.Fatalf("wrong scan size: %v", body["size"])
		}
		if body["track_total_hits"] != float64(maxDirectScan+1) {
			t.Fatalf("scan count must be bounded: %v", body["track_total_hits"])
		}
		if body["timeout"] != "5s" {
			t.Fatalf("unexpected direct timeout: %v", body["timeout"])
		}
		rawBody, _ := json.Marshal(body)
		if !strings.Contains(string(rawBody), `"constant_score"`) {
			t.Fatalf("direct scan must use constant_score filter: %s", rawBody)
		}
		result := `{"hits":{"total":{"value":501,"relation":"eq"},"hits":[
			{"_score":1,"_source":{"id":123}},
			{"_score":1,"_source":{"id":"master1","name":"One","email":"test@example.com"}},
			{"_score":1,"_source":{"id":"master2","name":"Two","email":"test@example.com"}},
			{"_score":1,"_source":{"id":"master3","name":"Three","email":"test@example.com"}},
			{"_score":1,"_source":{"id":"master4","name":"Four","email":"test@example.com"}},
			{"_score":1,"_source":{"id":"master5","name":"Five","email":"test@example.com"}},
			{"_score":1,"_source":{"id":"master6","name":"Six","email":"test@example.com"}}
		]}}`
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": []string{"application/json"}}, Body: io.NopCloser(strings.NewReader(result))}, nil
	})
	client, err := opensearchapi.NewClient(opensearchapi.Config{Client: opensearch.Config{Addresses: []string{"http://localhost:9200"}, Transport: transport}})
	if err != nil {
		t.Fatal(err)
	}
	svc := &OpenSearchService{api: client, cfg: &config.Config{OpenSearchIndices: []string{"people"}}}
	result, err := svc.TelegramSearch(context.Background(), "email", "test@example.com", "pan-india")
	if err != nil {
		t.Fatal(err)
	}
	if !result.Partial || len(result.Hits.Hits) != maxTelegramResults || result.Hits.Total.Value != maxTelegramResults || calls != 1 {
		t.Fatalf("unexpected result %+v calls %d", result, calls)
	}
	if result.Hits.Hits[0].Source.ID != "master1" || result.Hits.Hits[4].Source.ID != "master5" {
		t.Fatalf("unexpected hit ordering after skipping malformed hit: %+v", result.Hits.Hits)
	}
}

func TestTelegramSearchMoreThanHundredMatchingRecords(t *testing.T) {
	calls := 0
	transport := mockTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		records := make([]string, maxDirectScan)
		for i := range records {
			records[i] = fmt.Sprintf(`{"_score":1,"_source":{"id":"master%03d","email":"test@example.com"}}`, i+1)
		}
		body := `{"hits":{"total":{"value":101,"relation":"eq"},"hits":[` + strings.Join(records, ",") + `]}}`
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": []string{"application/json"}}, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	client, err := opensearchapi.NewClient(opensearchapi.Config{Client: opensearch.Config{Addresses: []string{"http://localhost:9200"}, Transport: transport}})
	if err != nil {
		t.Fatal(err)
	}
	svc := &OpenSearchService{api: client, cfg: &config.Config{OpenSearchIndices: []string{"people"}}}
	result, err := svc.TelegramSearch(context.Background(), "email", "test@example.com", "pan-india")
	if err != nil || !result.Partial || len(result.Hits.Hits) != maxTelegramResults || result.Hits.Total.Value != maxTelegramResults || calls != 1 {
		t.Fatalf("search over 100 failed: %+v, calls=%d, err=%v", result, calls, err)
	}
}

func TestTelegramSearchFallsBackToDirectMatchesOnExpansionTimeout(t *testing.T) {
	for _, tc := range []struct {
		name      string
		failStage int
		upstream  bool
	}{
		{name: "documents timeout", failStage: 2},
		{name: "documents upstream error", failStage: 2, upstream: true},
		{name: "alternates timeout", failStage: 3},
		{name: "alternates upstream error", failStage: 3, upstream: true},
		{name: "results timeout", failStage: 4},
		{name: "results upstream error", failStage: 4, upstream: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var mu sync.Mutex
			calls := 0
			transport := mockTransport(func(r *http.Request) (*http.Response, error) {
				raw, _ := io.ReadAll(r.Body)
				body := string(raw)
				mu.Lock()
				calls++
				mu.Unlock()
				// Fail by request shape, not arrival order: the documents and
				// first-alternates hops run concurrently. Shapes are disjoint
				// by terms combination: documents=id-only, alternates=
				// phone-only, results=id+phone, direct=singular terms.
				hasTermsID := strings.Contains(body, `"terms":{"id"`)
				hasTermsPhone := strings.Contains(body, `"terms":{"mobile"`) || strings.Contains(body, `"terms":{"alt"`)
				isDocuments := hasTermsID && !hasTermsPhone
				isAlternates := hasTermsPhone && !hasTermsID
				isResults := hasTermsID && hasTermsPhone
				shouldFail := (tc.failStage == 2 && isDocuments) || (tc.failStage == 3 && isAlternates) || (tc.failStage == 4 && isResults)
				if shouldFail {
					if tc.upstream {
						return nil, errors.New("context deadline exceeded")
					}
					return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": []string{"application/json"}}, Body: io.NopCloser(strings.NewReader(`{"timed_out":true,"hits":{"total":{"value":0,"relation":"eq"},"hits":[]}}`))}, nil
				}
				respBody := `{"hits":{"total":{"value":1,"relation":"eq"},"hits":[{"_score":1,"_source":{"id":"master123","mobile":"9876543210","alt":"5555555555","email":"user@example.com"}}]}}`
				return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": []string{"application/json"}}, Body: io.NopCloser(strings.NewReader(respBody))}, nil
			})
			client, err := opensearchapi.NewClient(opensearchapi.Config{Client: opensearch.Config{Addresses: []string{"http://localhost:9200"}, Transport: transport}})
			if err != nil {
				t.Fatal(err)
			}
			svc := &OpenSearchService{api: client, cfg: &config.Config{OpenSearchIndices: []string{"people"}}}
			result, err := svc.TelegramSearch(context.Background(), "email", "user@example.com", "pan-india")
			if err != nil {
				t.Fatalf("expected direct-match fallback, got error: %v", err)
			}
			if !result.Partial || len(result.Hits.Hits) != 1 || result.Hits.Total.Value != 1 {
				t.Fatalf("unexpected fallback result: %+v", result)
			}
			if result.Hits.Hits[0].Source.Email != "user@example.com" {
				t.Fatalf("unexpected fallback payload: %+v calls=%d", result.Hits.Hits[0].Source, calls)
			}
			// direct + concurrent(documents, alternates-r1) [+ results];
			// round 2 never fires here (no new phones beyond round one).
			wantCalls := map[int]int{2: 3, 3: 3, 4: 4}[tc.failStage]
			if calls != wantCalls {
				t.Fatalf("unexpected call count: got %d want %d", calls, wantCalls)
			}
		})
	}
}

func TestTelegramSearchCapsExpansionTerms(t *testing.T) {
	calls := 0
	var queries []string
	transport := mockTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		raw, err := io.ReadAll(r.Body)
		if err != nil {
			t.Fatal(err)
		}
		queries = append(queries, string(raw))
		switch calls {
		case 1:
			return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": []string{"application/json"}}, Body: io.NopCloser(strings.NewReader(`{"hits":{"total":{"value":1,"relation":"eq"},"hits":[{"_score":1,"_source":{"id":"master123","mobile":"9876543210","email":"user@example.com"}}]}}`))}, nil
		case 2:
			hits := make([]string, 25)
			for i := range hits {
				hits[i] = fmt.Sprintf(`{"_score":1,"_source":{"id":"master123","mobile":"9876543210","alt":"9000000%03d"}}`, i+1)
			}
			body := `{"hits":{"total":{"value":25,"relation":"eq"},"hits":[` + strings.Join(hits, ",") + `]}}`
			return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": []string{"application/json"}}, Body: io.NopCloser(strings.NewReader(body))}, nil
		case 3:
			return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": []string{"application/json"}}, Body: io.NopCloser(strings.NewReader(`{"hits":{"total":{"value":1,"relation":"eq"},"hits":[{"_score":1,"_source":{"id":"master123"}}]}}`))}, nil
		default:
			return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": []string{"application/json"}}, Body: io.NopCloser(strings.NewReader(`{"hits":{"hits":[{"_score":1,"_source":{"id":"master123","email":"user@example.com"}}]}}`))}, nil
		}
	})
	client, err := opensearchapi.NewClient(opensearchapi.Config{Client: opensearch.Config{Addresses: []string{"http://localhost:9200"}, Transport: transport}})
	if err != nil {
		t.Fatal(err)
	}
	svc := &OpenSearchService{api: client, cfg: &config.Config{OpenSearchIndices: []string{"people"}}}
	result, err := svc.TelegramSearch(context.Background(), "email", "user@example.com", "pan-india")
	if err != nil {
		t.Fatal(err)
	}
	if !result.Partial || calls != 4 {
		t.Fatalf("expected partial capped expansion in 4 calls, got partial=%v calls=%d", result.Partial, calls)
	}
	for _, stageIdx := range []int{2, 3} {
		if strings.Contains(queries[stageIdx], "9000000021") {
			t.Fatalf("stage %d query exceeded term cap of %d: %s", stageIdx+1, maxExpansionTerms, queries[stageIdx])
		}
		if !strings.Contains(queries[stageIdx], "9000000020") {
			t.Fatalf("stage %d query missing 20th sorted term: %s", stageIdx+1, queries[stageIdx])
		}
	}
}
