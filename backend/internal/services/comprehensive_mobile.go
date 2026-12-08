package services

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"maps"
	"os"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/opensearch-project/opensearch-go/v3/opensearchapi"
)

// A local Indian mobile and its country-prefixed forms refer to the same
// number. Keep other full numbers exact, and ignore placeholders in alt fields.
var indianMobile = regexp.MustCompile(`^(?:(?:\+?91)[ -]?)?([6-9][0-9]{9})$`)
var fullPhone = regexp.MustCompile(`^\+?[0-9]{10,15}$`)

func phoneLinkKey(value string) string {
	value = strings.TrimSpace(value)
	if m := indianMobile.FindStringSubmatch(value); m != nil {
		return m[1]
	}
	if fullPhone.MatchString(value) {
		return value
	}
	return ""
}

// Group exact keyword variants into one terms query per field.
func phoneLinkTerms(numbers []string) []mobileClause {
	var values []string
	for _, n := range numbers {
		forms := []string{n}
		if len(n) == 10 && indianMobile.MatchString(n) {
			forms = append(forms, "91"+n, "+91"+n, "+91 "+n, "91 "+n, "+91-"+n, "91-"+n)
		}
		for _, v := range forms {
			values = append(values, v, " "+v, v+" ", " "+v+" ")
		}
	}
	return []mobileClause{
		{"terms": mobileClause{"mobile": values}},
		{"terms": mobileClause{"alt": values}},
	}
}

type mobileClause = map[string]any

// A 12-digit master ID and its single-letter source suffixes identify one
// family. Other master IDs match exactly, including alphanumeric IDs.
var masterFamily = regexp.MustCompile(`^([0-9]{12})[a-z]?$`)

func mobileMasterKey(id string) string {
	id = strings.ToLower(strings.TrimSpace(id))
	if !isValidMasterID(id) || !strings.ContainsAny(id, "0123456789abcdefghijklmnopqrstuvwxyz") {
		return ""
	}
	if family := masterFamily.FindStringSubmatch(id); family != nil {
		return family[1]
	}
	return id
}

func mobileMasterTerms(keys []string) []mobileClause {
	var values []string
	for _, key := range keys {
		values = append(values, key, " "+key, key+" ", " "+key+" ")
		if masterFamily.MatchString(key) {
			for suffix := 'a'; suffix <= 'z'; suffix++ {
				v := key + string(suffix)
				values = append(values, v, " "+v, v+" ", " "+v+" ")
			}
		}
	}
	return []mobileClause{{"terms": mobileClause{"id": values}}}
}

type mobileHitKey struct{ index, id string }

const (
	mobileBatchSize    = 128
	mobileQueryTimeout = 20 * time.Second
	mobileSearchBudget = 60 * time.Second
	mobilePageReserve  = 5 * time.Second
)

// Small searches take one request per batch. For larger batches, restart
// with a scroll snapshot and consume that snapshot from its first hit.
func (s *OpenSearchService) scanMobileBatch(ctx context.Context, region string, clauses []mobileClause, source any, visit func(opensearchapi.SearchHit) error) (int, error) {
	const pageSize = 256
	body, err := json.Marshal(mobileClause{
		"query":   addRegionFilter(mobileClause{"bool": mobileClause{"should": clauses, "minimum_should_match": 1}}, region),
		"_source": source, "size": pageSize, "sort": []string{"_doc"},
		"track_total_hits": true, "timeout": mobileQueryTimeout.String(),
	})
	if err != nil {
		return 0, err
	}
	search := func(scroll time.Duration) (*opensearchapi.SearchResp, error) {
		return s.api.Search(ctx, &opensearchapi.SearchReq{
			Indices: s.cfg.OpenSearchIndices, Body: bytes.NewReader(body),
			Params: opensearchapi.SearchParams{Scroll: scroll, AllowPartialSearchResults: opensearchapi.ToPointer(false)},
		})
	}
	resp, err := search(0)
	if err != nil {
		return 0, err
	}
	took := resp.Took
	incomplete := errors.New("incomplete OpenSearch mobile search batch")
	if resp.Timeout || resp.Shards.Failed > 0 {
		return took, incomplete
	}
	var scrollID string
	const keepAlive = time.Minute
	if resp.Hits.Total.Relation != "eq" || resp.Hits.Total.Value > len(resp.Hits.Hits) {
		resp, err = search(keepAlive)
		if err != nil {
			return took, err
		}
		took += resp.Took
		if resp.ScrollID != nil {
			scrollID = *resp.ScrollID
		}
		defer func() {
			if scrollID != "" {
				cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Second)
				defer cancel()
				body, _ := json.Marshal(mobileClause{"scroll_id": []string{scrollID}})
				if _, err := s.api.Scroll.Delete(cleanup, opensearchapi.ScrollDeleteReq{Body: bytes.NewReader(body)}); err != nil {
					log.Printf("Mobile search scroll cleanup failed: %v", err)
				}
			}
		}()
	}
	if resp.Timeout || resp.Shards.Failed > 0 || resp.Hits.Total.Relation != "eq" {
		return took, incomplete
	}
	total := resp.Hits.Total.Value
	hits := resp.Hits.Hits
	for read := 0; ; {
		for _, hit := range hits {
			if err := visit(hit); err != nil {
				return took, err
			}
		}
		read += len(hits)
		if read == total {
			return took, nil
		}
		if read > total || len(hits) == 0 || scrollID == "" {
			return took, incomplete
		}
		next, err := s.api.Scroll.Get(ctx, opensearchapi.ScrollGetReq{
			ScrollID: scrollID, Params: opensearchapi.ScrollGetParams{Scroll: keepAlive},
		})
		if err != nil {
			return took, err
		}
		took += next.Took
		if next.ScrollID != nil {
			scrollID = *next.ScrollID
		}
		if next.Timeout || next.TerminatedEarly || next.Shards.Failed > 0 {
			return took, incomplete
		}
		hits = next.Hits.Hits
	}
}

