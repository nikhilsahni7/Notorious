package services

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/opensearch-project/opensearch-go/v3"
	"github.com/opensearch-project/opensearch-go/v3/opensearchapi"
	"notorious-backend/internal/config"
)

func mobileTestService(t *testing.T, transport mockTransport) *OpenSearchService {
	t.Helper()
	client, err := opensearchapi.NewClient(opensearchapi.Config{Client: opensearch.Config{
		Addresses: []string{"http://localhost:9200"}, Transport: transport,
	}})
	if err != nil {
		t.Fatal(err)
	}
	return &OpenSearchService{api: client, cfg: &config.Config{OpenSearchIndices: []string{"people-*"}}}
}

func mobileReply(t *testing.T, data any) *http.Response {
	t.Helper()
	body, err := json.Marshal(data)
	if err != nil {
		t.Fatal(err)
	}
	return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(bytes.NewReader(body))}
}

type mobileTestDoc struct {
	index, id string
	fields    map[string]string
}

// Evaluate just the keyword queries used by the web mobile path. Filtering
// real fixtures exercises link discovery, page hydration and region scoping.
type mobileTestClause struct {
	Bool *struct {
		Should []mobileTestClause
		Filter []mobileTestClause
	} `json:"bool"`
	Terms map[string][]string
	Term  map[string]string
	IDs   *struct{ Values []string }
}

func (c mobileTestClause) matches(t *testing.T, doc mobileTestDoc) bool {
	t.Helper()
	value := func(field string) string {
		if field == "_index" {
			return doc.index
		}
		return doc.fields[strings.TrimSuffix(field, ".keyword")]
	}
	switch {
	case c.Bool != nil:
		for _, f := range c.Bool.Filter {
			if !f.matches(t, doc) {
				return false
			}
		}
		for _, q := range c.Bool.Should {
			if q.matches(t, doc) {
				return true
			}
		}
		return len(c.Bool.Should) == 0
	case c.IDs != nil:
		return slices.Contains(c.IDs.Values, doc.id)
	case c.Term != nil:
		for f, s := range c.Term {
			return strings.EqualFold(value(f), s)
		}
	case c.Terms != nil:
		for f, values := range c.Terms {
			return slices.ContainsFunc(values, func(s string) bool { return strings.EqualFold(s, value(f)) })
		}
	}
	t.Fatalf("unsupported clause: %+v", c)
	return false
}

func mobileFixtureService(t *testing.T, docs []mobileTestDoc) *OpenSearchService {
	t.Helper()
	return mobileTestService(t, func(r *http.Request) (*http.Response, error) {
		var req struct {
			Query  mobileTestClause
			Source any `json:"_source"`
			Size   int
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Fatal(err)
		}
		if r.URL.Path != "/people-*/_search" || req.Query.Bool == nil || len(req.Query.Bool.Filter) == 0 {
			t.Fatalf("expected a region-scoped index search, got %s %+v", r.URL.Path, req.Query)
		}
		var hits []map[string]any
		for _, d := range docs {
			if !req.Query.matches(t, d) {
				continue
			}
			hit := map[string]any{"_index": d.index, "_id": d.id}
			switch src := req.Source.(type) {
			case bool:
				if src {
					hit["_source"] = d.fields
				}
			case []any:
				fields := map[string]string{}
				for _, f := range src {
					k := f.(string)
					fields[k] = d.fields[k]
				}
				hit["_source"] = fields
			}
			hits = append(hits, hit)
		}
		return mobileReply(t, map[string]any{"took": 1, "hits": map[string]any{"total": map[string]any{"value": len(hits), "relation": "eq"}, "hits": hits[:min(len(hits), req.Size)]}}), nil
	})
}

