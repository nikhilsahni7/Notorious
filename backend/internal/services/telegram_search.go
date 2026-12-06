package services

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/opensearch-project/opensearch-go/v3/opensearchapi"
	"golang.org/x/sync/errgroup"
)

const (
	maxTelegramResults = 5
	maxDirectScan      = 20
	maxExpansionHits   = 20
	maxExpansionTerms  = 20
)

var (
	ErrTelegramSearchUpstream       = errors.New("upstream search failed")
	ErrTelegramSearchIncomplete     = errors.New("search returned incomplete results")
	ErrTelegramSearchTooManyMatches = errors.New("too many direct matches")
	ErrTelegramSearchInvalidRecord  = errors.New("invalid search record")
	telegramValidPhone              = regexp.MustCompile(`^[0-9]{10,15}$`)
)

// decodeTelegramSearchResponse decodes up to maxHits valid documents, skipping
// individual malformed hits instead of failing the entire result set.
func decodeTelegramSearchResponse(resp *opensearchapi.SearchResp, maxHits int, partial bool) (*SearchResponse, int) {
	result := &SearchResponse{
		Partial: partial,
		Took:    resp.Took,
	}
	for _, hit := range resp.Hits.Hits {
		if len(result.Hits.Hits) >= maxHits {
			break
		}
		var doc Document
		if err := json.Unmarshal(hit.Source, &doc); err != nil {
			continue
		}
		result.Hits.Hits = append(result.Hits.Hits, struct {
			Source Document `json:"_source"`
			Score  float64  `json:"_score"`
		}{
			Source: doc,
			Score:  float64(hit.Score),
		})
	}
	result.Hits.Total.Value = len(result.Hits.Hits)
	return result, len(result.Hits.Hits)
}

