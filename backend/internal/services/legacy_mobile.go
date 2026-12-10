package services

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/opensearch-project/opensearch-go/v3/opensearchapi"
)

// LegacyComprehensiveMobileSearch restores the mobile search logic from commit
// 4db979ac7c007d0a5cc1387165c480ffbe0cf113 (no multi-hop linked-phone expansion
// and no progressive session polling):
// 1. Direct matches in mobile and alt fields.
// 2. If valid Master IDs (id field) are found, fetch matching Master ID records
//    (exact + prefix for suffixes like M, A, B) up to 500 results.
// 3. Otherwise, exact name + fname + address fallback up to 100 results.
func (s *OpenSearchService) LegacyComprehensiveMobileSearch(parent context.Context, mobileNumber string, size int, userRegion string) (*SearchResponse, error) {
	mobileNumber = strings.TrimSpace(mobileNumber)
	if mobileNumber == "" {
		return nil, fmt.Errorf("mobile number cannot be empty")
	}

	if size <= 0 || size > 100 {
		size = 50
	}

	// Step 1: Search for the mobile number in both mobile and alt fields
	initialQuery := map[string]interface{}{
		"bool": map[string]interface{}{
			"should": []map[string]interface{}{
				{
					"term": map[string]interface{}{
						"mobile": strings.ToLower(mobileNumber),
					},
				},
				{
					"term": map[string]interface{}{
						"alt": strings.ToLower(mobileNumber),
					},
				},
			},
			"minimum_should_match": 1,
		},
	}

	initialQuery = addRegionFilter(initialQuery, userRegion)

	initialSearchBody := map[string]interface{}{
		"query":   initialQuery,
		"size":    size,
		"_source": true,
		"timeout": "5s",
	}

	bodyJSON, _ := json.Marshal(initialSearchBody)

	ctx, cancel := context.WithTimeout(parent, 10*time.Second)
	defer cancel()

	initialResp, err := s.api.Search(
		ctx,
		&opensearchapi.SearchReq{
			Indices: s.cfg.OpenSearchIndices,
			Body:    bytes.NewReader(bodyJSON),
			Params: opensearchapi.SearchParams{
				RequestCache: opensearchapi.ToPointer(true),
			},
		},
	)
	if err != nil {
		return nil, fmt.Errorf("initial mobile search failed: %w", err)
	}

	masterIDSet := make(map[string]bool)
	var initialDocs []Document
	for _, hit := range initialResp.Hits.Hits {
		var doc Document
		if err := json.Unmarshal(hit.Source, &doc); err != nil {
			continue
		}
		initialDocs = append(initialDocs, doc)

		if doc.ID != "" && isValidMasterID(doc.ID) {
			masterIDSet[doc.ID] = true
		}
	}

	if len(initialDocs) == 0 {
		empty := &SearchResponse{Took: initialResp.Took}
		empty.Hits.Hits = []DocumentHit{}
		return empty, nil
	}

	// Step 2: Build comprehensive query with collected Master IDs (or exact fallback)
	var comprehensiveShould []map[string]interface{}

	comprehensiveShould = append(comprehensiveShould, map[string]interface{}{
		"bool": map[string]interface{}{
			"should": []map[string]interface{}{
				{
					"term": map[string]interface{}{
						"mobile": strings.ToLower(mobileNumber),
					},
				},
				{
					"term": map[string]interface{}{
						"alt": strings.ToLower(mobileNumber),
					},
				},
			},
			"minimum_should_match": 1,
			"boost":                3.0,
		},
	})

	if len(masterIDSet) > 0 {
		for masterID := range masterIDSet {
			comprehensiveShould = append(comprehensiveShould, map[string]interface{}{
				"bool": map[string]interface{}{
					"should": []map[string]interface{}{
						{
							"term": map[string]interface{}{
								"id": masterID,
							},
						},
						{
							"prefix": map[string]interface{}{
								"id": masterID,
							},
						},
					},
					"minimum_should_match": 1,
					"boost":                2.0,
				},
			})
		}
	} else {
		for _, doc := range initialDocs {
			if doc.Name != "" && doc.Fname != "" && doc.Address != "" {
				exactMatchQuery := map[string]interface{}{
					"bool": map[string]interface{}{
						"must": []map[string]interface{}{
							{
								"term": map[string]interface{}{
									"name": map[string]interface{}{
										"value":            strings.ToLower(strings.TrimSpace(doc.Name)),
										"case_insensitive": true,
									},
								},
							},
							{
								"term": map[string]interface{}{
									"fname": map[string]interface{}{
										"value":            strings.ToLower(strings.TrimSpace(doc.Fname)),
										"case_insensitive": true,
									},
								},
							},
							{
								"term": map[string]interface{}{
									"address": map[string]interface{}{
										"value":            strings.ToLower(strings.TrimSpace(doc.Address)),
										"case_insensitive": true,
									},
								},
							},
						},
						"boost": 1.5,
					},
				}
				comprehensiveShould = append(comprehensiveShould, exactMatchQuery)
			}
		}
	}

	comprehensiveQuery := map[string]interface{}{
		"bool": map[string]interface{}{
			"should":               comprehensiveShould,
			"minimum_should_match": 1,
		},
	}
	comprehensiveQuery = addRegionFilter(comprehensiveQuery, userRegion)

	comprehensiveSize := 100
	if len(masterIDSet) > 0 {
		comprehensiveSize = 500
	}
	trackTotalHits := comprehensiveSize

	comprehensiveSearchBody := map[string]interface{}{
		"query":            comprehensiveQuery,
		"size":             comprehensiveSize,
		"track_total_hits": trackTotalHits,
		"_source":          true,
		"timeout":          "10s",
		"sort": []map[string]interface{}{
			{
				"_score": map[string]string{
					"order": "desc",
				},
			},
		},
	}

	comprehensiveBodyJSON, _ := json.Marshal(comprehensiveSearchBody)

	ctx2, cancel2 := context.WithTimeout(parent, 15*time.Second)
	defer cancel2()

	comprehensiveResp, err := s.api.Search(
		ctx2,
		&opensearchapi.SearchReq{
			Indices: s.cfg.OpenSearchIndices,
			Body:    bytes.NewReader(comprehensiveBodyJSON),
			Params: opensearchapi.SearchParams{
				RequestCache: opensearchapi.ToPointer(true),
			},
		},
	)
	if err != nil {
		log.Printf("Legacy comprehensive mobile search failed, falling back to initial results: %v", err)
		return s.convertToSearchResponse(initialResp)
	}

	return s.convertToSearchResponse(comprehensiveResp)
}