// ComprehensiveMobileSearch follows the submitted phone, its master-ID
// families, phones found on those records, then those phones' master IDs.
// A phone on the final ID hop does not start another traversal.
func (s *OpenSearchService) ComprehensiveMobileSearch(parent context.Context, number string, from, size int, region string) (*SearchResponse, error) {
	number = strings.TrimSpace(number)
	if number == "" {
		return nil, errors.New("mobile number cannot be empty")
	}
	if size <= 0 || size > 100 {
		size = 50
	}
	ctx, cancel := context.WithTimeout(parent, mobileSearchBudget)
	defer cancel()

	// Keep identities for counting and ordering, but at most one response
	// page of full records during discovery. Deep offsets never allocate a
	// from+size buffer.
	ranks := make(map[mobileHitKey]int)
	pageDocs := make(map[mobileHitKey]Document)
	result := &SearchResponse{}
	compare := func(a, b mobileHitKey) int {
		return cmp.Or(cmp.Compare(ranks[a], ranks[b]), strings.Compare(a.index, b.index), strings.Compare(a.id, b.id))
	}
	// Keep the actual first page in result order. The index returns hits in
	// _doc order, so its first N hits need not be the page shown to the user.
	var firstPage []mobileHitKey
	discoveryCtx := ctx
	if from > 0 {
		// Leave time within the existing deadline to hydrate a later page.
		var cancelDiscovery context.CancelFunc
		discoveryCtx, cancelDiscovery = context.WithTimeout(ctx, mobileSearchBudget-mobilePageReserve)
		defer cancelDiscovery()
	}
	scan := func(rank int, clauses []mobileClause, fields []string, collect func(Document)) error {
		cacheDocs := len(firstPage) < size || rank == ranks[firstPage[len(firstPage)-1]]
		var source any = false
		if cacheDocs {
			source = true
		} else if len(fields) > 0 {
			source = fields
		}
		took, err := s.scanMobileBatch(discoveryCtx, region, clauses, source, func(hit opensearchapi.SearchHit) error {
			key := mobileHitKey{hit.Index, hit.ID}
			if key.index == "" || key.id == "" {
				return errors.New("missing OpenSearch record identity")
			}
			if _, seen := ranks[key]; seen {
				return nil
			}
			ranks[key] = rank
			pos := size
			if cacheDocs {
				pos, _ = slices.BinarySearchFunc(firstPage, key, compare)
			}
			if collect != nil || pos < size {
				var doc Document
				if err := json.Unmarshal(hit.Source, &doc); err != nil {
					delete(ranks, key)
					return err
				}
				if collect != nil {
					collect(doc)
				}
				if pos < size {
					if len(firstPage) == size {
						delete(pageDocs, firstPage[size-1])
						firstPage = firstPage[:size-1]
					}
					firstPage = slices.Insert(firstPage, pos, key)
					pageDocs[key] = doc
				}
			}
			return nil
		})
		result.Took += took
		return err
	}

	if err := discoverMobile(number, false, scan); err != nil {
		if parent.Err() != nil || len(ranks) == 0 {
			return nil, err
		}
		log.Printf("Mobile search returning %d confirmed records after incomplete discovery: %v", len(ranks), err)
		result.Partial = true
	}

	result.Hits.Total.Value = len(ranks)
	from = max(0, from)
	if from >= len(ranks) {
		if result.Partial {
			return nil, errors.New("requested page has no confirmed matches yet")
		}
		return result, nil
	}
	page := firstPage
	if from > 0 {
		keys := slices.Collect(maps.Keys(ranks))
		slices.SortFunc(keys, compare)
		page = keys[from : from+min(size, len(keys)-from)]
	}
	// Only fetch page records that weren't retained during traversal. Match
	// both index and document ID, and apply the user's region here too.
	missing := make(map[string][]string)
	for _, key := range page {
		if _, ok := pageDocs[key]; !ok {
			missing[key.index] = append(missing[key.index], key.id)
		}
	}
	if len(missing) > 0 {
		var clauses []mobileClause
		for index, ids := range missing {
			clauses = append(clauses, mobileClause{"bool": mobileClause{"filter": []mobileClause{
				{"term": mobileClause{"_index": index}}, {"ids": mobileClause{"values": ids}},
			}}})
		}
		took, err := s.scanMobileBatch(ctx, region, clauses, true, func(hit opensearchapi.SearchHit) error {
			var doc Document
			if err := json.Unmarshal(hit.Source, &doc); err != nil {
				return err
			}
			pageDocs[mobileHitKey{hit.Index, hit.ID}] = doc
			return nil
		})
		if err != nil {
			return nil, fmt.Errorf("fetch mobile results page: %w", err)
		}
		result.Took += took
	}
	for _, key := range page {
		doc, ok := pageDocs[key]
		if !ok {
			return nil, errors.New("mobile search result changed during lookup")
		}
		result.Hits.Hits = append(result.Hits.Hits, struct {
			Source Document `json:"_source"`
			Score  float64  `json:"_score"`
		}{Source: doc})
	}
	return result, nil
}