func TestComprehensiveMobileSearchFollowsMasterAndAlternateLinks(t *testing.T) {
	t.Setenv("MOBILE_LINK_EXPANSION", "all")
	// Seed matches alt in row b. The shared master ID is the only route
	// to c, its alternate is the only route to d, and d's ID leads to f.
	const seed, other, viaMaster, extra = "9000000001", "8000000002", "7000000003", "6000000004"
	row := func(index, oid, mobile, alt, id, region string) mobileTestDoc {
		return mobileTestDoc{index, oid, map[string]string{"oid": index + oid, "mobile": mobile, "alt": alt, "id": id, "region": region, "email": "fixture@example.invalid"}}
	}
	docs := []mobileTestDoc{
		row("i", "b", other, "+91 "+seed, "111111111111M", "delhi-ncr"),
		row("i", "a", seed, "", "xxxxxxx1234", "delhi-ncr"),
		row("i", "c", "", "+91-"+viaMaster, " 111111111111A ", "delhi-ncr"),
		row("i", "d", " "+viaMaster+" ", extra, "SECOND-ID", "delhi-ncr"),
		row("i", "e", "", other, "", "delhi-ncr"),
		row("j", "e", "", other, "", "delhi-ncr"), // Same _id in a second index.
		row("i", "f", "", "", "second-id", "delhi-ncr"),
		row("i", "masked", "", "", "xxxxxxx1234", "delhi-ncr"),
		row("i", "prefix", "", "", "SECOND-ID2", "delhi-ncr"),
		row("i", "third-phone", extra, "", "", "delhi-ncr"),
		row("i", "outside", "", viaMaster, "OUTSIDE-ID", "pan-india"),
		row("i", "outside-link", "", "", "OUTSIDE-ID", "delhi-ncr"),
	}
	svc := mobileFixtureService(t, docs)
	want := []string{"ia", "ib", "ic", "id", "ie", "je", "if"}
	sessions := NewMobileSessions(svc)
	job, err := sessions.Begin("tester", "delhi-ncr", seed)
	if err != nil {
		t.Fatal(err)
	}
	defer sessions.Discard(job)
	waitMobile(t, job.done)
	prog, err := job.Page(0, 100)
	if err != nil || prog.State != "complete" || prog.Counts != [5]int{2, 1, 3, 1, 0} {
		t.Fatalf("progressive counts %+v, err=%v", prog, err)
	}
	var ids []string
	for _, row := range prog.Results {
		ids = append(ids, row.OID)
	}
	slices.Sort(ids)
	if !slices.Equal(ids, slices.Sorted(slices.Values(want))) {
		t.Fatalf("progressive matches %v", ids)
	}
	for _, size := range []int{50, 2} {
		var got []string
		for from := 0; from < len(want)+size; from += size {
			res, err := svc.ComprehensiveMobileSearch(context.Background(), "+91"+seed, from, size, "delhi-ncr")
			if err != nil {
				t.Fatal(err)
			}
			if res.Hits.Total.Value != len(want) || len(res.Hits.Hits) != min(size, max(0, len(want)-from)) {
				t.Fatalf("size %d offset %d: %+v", size, from, res)
			}
			for _, hit := range res.Hits.Hits {
				got = append(got, hit.Source.OID)
				if hit.Source.Email == "" {
					t.Fatal("page served a discovery-only projection")
				}
			}
		}
		if !slices.Equal(got, want) {
			t.Fatalf("got %v, want %v", got, want)
		}
	}
}

func TestMobileExpansionModes(t *testing.T) {
	const seed = "9000000001"
	docs := []mobileTestDoc{
		{"i", "direct", map[string]string{"mobile": "8000000002", "alt": seed, "id": "111111111111", "oid": "direct", "region": "delhi-ncr"}},
		{"i", "master", map[string]string{"alt": "7000000003", "id": "111111111111", "oid": "master", "region": "delhi-ncr"}},
		{"i", "alt", map[string]string{"mobile": "7000000003", "id": "222222222222", "oid": "alt", "region": "delhi-ncr"}},
		{"i", "alt-master", map[string]string{"id": "222222222222", "oid": "alt-master", "region": "delhi-ncr"}},
		{"i", "mobile-only", map[string]string{"alt": "8000000002", "oid": "mobile-only", "region": "delhi-ncr"}},
	}
	for _, tc := range []struct {
		mode  string
		count int
	}{{"", 4}, {"all", 5}} {
		t.Run(tc.mode, func(t *testing.T) {
			t.Setenv("MOBILE_LINK_EXPANSION", tc.mode)
			result, err := mobileFixtureService(t, docs).ComprehensiveMobileSearch(context.Background(), seed, 0, 50, "delhi-ncr")
			if err != nil || result.Hits.Total.Value != tc.count {
				t.Fatalf("mode %q: result=%+v err=%v", tc.mode, result, err)
			}
		})
	}
}