// TelegramSearch expands through document IDs and one bounded alternate-phone
// hop when direct matches are fewer than 5. High-match queries short-circuit,
// and failed expansions fall back to direct matches when available.
func (s *OpenSearchService) TelegramSearch(ctx context.Context, kind, value, region string) (*SearchResponse, error) {
	value = strings.ToLower(strings.TrimSpace(value))
	var query map[string]interface{}
	switch kind {
	case "phone":
		query = map[string]interface{}{"bool": map[string]interface{}{"should": []interface{}{map[string]interface{}{"term": map[string]interface{}{"mobile": value}}, map[string]interface{}{"term": map[string]interface{}{"alt": value}}}, "minimum_should_match": 1}}
	case "auto":
		query = map[string]interface{}{"bool": map[string]interface{}{"should": []interface{}{map[string]interface{}{"term": map[string]interface{}{"mobile": value}}, map[string]interface{}{"term": map[string]interface{}{"alt": value}}, map[string]interface{}{"term": map[string]interface{}{"id": value}}}, "minimum_should_match": 1}}
	case "email":
		query = map[string]interface{}{"term": map[string]interface{}{"email": value}}
	case "master_id":
		query = map[string]interface{}{"term": map[string]interface{}{"id": value}}
	default:
		return nil, fmt.Errorf("invalid search type")
	}
	search := func(stage string, stageTimeout time.Duration, osTimeout string, q map[string]interface{}, size int, source interface{}, track interface{}, constantScore bool) (*opensearchapi.SearchResp, error) {
		queryBody := q
		if constantScore {
			queryBody = map[string]interface{}{
				"constant_score": map[string]interface{}{
					"filter": q,
				},
			}
		}
		body, err := json.Marshal(map[string]interface{}{"query": addRegionFilter(queryBody, region), "size": size, "_source": source, "track_total_hits": track, "timeout": osTimeout})
		if err != nil {
			return nil, err
		}
		callCtx := ctx
		if stageTimeout > 0 {
			var cancel context.CancelFunc
			callCtx, cancel = context.WithTimeout(ctx, stageTimeout)
			defer cancel()
		}
		started := time.Now()
		resp, err := s.api.Search(callCtx, &opensearchapi.SearchReq{Indices: s.cfg.OpenSearchIndices, Body: bytes.NewReader(body)})
		if err != nil {
			log.Printf("telegram search stage=%s type=%s failed duration=%s", stage, kind, time.Since(started).Round(time.Millisecond))
			return nil, ErrTelegramSearchUpstream
		}
		if resp.Timeout || resp.Shards.Failed > 0 {
			log.Printf("telegram search stage=%s type=%s incomplete duration=%s", stage, kind, time.Since(started).Round(time.Millisecond))
			return nil, ErrTelegramSearchIncomplete
		}
		if time.Since(started) > 2*time.Second {
			log.Printf("telegram search stage=%s type=%s slow duration=%s", stage, kind, time.Since(started).Round(time.Millisecond))
		}
		return resp, nil
	}
	initial, err := search("direct", 0, "5s", query, maxDirectScan, true, maxDirectScan+1, true)
	if err != nil {
		return nil, err
	}
	// A bounded scan protects the cluster. Tell the caller if more direct
	// matches exist, rather than claiming the resulting count is exhaustive.
	partial := initial.Hits.Total.Value > len(initial.Hits.Hits) || initial.Hits.Total.Relation == "gte"
	if len(initial.Hits.Hits) == 0 {
		return &SearchResponse{Partial: partial}, nil
	}
	directResult, directCount := decodeTelegramSearchResponse(initial, maxTelegramResults, partial)
	if directCount >= maxTelegramResults {
		directResult.Partial = partial || initial.Hits.Total.Value > maxTelegramResults
		return directResult, nil
	}
	ids := make(map[string]bool)
	for _, hit := range initial.Hits.Hits {
		var doc struct {
			ID string `json:"id"`
		}
		if err := json.Unmarshal(hit.Source, &doc); err != nil {
			continue
		}
		if isValidMasterID(doc.ID) {
			ids[strings.ToLower(doc.ID)] = true
		}
	}
	values := make([]string, 0, len(ids))
	for id := range ids {
		values = append(values, id)
	}
	sort.Strings(values)
	if len(values) > maxExpansionTerms {
		values = values[:maxExpansionTerms]
		partial = true
	}
	phones := make(map[string]bool)
	collectPhones := func(hits []opensearchapi.SearchHit) {
		for _, hit := range hits {
			var doc struct {
				Alt string `json:"alt"`
			}
			if json.Unmarshal(hit.Source, &doc) == nil {
				alt := strings.TrimSpace(doc.Alt)
				if telegramValidPhone.MatchString(alt) {
					phones[alt] = true
				}
			}
		}
	}
	collectPhones(initial.Hits.Hits)
	roundOneNumbers := func() []string {
		if len(phones) == 0 {
			return nil
		}
		numbers := make([]string, 0, len(phones))
		for number := range phones {
			numbers = append(numbers, number)
		}
		sort.Strings(numbers)
		if len(numbers) > maxExpansionTerms {
			numbers = numbers[:maxExpansionTerms]
			partial = true
		}
		return numbers
	}()
	alternatesQuery := func(numbers []string) map[string]interface{} {
		return map[string]interface{}{"bool": map[string]interface{}{"should": []interface{}{map[string]interface{}{"terms": map[string]interface{}{"mobile": numbers}}, map[string]interface{}{"terms": map[string]interface{}{"alt": numbers}}}, "minimum_should_match": 1}}
	}
	// Run the documents hop and the first alternates hop concurrently: both
	// derive only from the direct hits, so neither waits for the other.
	linked := initial
	var alternateRoundOne *opensearchapi.SearchResp
	g, gctx := errgroup.WithContext(ctx)
	if len(values) > 0 {
		g.Go(func() error {
			var err error
			linked, err = search("documents", 3*time.Second, "3s", map[string]interface{}{"terms": map[string]interface{}{"id": values}}, maxExpansionHits, []string{"id", "mobile", "alt"}, maxExpansionHits+1, true)
			_ = gctx
			return err
		})
	}
	if len(roundOneNumbers) > 0 {
		roundOne := roundOneNumbers
		g.Go(func() error {
			var e error
			alternateRoundOne, e = search("alternates-r1", 3*time.Second, "3s", alternatesQuery(roundOne), maxExpansionHits, []string{"id"}, maxExpansionHits+1, true)
			_ = gctx
			return e
		})
	}
	if err := g.Wait(); err != nil {
		if directCount > 0 {
			log.Printf("telegram search stage=expansion type=%s fallback=direct", kind)
			directResult.Partial = true
			return directResult, nil
		}
		return nil, err
	}
	if linked != initial {
		partial = partial || linked.Hits.Total.Value > len(linked.Hits.Hits) || linked.Hits.Total.Relation == "gte"
	}
	if alternateRoundOne != nil {
		partial = partial || alternateRoundOne.Hits.Total.Value > len(alternateRoundOne.Hits.Hits) || alternateRoundOne.Hits.Total.Relation == "gte"
		for _, hit := range alternateRoundOne.Hits.Hits {
			var doc struct {
				ID string `json:"id"`
			}
			if json.Unmarshal(hit.Source, &doc) == nil && isValidMasterID(doc.ID) {
				ids[strings.ToLower(doc.ID)] = true
			}
		}
	}
	knownPhones := make(map[string]bool, len(phones))
	for p := range phones {
		knownPhones[p] = true
	}
	if linked != initial {
		collectPhones(linked.Hits.Hits)
	}
	var numbers []string
	if len(phones) > 0 {
		numbers = make([]string, 0, len(phones))
		for number := range phones {
			numbers = append(numbers, number)
		}
		sort.Strings(numbers)
		if len(numbers) > maxExpansionTerms {
			numbers = numbers[:maxExpansionTerms]
			partial = true
		}
	}
	// Second alternates round only for numbers the documents hop surfaced
	// beyond round one. Identical union semantics, one overlapped stage saved
	// in the common case where the documents hop adds nothing new.
	var roundTwo []string
	if alternateRoundOne != nil {
		for _, number := range numbers {
			if !knownPhones[number] {
				roundTwo = append(roundTwo, number)
			}
		}
	} else if len(numbers) > 0 {
		// Round one never ran (no phones in the direct hits) but the
		// documents hop surfaced some: run the full alternates hop now,
		// exactly as the sequential version would have.
		roundTwo = numbers
	}
	if len(roundTwo) > 0 {
		alternate, e := search("alternates-r2", 3*time.Second, "3s", alternatesQuery(roundTwo), maxExpansionHits, []string{"id"}, maxExpansionHits+1, true)
		if e != nil {
			if directCount > 0 {
				log.Printf("telegram search stage=alternates-r2 type=%s fallback=direct", kind)
				directResult.Partial = true
				return directResult, nil
			}
			return nil, e
		}
		partial = partial || alternate.Hits.Total.Value > len(alternate.Hits.Hits) || alternate.Hits.Total.Relation == "gte"
		for _, hit := range alternate.Hits.Hits {
			var doc struct {
				ID string `json:"id"`
			}
			if json.Unmarshal(hit.Source, &doc) == nil && isValidMasterID(doc.ID) {
				ids[strings.ToLower(doc.ID)] = true
			}
		}
	} else if alternateRoundOne == nil {
		// No alternates hop ran at all (no phones anywhere): nothing to merge.
		_ = numbers
	}
	values = values[:0]
	for id := range ids {
		values = append(values, id)
	}
	sort.Strings(values)
	if len(values) > maxExpansionTerms {
		values = values[:maxExpansionTerms]
		partial = true
	}
	should := []interface{}{query}
	if len(values) > 0 {
		should = append(should, map[string]interface{}{"terms": map[string]interface{}{"id": values}})
	}
	if len(numbers) > 0 {
		should = append(should, map[string]interface{}{"terms": map[string]interface{}{"mobile": numbers}}, map[string]interface{}{"terms": map[string]interface{}{"alt": numbers}})
	}
	expanded, err := search("results", 4*time.Second, "4s", map[string]interface{}{"bool": map[string]interface{}{"should": should, "minimum_should_match": 1}}, maxTelegramResults, true, false, false)
	if err != nil {
		if directCount > 0 {
			log.Printf("telegram search stage=results type=%s fallback=direct", kind)
			directResult.Partial = true
			return directResult, nil
		}
		return nil, err
	}
	result, count := decodeTelegramSearchResponse(expanded, maxTelegramResults, partial)
	if count == 0 && len(expanded.Hits.Hits) > 0 {
		if directCount > 0 {
			directResult.Partial = true
			return directResult, nil
		}
		return nil, ErrTelegramSearchInvalidRecord
	}
	return result, nil
}