func discoverMobile(number string, quick bool, scan func(int, []mobileClause, []string, func(Document)) error) error {
	seed := phoneLinkKey(number)
	if seed == "" {
		seed = number
	}
	firstIDs, linkedIDs, phones := map[string]bool{}, map[string]bool{}, map[string]bool{}
	// Set MOBILE_LINK_EXPANSION=all to restore expansion through both phone fields.
	expandAllPhones := strings.EqualFold(strings.TrimSpace(os.Getenv("MOBILE_LINK_EXPANSION")), "all")
	collectPhones := func(doc Document) {
		values := []string{doc.Alt}
		if expandAllPhones {
			values = append(values, doc.Mobile)
		}
		for _, value := range values {
			if key := phoneLinkKey(value); key != "" && key != seed {
				phones[key] = true
			}
		}
	}
	type identity struct{ name, father, address string }
	fallbacks := make(map[identity]bool)
	collectDirect := func(doc Document) {
		if id := mobileMasterKey(doc.ID); id != "" {
			firstIDs[id] = true
			fallbacks = nil
		} else if fallbacks != nil && doc.Name != "" && doc.Fname != "" && doc.Address != "" {
			fallbacks[identity{doc.Name, doc.Fname, doc.Address}] = true
		}
		collectPhones(doc)
	}
	fields := []string{"id", "mobile", "alt", "name", "fname", "address"}
	if quick {
		// Publish ordinary keyword hits first. The complete variant scan below
		// remains authoritative even when this optional fast path misses.
		_ = scan(-1, []mobileClause{{"term": mobileClause{"mobile": seed}}, {"term": mobileClause{"alt": seed}}}, fields, collectDirect)
	}
	err := scan(0, phoneLinkTerms([]string{seed}), fields, collectDirect)
	if err != nil {
		return fmt.Errorf("direct phone matches: %w", err)
	}
	for keys := range slices.Chunk(slices.Sorted(maps.Keys(firstIDs)), mobileBatchSize) {
		if err := scan(1, mobileMasterTerms(keys), []string{"mobile", "alt"}, collectPhones); err != nil {
			return fmt.Errorf("direct master IDs: %w", err)
		}
	}
	for keys := range slices.Chunk(slices.Sorted(maps.Keys(phones)), mobileBatchSize) {
		err := scan(2, phoneLinkTerms(keys), []string{"id"}, func(doc Document) {
			if id := mobileMasterKey(doc.ID); id != "" && !firstIDs[id] {
				linkedIDs[id] = true
			}
		})
		if err != nil {
			return fmt.Errorf("linked phones: %w", err)
		}
	}
	for keys := range slices.Chunk(slices.Sorted(maps.Keys(linkedIDs)), mobileBatchSize) {
		if err := scan(3, mobileMasterTerms(keys), nil, nil); err != nil {
			return fmt.Errorf("linked phone master IDs: %w", err)
		}
	}
	// Preserve the web search's exact identity fallback when neither phone
	// step found a usable master ID. All three keyword fields must match.
	if len(firstIDs) == 0 && len(linkedIDs) == 0 {
		for group := range slices.Chunk(slices.Collect(maps.Keys(fallbacks)), mobileBatchSize) {
			var clauses []mobileClause
			for _, person := range group {
				clauses = append(clauses, mobileClause{"bool": mobileClause{"filter": []mobileClause{
					{"term": mobileClause{"name.keyword": person.name}},
					{"term": mobileClause{"fname.keyword": person.father}},
					{"term": mobileClause{"address.keyword": person.address}},
				}}})
			}
			if err := scan(4, clauses, nil, nil); err != nil {
				return fmt.Errorf("exact identity fallback: %w", err)
			}
		}
	}
	return nil
}