func TestComprehensiveMobileSearchProcessesAllAlternateBatches(t *testing.T) {
	const seed = "9000000000"
	var docs []mobileTestDoc
	for i := 0; i < mobileBatchSize+1; i++ {
		alt := fmt.Sprintf("800000%04d", i)
		for j, pair := range [][2]string{{seed, alt}, {alt, ""}} {
			id := fmt.Sprintf("%03d-%d", i, j)
			fields := map[string]string{"region": "delhi-ncr", "mobile": pair[0], "alt": pair[1], "oid": id}
			if j == 1 && i == mobileBatchSize {
				fields["id"] = "LAST-FAMILY"
			}
			docs = append(docs, mobileTestDoc{"i", id, fields})
		}
	}
	docs = append(docs, mobileTestDoc{"i", "tail", map[string]string{"id": "LAST-FAMILY", "oid": "tail", "region": "delhi-ncr"}})
	res, err := mobileFixtureService(t, docs).ComprehensiveMobileSearch(context.Background(), seed, len(docs)-1, 1, "delhi-ncr")
	if err != nil {
		t.Fatal(err)
	}
	if res.Hits.Total.Value != len(docs) || len(res.Hits.Hits) != 1 || res.Hits.Hits[0].Source.OID != "tail" {
		t.Fatalf("missing last alternate family: %+v", res)
	}
}

func TestComprehensiveMobileSearchUsesExactFallback(t *testing.T) {
	const seed = "9000000001"
	var docs []mobileTestDoc
	for i, name := range []string{"Two Words", "Two Words", "Two"} {
		d := mobileTestDoc{"i", fmt.Sprint(i), map[string]string{"name": name, "fname": "Other Parent", "address": "Some Street", "region": "delhi-ncr", "oid": fmt.Sprint(i)}}
		if i == 0 {
			d.fields["mobile"] = seed
		}
		docs = append(docs, d)
	}
	res, err := mobileFixtureService(t, docs).ComprehensiveMobileSearch(context.Background(), seed, 0, 50, "delhi-ncr")
	if err != nil || res.Hits.Total.Value != 2 {
		t.Fatalf("result=%+v err=%v", res, err)
	}
}

func TestMobileSearchPreservesConfirmedScrollPages(t *testing.T) {
	for _, failure := range []string{"", "timeout", "failed shard", "short page"} {
		t.Run("scroll "+failure, func(t *testing.T) {
			step := 0
			svc := mobileTestService(t, func(r *http.Request) (*http.Response, error) {
				step++
				rows := func(start, end int) []mobileClause {
					var hits []mobileClause
					for i := start; i < end; i++ {
						id := fmt.Sprintf("%04d", i)
						doc := mobileClause{"oid": id}
						if i == 506 {
							doc["alt"] = "8000000002"
						}
						hits = append(hits, mobileClause{"_id": id, "_index": "people", "_source": doc})
					}
					return hits
				}
				reply := mobileClause{"took": 1}
				total := 507
				var hits []mobileClause
				switch step {
				case 1:
					hits = rows(0, 256)
					if r.URL.Query().Has("scroll") {
						t.Fatal("ordinary search opened scroll")
					}
				case 2:
					hits = rows(0, 256)
					if !r.URL.Query().Has("scroll") {
						t.Fatal("overflow did not open scroll")
					}
					reply["_scroll_id"] = "first"
				case 3:
					if r.Method != "POST" || r.URL.Path != "/_search/scroll" {
						t.Fatal(r.URL)
					}
					reply["_scroll_id"] = "last"
					hits = rows(256, 507)
					switch failure {
					case "timeout":
						reply["timed_out"] = true
					case "failed shard":
						reply["_shards"] = mobileClause{"failed": 1}
					case "short page":
						hits = nil
					}
				case 4:
					raw, _ := io.ReadAll(r.Body)
					if r.Method != "DELETE" || !strings.Contains(string(raw), "last") {
						t.Fatalf("scroll cleanup: %s %s", r.Method, raw)
					}
					return mobileReply(t, mobileClause{"succeeded": true}), nil
				case 5:
					raw, _ := io.ReadAll(r.Body)
					if !strings.Contains(string(raw), "8000000002") {
						t.Fatal("missed alternate on last scroll page")
					}
					hits = rows(507, 508)
					total = 1
				default:
					t.Fatalf("unexpected request %d", step)
				}
				reply["hits"] = mobileClause{"total": mobileClause{"value": total, "relation": "eq"}, "hits": hits}
				return mobileReply(t, reply), nil
			})
			res, err := svc.ComprehensiveMobileSearch(context.Background(), "9000000001", 0, 50, "delhi-ncr")
			wantSteps := 4
			if failure == "" {
				wantSteps = 5
			}
			if step != wantSteps || err != nil {
				t.Fatalf("steps=%d err=%v", step, err)
			}
			wantHits, wantTook := 508, 4
			if failure != "" {
				wantHits, wantTook = 256, 3
			}
			if res.Partial != (failure != "") || res.Hits.Total.Value != wantHits || len(res.Hits.Hits) != 50 || res.Took != wantTook {
				t.Fatalf("incomplete scroll result: %+v", res)
			}
		})
	}
}

func TestMobileSearchExpansionFailurePreservesStablePage(t *testing.T) {
	for _, from := range []int{0, 4} {
		t.Run(fmt.Sprintf("from %d", from), func(t *testing.T) {
			calls := 0
			svc := mobileTestService(t, func(r *http.Request) (*http.Response, error) {
				calls++
				var hits []mobileClause
				switch calls {
				case 1:
					// Deliberately return reverse document order, as a real _doc scan can.
					for n := 99; n >= 0; n-- {
						id := fmt.Sprintf("%03d", n)
						hits = append(hits, mobileClause{"_index": "i", "_id": id, "_source": Document{OID: id, Alt: "8000000002"}})
					}
				case 2:
					return nil, context.DeadlineExceeded
				case 3:
					if from == 0 {
						t.Fatal("first page needed a fetch after expansion timed out")
					}
					for n := from; n < from+2; n++ {
						id := fmt.Sprintf("%03d", n)
						hits = append(hits, mobileClause{"_index": "i", "_id": id, "_source": Document{OID: id, Alt: "8000000002"}})
					}
				default:
					t.Fatal("unexpected search call")
				}
				return mobileReply(t, mobileClause{"hits": mobileClause{"total": mobileClause{"value": len(hits), "relation": "eq"}, "hits": hits}}), nil
			})
			res, err := svc.ComprehensiveMobileSearch(context.Background(), "9000000001", from, 2, "delhi-ncr")
			if err != nil || !res.Partial || res.Hits.Total.Value != 100 || len(res.Hits.Hits) != 2 {
				t.Fatalf("res=%+v err=%v", res, err)
			}
			for i, hit := range res.Hits.Hits {
				if hit.Source.OID != fmt.Sprintf("%03d", from+i) {
					t.Fatalf("wrong page: %+v", res)
				}
			}
		})
	}
}

func TestMobileSearchFailureBeforeAnyHits(t *testing.T) {
	svc := mobileTestService(t, func(*http.Request) (*http.Response, error) { return nil, context.DeadlineExceeded })
	if result, err := svc.ComprehensiveMobileSearch(context.Background(), "9000000001", 0, 50, "delhi-ncr"); err == nil || result != nil {
		t.Fatalf("failed lookup reported results: %+v, %v", result, err)
	}
}
