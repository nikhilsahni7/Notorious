package services

import (
	"bytes"
	"context"
	"crypto/sha1"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"math"
	"math/rand"
	"net/http"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"notorious-backend/internal/config"

	opensearch "github.com/opensearch-project/opensearch-go/v3"
	"github.com/opensearch-project/opensearch-go/v3/opensearchapi"
)

type OpenSearchService struct {
	client  *opensearch.Client
	api     *opensearchapi.Client
	cfg     *config.Config
	yearSeq uint64
}

var registrationYearCycle = [...]int{2022, 2023, 2024, 2025, 2026}

type Document struct {
	Mobile             string `json:"mobile"`
	Name               string `json:"name"`
	Fname              string `json:"fname"`
	Address            string `json:"address"`
	AltAddress         string `json:"alt_address"`
	Alt                string `json:"alt"`
	ID                 string `json:"id"`
	OID                string `json:"oid"`
	Email              string `json:"email"`
	YearOfRegistration int    `json:"year_of_registration"`
	Region             string `json:"region"` // "pan-india" or "delhi-ncr" - for ultra-fast filtering
	InternalID         string `json:"-"`
}

type SearchRequest struct {
	Progressive bool     `json:"progressive,omitempty"`
	Query       string   `json:"query"`
	Fields      []string `json:"fields"`
	AndOr       string   `json:"and_or"` // "AND" or "OR"
	Size        int      `json:"size"`
	From        int      `json:"from"`        // Pagination offset
	UserRegion  string   `json:"user_region"` // User's region for filtering: "pan-india" or "delhi-ncr"
}

// Refinement represents a single field-value filter to apply
type Refinement struct {
	Field string `json:"field"`
	Value string `json:"value"`
}

// RefineRequest represents a request to refine existing search results
type RefineRequest struct {
	BaseQuery          string       `json:"base_query"`          // Original search query
	BaseOperator       string       `json:"base_operator"`       // AND/OR for base query
	Refinements        []Refinement `json:"refinements"`         // Additional filters
	RefinementOperator string       `json:"refinement_operator"` // AND/OR for refinements
	Size               int          `json:"size"`                // Results per page
	From               int          `json:"from"`                // Pagination offset
	UserRegion         string       `json:"user_region"`         // User's region for filtering
}

type DocumentHit = struct {
	Source Document `json:"_source"`
	Score  float64  `json:"_score"`
}

type SearchResponse struct {
	Partial bool `json:"partial,omitempty"`
	Hits    struct {
		Total struct {
			Value int `json:"value"`
		} `json:"total"`
		Hits []DocumentHit `json:"hits"`
	} `json:"hits"`
	Took int `json:"took"`
}

func NewOpenSearchService(cfg *config.Config) *OpenSearchService {
	// Create OpenSearch client with basic auth
	client, err := opensearch.NewClient(opensearch.Config{
		Addresses: []string{cfg.OpenSearchEndpoint},
		Username:  cfg.OpenSearchMasterUser,
		Password:  cfg.OpenSearchMasterPass,
	})
	if err != nil {
		log.Fatalf("Error creating OpenSearch client: %v", err)
	}

	apiClient, err := opensearchapi.NewClient(opensearchapi.Config{Client: opensearch.Config{
		Addresses: []string{cfg.OpenSearchEndpoint},
		Username:  cfg.OpenSearchMasterUser,
		Password:  cfg.OpenSearchMasterPass,
	}})
	if err != nil {
		log.Fatalf("Error creating OpenSearch API client: %v", err)
	}

	return &OpenSearchService{
		client: client,
		api:    apiClient,
		cfg:    cfg,
	}
}

// Embedded so the ingest binaries work from any working directory
// (systemd on EC2 has no repo checkout - a relative file read fataled there).
//
//go:embed templates/people_v1.json
var indexTemplateJSON []byte

func (s *OpenSearchService) ApplyIndexTemplate() error {
	templateJSON := indexTemplateJSON

	req := opensearchapi.IndexTemplateCreateReq{
		IndexTemplate: "people_v1",
		Body:          bytes.NewReader(templateJSON),
	}

	resp, err := s.api.IndexTemplate.Create(context.Background(), req)
	if err != nil {
		var apiErr opensearchapi.Error
		if errors.As(err, &apiErr) && apiErr.Status == http.StatusBadRequest && strings.Contains(apiErr.Err.Reason, "already exists") {
			log.Printf("Index template people_v1 already exists; skipping creation")
			return nil
		}
		return fmt.Errorf("error applying index template: %w", err)
	}

	log.Printf("Index template applied successfully: acknowledged=%t", resp.Acknowledged)
	return nil
}

func (s *OpenSearchService) CreateIndex() error {
	indexSettings := fmt.Sprintf(`{
		"settings": {
			"number_of_shards": 6,
			"number_of_replicas": %d,
			"refresh_interval": "-1"
		}
	}`, s.cfg.OpenSearchReplicas)

	resp, err := s.api.Indices.Create(
		context.Background(),
		opensearchapi.IndicesCreateReq{
			Index: s.cfg.OpenSearchIndex,
			Body:  strings.NewReader(indexSettings),
		},
	)
	if err != nil {
		var apiErr opensearchapi.Error
		if errors.As(err, &apiErr) && apiErr.Status == http.StatusBadRequest &&
			strings.Contains(apiErr.Err.Type, "resource_already_exists_exception") {
			log.Printf("Index %s already exists; skipping creation", s.cfg.OpenSearchIndex)
			return nil
		}
		return fmt.Errorf("error creating index: %w", err)
	}

	log.Printf("Index created successfully: index=%s acknowledged=%t", resp.Index, resp.Acknowledged)
	return nil
}

func (s *OpenSearchService) BulkIndex(documents []Document) error {
	if len(documents) == 0 {
		return nil
	}

	var buf bytes.Buffer
	buf.Grow(len(documents) * 320)
	for _, doc := range documents {
		// Create index action
		docID := doc.InternalID
		if docID == "" {
			docID = generateDocumentID(doc)
		}

		indexAction := map[string]interface{}{
			"index": map[string]interface{}{
				"_index": s.cfg.OpenSearchIndex,
				"_id":    docID,
			},
		}

		indexActionJSON, _ := json.Marshal(indexAction)
		buf.Write(indexActionJSON)
		buf.WriteString("\n")

		// Add document
		docJSON, _ := json.Marshal(doc)
		buf.Write(docJSON)
		buf.WriteString("\n")
	}

	var lastErr error
	maxAttempts := int(math.Max(1, float64(s.cfg.OpenSearchBulkMaxAttempts)))

	for attempt := 1; attempt <= maxAttempts; attempt++ {
		resp, err := s.api.Bulk(
			context.Background(),
			opensearchapi.BulkReq{
				Body: bytes.NewReader(buf.Bytes()),
			},
		)
		if err != nil {
			lastErr = fmt.Errorf("bulk request failed on attempt %d/%d: %w", attempt, maxAttempts, err)
		} else {
			if resp.Errors {
				if bulkErr := s.inspectBulkErrors(resp); bulkErr != nil {
					lastErr = fmt.Errorf("bulk request returned item errors on attempt %d/%d: %w", attempt, maxAttempts, bulkErr)
				} else {
					log.Printf("Bulk indexed %d documents with recoverable errors on attempt %d", len(documents), attempt)
					return nil
				}
			} else {
				return nil
			}
		}

		if attempt < maxAttempts {
			backoff := s.cfg.OpenSearchBulkRetryBase * time.Duration(1<<uint(attempt-1))
			jitter := time.Duration(rand.Int63n(int64(time.Second)))
			wait := backoff + jitter
			log.Printf("Retrying bulk index (attempt %d/%d) after %s due to error: %v", attempt, maxAttempts, wait, lastErr)
			time.Sleep(wait)
		}
	}

	return lastErr
}

func (s *OpenSearchService) inspectBulkErrors(resp *opensearchapi.BulkResp) error {
	if resp == nil || !resp.Errors {
		return nil
	}

	var failureMessages []string
	failedCount := 0
	for idx, item := range resp.Items {
		for action, result := range item {
			if result.Error != nil {
				failedCount++
				failureMessages = append(failureMessages, fmt.Sprintf("item %d action %s status %d type=%s reason=%s", idx, action, result.Status, result.Error.Type, result.Error.Reason))
			} else if result.Status >= 300 {
				failedCount++
				failureMessages = append(failureMessages, fmt.Sprintf("item %d action %s returned status %d", idx, action, result.Status))
			}
		}
	}

	if failedCount == 0 {
		return nil
	}

	if len(failureMessages) > 5 {
		failureMessages = failureMessages[:5]
	}

	return fmt.Errorf("bulk had %d failed items, sample: %s", failedCount, strings.Join(failureMessages, "; "))
}

type rawMongoID struct {
	OID string `json:"$oid"`
}

type rawJSONDoc struct {
	Mobile  string      `json:"mobile"`
	Name    string      `json:"name"`
	Fname   string      `json:"fname"`
	Address string      `json:"address"`
	Alt     string      `json:"alt"`
	ID      string      `json:"id"`
	OID     string      `json:"oid"`
	Email   string      `json:"email"`
	RawID   *rawMongoID `json:"_id"`
	Region  string      `json:"region"`
}

// TransformRawJSON unmarshals a raw JSON object directly into a typed struct
// and applies the exact same normalization rules as TransformDocument.
func (s *OpenSearchService) TransformRawJSON(raw []byte) (Document, error) {
	var r rawJSONDoc
	if err := json.Unmarshal(raw, &r); err != nil {
		return Document{}, err
	}
	year := s.nextRegistrationYear()
	addr := strings.TrimSpace(r.Address)
	doc := Document{
		Mobile:             strings.TrimSpace(r.Mobile),
		Name:               strings.TrimSpace(r.Name),
		Fname:              strings.TrimSpace(r.Fname),
		Address:            addr,
		AltAddress:         addr,
		Alt:                strings.TrimSpace(r.Alt),
		ID:                 strings.TrimSpace(r.ID),
		OID:                strings.TrimSpace(r.OID),
		Email:              strings.TrimSpace(r.Email),
		YearOfRegistration: year,
		Region:             "pan-india",
	}
	if r.RawID != nil && r.RawID.OID != "" {
		doc.InternalID = r.RawID.OID
		if doc.OID == "" {
			doc.OID = r.RawID.OID
		}
	}
	if r.Region != "" {
		doc.Region = r.Region
	}
	return doc, nil
}

func (s *OpenSearchService) TransformDocument(rawDoc map[string]interface{}) Document {
	// Assign years in strict round-robin order so every 10 records have
	// exactly two docs for each year: 2022, 2023, 2024, 2025, 2026.
	year := s.nextRegistrationYear()

	doc := Document{
		YearOfRegistration: year,
		Region:             "pan-india", // Default region
	}

	// Map fields, dropping _id and circle. All values are trimmed: source
	// data contains padded values (e.g. " 7257098563 ") which would
	// otherwise break exact keyword matching downstream.
	if val, ok := rawDoc["mobile"].(string); ok {
		doc.Mobile = strings.TrimSpace(val)
	}
	if val, ok := rawDoc["name"].(string); ok {
		doc.Name = strings.TrimSpace(val)
	}
	if val, ok := rawDoc["fname"].(string); ok {
		doc.Fname = strings.TrimSpace(val)
	}
	if val, ok := rawDoc["address"].(string); ok {
		doc.Address = strings.TrimSpace(val)
		doc.AltAddress = doc.Address // Copy address to alt_address
	}
	if val, ok := rawDoc["alt"].(string); ok {
		doc.Alt = strings.TrimSpace(val)
	}
	if val, ok := rawDoc["id"].(string); ok {
		doc.ID = strings.TrimSpace(val)
	}
	// Explicitly handle oid - if present in rawDoc, use it, otherwise leave empty
	if val, ok := rawDoc["oid"].(string); ok && val != "" {
		doc.OID = strings.TrimSpace(val)
	}
	if val, ok := rawDoc["email"].(string); ok {
		doc.Email = strings.TrimSpace(val)
	}
	if val, ok := rawDoc["_id"].(map[string]interface{}); ok {
		if oid, ok := val["$oid"].(string); ok && oid != "" {
			doc.InternalID = oid
			if doc.OID == "" {
				doc.OID = oid
			}
		}
	}
	// Allow region to be overridden from rawDoc
	if val, ok := rawDoc["region"].(string); ok && val != "" {
		doc.Region = val
	}

	return doc
}

func (s *OpenSearchService) nextRegistrationYear() int {
	idx := atomic.AddUint64(&s.yearSeq, 1) - 1
	return registrationYearCycle[idx%uint64(len(registrationYearCycle))]
}

func (s *OpenSearchService) SetYearSequenceOffset(offset int) {
	if offset <= 0 {
		return
	}
	atomic.StoreUint64(&s.yearSeq, uint64(offset))
}

func generateDocumentID(doc Document) string {
	h := sha1.New()
	bump := doc.OID
	if bump == "" {
		bump = doc.InternalID
	}
	components := []string{
		bump,
		doc.Mobile,
		doc.Name,
		doc.Fname,
		doc.Address,
		doc.Alt,
		doc.ID,
		doc.Email,
	}

	for idx, part := range components {
		if idx > 0 {
			h.Write([]byte("|"))
		}
		h.Write([]byte(strings.ToLower(part)))
	}

	return hex.EncodeToString(h.Sum(nil))
}

// paddedTermClauses covers source records stored with stray surrounding
// whitespace (e.g. " 7257098563 "). TransformDocument trims new writes;
// these variants keep exact-match behavior working for legacy rows.
func paddedTermClauses(field string, values ...string) []map[string]interface{} {
	seen := make(map[string]bool)
	clauses := make([]map[string]interface{}, 0, len(values)*4)
	add := func(v string) {
		if v == "" || seen[v] {
			return
		}
		seen[v] = true
		clauses = append(clauses, map[string]interface{}{
			"term": map[string]interface{}{field: v},
		})
	}
	for _, value := range values {
		add(value)
		add(" " + value)
		add(value + " ")
		add(" " + value + " ")
	}
	return clauses
}

// buildFieldQuery creates the appropriate query based on field type
// Uses STRICT EXACT matching - NO fuzzy/partial matches for names
// Phone numbers support prefix for typing partial numbers
func buildFieldQuery(field, value string) map[string]interface{} {
	value = strings.TrimSpace(value)
	valueLower := strings.ToLower(value)

	// Phone numbers: exact term for full (>=10 char) numbers; add prefix only for partial typing.
	// Source records are trimmed during ingestion, so legacy padded-whitespace variants are unnecessary.
	if field == "mobile" || field == "alt" {
		if len(valueLower) >= 10 {
			return map[string]interface{}{
				"term": map[string]interface{}{
					field: valueLower,
				},
			}
		}
		return map[string]interface{}{
			"bool": map[string]interface{}{
				"should": []map[string]interface{}{
					{"term": map[string]interface{}{field: valueLower}},
					{"prefix": map[string]interface{}{field: valueLower}},
				},
				"minimum_should_match": 1,
			},
		}
	}

	// ID field - exact term or prefix (trimmed on ingest)
	if field == "id" || field == "oid" {
		return map[string]interface{}{
			"bool": map[string]interface{}{
				"should": []map[string]interface{}{
					{"term": map[string]interface{}{field: valueLower}},
					{"prefix": map[string]interface{}{field: valueLower}},
				},
				"minimum_should_match": 1,
			},
		}
	}

	// Email field - exact term or prefix (trimmed on ingest)
	if field == "email" {
		return map[string]interface{}{
			"bool": map[string]interface{}{
				"should": []map[string]interface{}{
					{"term": map[string]interface{}{field: valueLower}},
					{"prefix": map[string]interface{}{field: valueLower}},
				},
				"minimum_should_match": 1,
			},
		}
	}

	// Name field - exact keyword match with AND token requirement (no fuzziness)
	if field == "name" {
		trimmed := strings.TrimSpace(value)
		if trimmed == "" {
			return nil
		}

		tokens := tokenize(trimmed)
		shouldClauses := make([]map[string]interface{}, 0, 2)
		shouldClauses = append(shouldClauses, map[string]interface{}{
			"term": map[string]interface{}{
				"name.keyword": map[string]interface{}{
					"value":            trimmed,
					"case_insensitive": true,
				},
			},
		})

		if len(tokens) > 0 {
			mustTerms := make([]map[string]interface{}, 0, len(tokens))
			for _, token := range tokens {
				mustTerms = append(mustTerms, map[string]interface{}{
					"term": map[string]interface{}{
						"name.exact": token,
					},
				})
			}
			shouldClauses = append(shouldClauses, map[string]interface{}{
				"bool": map[string]interface{}{
					"must": mustTerms,
				},
			})
		}

		return map[string]interface{}{
			"bool": map[string]interface{}{
				"should":               shouldClauses,
				"minimum_should_match": 1,
			},
		}
	}

	// Father name - exact keyword match with AND token requirement
	if field == "fname" {
		trimmed := strings.TrimSpace(value)
		if trimmed == "" {
			return nil
		}

		tokens := tokenize(trimmed)
		shouldClauses := make([]map[string]interface{}, 0, 2)
		shouldClauses = append(shouldClauses, map[string]interface{}{
			"term": map[string]interface{}{
				"fname.keyword": map[string]interface{}{
					"value":            trimmed,
					"case_insensitive": true,
				},
			},
		})

		if len(tokens) > 0 {
			mustTerms := make([]map[string]interface{}, 0, len(tokens))
			for _, token := range tokens {
				mustTerms = append(mustTerms, map[string]interface{}{
					"term": map[string]interface{}{
						"fname.exact": token,
					},
				})
			}
			shouldClauses = append(shouldClauses, map[string]interface{}{
				"bool": map[string]interface{}{
					"must": mustTerms,
				},
			})
		}

		return map[string]interface{}{
			"bool": map[string]interface{}{
				"should":               shouldClauses,
				"minimum_should_match": 1,
			},
		}
	}

	// Address - keyword or token AND match
	if field == "address" {
		trimmed := strings.TrimSpace(value)
		if trimmed == "" {
			return nil
		}

		tokens := tokenize(trimmed)
		shouldClauses := []map[string]interface{}{
			{
				"term": map[string]interface{}{
					"address.keyword": map[string]interface{}{
						"value":            trimmed,
						"case_insensitive": true,
					},
				},
			},
		}

		if len(tokens) > 0 {
			mustTerms := make([]map[string]interface{}, 0, len(tokens))
			for _, token := range tokens {
				mustTerms = append(mustTerms, map[string]interface{}{
					"term": map[string]interface{}{
						"address.parts": token,
					},
				})
			}
			shouldClauses = append(shouldClauses, map[string]interface{}{
				"bool": map[string]interface{}{
					"must": mustTerms,
				},
			})
		}

		return map[string]interface{}{
			"bool": map[string]interface{}{
				"should":               shouldClauses,
				"minimum_should_match": 1,
			},
		}
	}

	// Default: exact term match
	return map[string]interface{}{
		"term": map[string]interface{}{
			field: map[string]interface{}{
				"value":            valueLower,
				"case_insensitive": true,
			},
		},
	}
}

// parseFieldQuery parses query string like "name:john AND fname:smith" into field-value pairs
func parseFieldQuery(query string, operator string) []map[string]string {
	result := []map[string]string{}

	// Split by AND or OR
	delimiter := " OR "
	if strings.ToUpper(operator) == "AND" {
		delimiter = " AND "
	}

	parts := strings.Split(query, delimiter)

	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}

		// Check if it contains field:value syntax
		if strings.Contains(part, ":") {
			colonIdx := strings.Index(part, ":")
			field := strings.TrimSpace(part[:colonIdx])
			value := strings.TrimSpace(part[colonIdx+1:])

			if field != "" && value != "" {
				result = append(result, map[string]string{field: value})
			}
		}
	}

	return result
}

// addressSearch checks the parsed fields used by the regular search path.
func addressSearch(fields []map[string]string) bool {
	for _, field := range fields {
		if value, ok := field["address"]; ok && strings.TrimSpace(value) != "" {
			return true
		}
	}
	return false
}

// addRegionFilter adds region-based filtering to the query
// - pan-india users: can search ALL data (pan-india + delhi-ncr)
// - delhi-ncr users: can ONLY search delhi-ncr data
func addRegionFilter(query map[string]interface{}, userRegion string) map[string]interface{} {
	if userRegion == "" {
		userRegion = "pan-india" // Default to pan-india if not specified
	}

	// Get or create the bool query
	boolQuery, exists := query["bool"].(map[string]interface{})
	if !exists {
		// If there's no bool query, wrap the existing query in a bool.must
		// Create a copy of the original query to avoid modifying the source
		originalQuery := make(map[string]interface{})
		for k, v := range query {
			originalQuery[k] = v
		}

		// Create new bool query structure
		boolQuery = make(map[string]interface{})
		if len(originalQuery) > 0 {
			boolQuery["must"] = []map[string]interface{}{originalQuery}
		}

		// Replace query with new bool structure
		query = map[string]interface{}{
			"bool": boolQuery,
		}
	}

	// Adding a filter changes the default for a should-only bool from one to zero.
	if _, hasShould := boolQuery["should"]; hasShould && boolQuery["must"] == nil && boolQuery["filter"] == nil && boolQuery["minimum_should_match"] == nil {
		boolQuery["minimum_should_match"] = 1
	}

	if userRegion == "delhi-ncr" {
		// Delhi-NCR users: ONLY see delhi-ncr data (strict filter)
		filters, _ := boolQuery["filter"].([]map[string]interface{})
		filters = append(filters, map[string]interface{}{
			"term": map[string]interface{}{
				"region": "delhi-ncr",
			},
		})
		boolQuery["filter"] = filters
		log.Printf("🔒 Region filter applied: delhi-ncr (strict) - will ONLY show delhi-ncr documents")
	} else {
		// Pan-India users: can see ALL data (both pan-india + delhi-ncr + old data without region)
		filters, _ := boolQuery["filter"].([]map[string]interface{})
		filters = append(filters, map[string]interface{}{
			"bool": map[string]interface{}{
				"should": []map[string]interface{}{
					{"term": map[string]interface{}{"region": "pan-india"}},
					{"term": map[string]interface{}{"region": "delhi-ncr"}},
					{"bool": map[string]interface{}{ // Documents without region field (old data)
						"must_not": map[string]interface{}{
							"exists": map[string]interface{}{
								"field": "region",
							},
						},
					}},
				},
				"minimum_should_match": 1,
			},
		})
		boolQuery["filter"] = filters
		log.Printf("✅ Region filter applied: pan-india (access to all regions)")
	}

	return query
}

func (s *OpenSearchService) Search(parent context.Context, req SearchRequest) (*SearchResponse, error) {
	// Parse query for field:value syntax
	fieldQueries := parseFieldQuery(req.Query, req.AndOr)

	var query map[string]interface{}

	if len(fieldQueries) == 0 {
		// No field:value pairs found, use multi-field search
		var mustOrShould []map[string]interface{}
		operator := "should"
		if strings.ToUpper(req.AndOr) == "AND" {
			operator = "must"
		}

		for _, field := range req.Fields {
			if q := buildFieldQuery(field, req.Query); q != nil {
				mustOrShould = append(mustOrShould, q)
			}
		}

		query = map[string]interface{}{
			"bool": map[string]interface{}{
				operator: mustOrShould,
			},
		}
	} else if len(fieldQueries) == 1 {
		// Single field:value query
		for field, value := range fieldQueries[0] {
			query = buildFieldQuery(field, value)
		}
	} else {
		// Multiple field:value queries with AND/OR
		var mustOrShould []map[string]interface{}
		operator := "should"
		if strings.ToUpper(req.AndOr) == "AND" {
			operator = "must"
		}

		for _, fq := range fieldQueries {
			for field, value := range fq {
				if q := buildFieldQuery(field, value); q != nil {
					mustOrShould = append(mustOrShould, q)
				}
			}
		}

		query = map[string]interface{}{
			"bool": map[string]interface{}{
				operator: mustOrShould,
			},
		}
	}

	// Add region filtering based on user's region
	query = addRegionFilter(query, req.UserRegion)

	queryTimeout, requestTimeout := "5s", 10*time.Second
	if addressSearch(fieldQueries) || (len(fieldQueries) == 0 && slices.Contains(req.Fields, "address")) {
		queryTimeout, requestTimeout = "18s", 20*time.Second
	}

	// Limit results to 50 per page for better performance
	size := req.Size
	if size <= 0 || size > 100 {
		size = 50 // Default to 50 results
	}

	// Pagination offset
	from := req.From
	if from < 0 {
		from = 0
	}

	searchBody := map[string]interface{}{
		"query":   query,
		"size":    size,
		"from":    from, // Pagination offset
		"_source": true,
		"timeout": queryTimeout,
		"sort": []map[string]interface{}{
			{
				"_score": map[string]string{
					"order": "desc",
				},
			},
		},
	}

	bodyJSON, _ := json.Marshal(searchBody)

	// Log the query for debugging performance issues
	log.Printf("Search query: %s", string(bodyJSON))

	// Create context with timeout
	ctx, cancel := context.WithTimeout(parent, requestTimeout)
	defer cancel()

	startTime := time.Now()
	resp, err := s.api.Search(
		ctx,
		&opensearchapi.SearchReq{
			Indices: s.cfg.OpenSearchIndices, // Search across all configured indices
			Body:    bytes.NewReader(bodyJSON),
			Params: opensearchapi.SearchParams{
				RequestCache: opensearchapi.ToPointer(true), // Enable request cache
			},
		},
	)
	queryDuration := time.Since(startTime)

	if err != nil {
		log.Printf("Search failed after %v: %v", queryDuration, err)
		return nil, fmt.Errorf("error searching: %v", err)
	}

	if (resp.Timeout || resp.Shards.Failed > 0) && len(resp.Hits.Hits) == 0 {
		return nil, fmt.Errorf("search ended before matches were confirmed")
	}
	log.Printf("Search completed in %v (OpenSearch took: %dms, total hits: %d)",
		queryDuration, resp.Took, resp.Hits.Total.Value)

	// Map the SDK response into our SearchResponse struct
	result := &SearchResponse{
		Took:    resp.Took,
		Partial: resp.Timeout || resp.Shards.Failed > 0,
	}

	result.Hits.Total.Value = resp.Hits.Total.Value
	for _, hit := range resp.Hits.Hits {
		var doc Document
		if err := json.Unmarshal(hit.Source, &doc); err != nil {
			return nil, fmt.Errorf("error decoding search hit: %v", err)
		}
		result.Hits.Hits = append(result.Hits.Hits, struct {
			Source Document `json:"_source"`
			Score  float64  `json:"_score"`
		}{
			Source: doc,
			Score:  float64(hit.Score),
		})
	}

	return result, nil
}

func (s *OpenSearchService) FinalizeIndex() error {
	// Re-enable refresh and apply configured replica count.
	settings := fmt.Sprintf(`{
		"settings": {
			"number_of_replicas": %d,
			"refresh_interval": "1s"
		}
	}`, s.cfg.OpenSearchReplicas)

	resp, err := s.api.Indices.Settings.Put(
		context.Background(),
		opensearchapi.SettingsPutReq{
			Indices: []string{s.cfg.OpenSearchIndex},
			Body:    strings.NewReader(settings),
		},
	)
	if err != nil {
		return fmt.Errorf("error finalizing index: %v", err)
	}

	log.Printf("Index finalized with replicas and refresh enabled: acknowledged=%t", resp.Acknowledged)
	return nil
}

func tokenize(value string) []string {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return nil
	}

	lower := strings.ToLower(trimmed)
	split := strings.FieldsFunc(lower, func(r rune) bool {
		return !(r >= 'a' && r <= 'z') && !(r >= '0' && r <= '9')
	})

	if len(split) == 0 {
		return nil
	}

	normalized := make([]string, 0, len(split))
	for _, token := range split {
		if token == "" {
			continue
		}
		normalized = append(normalized, token)
	}
	return normalized
}

// isValidMasterID checks if a Master ID is valid (not masked with 'x' characters)
// Valid: "402371432105", "6802357444f7c329baa9993"
// Invalid: "xxxxxxxx2105", "xxxx1234", "xxx"
func isValidMasterID(masterID string) bool {
	if masterID == "" {
		return false
	}

	// Count the number of 'x' characters (case-insensitive)
	xCount := 0
	totalChars := len(masterID)

	for _, ch := range strings.ToLower(masterID) {
		if ch == 'x' {
			xCount++
		}
	}

	// If more than 30% of the ID is 'x' characters, consider it masked/invalid
	// This handles cases like "xxxxxxxx2105" (8 out of 12 chars = 66%)
	if totalChars > 0 && float64(xCount)/float64(totalChars) > 0.3 {
		return false
	}

	// Additional check: if ID starts with multiple 'x' characters, it's likely masked
	if totalChars >= 4 && strings.HasPrefix(strings.ToLower(masterID), "xxxx") {
		return false
	}

	// Must have at least some alphanumeric content
	if totalChars < 8 {
		return false
	}

	return true
}

// Helper function to convert opensearchapi response to our SearchResponse
func (s *OpenSearchService) convertToSearchResponse(resp *opensearchapi.SearchResp) (*SearchResponse, error) {
	result := &SearchResponse{
		Took: resp.Took,
	}

	result.Hits.Total.Value = resp.Hits.Total.Value
	for _, hit := range resp.Hits.Hits {
		var doc Document
		if err := json.Unmarshal(hit.Source, &doc); err != nil {
			return nil, fmt.Errorf("error decoding search hit: %v", err)
		}
		result.Hits.Hits = append(result.Hits.Hits, struct {
			Source Document `json:"_source"`
			Score  float64  `json:"_score"`
		}{
			Source: doc,
			Score:  float64(hit.Score),
		})
	}

	return result, nil
}

// RefineSearch performs a refined search by combining base query with additional filters
// This allows users to progressively narrow down search results without consuming search limits
func (s *OpenSearchService) RefineSearch(parent context.Context, req RefineRequest) (*SearchResponse, error) {
	// Validate base query
	if req.BaseQuery == "" {
		return nil, errors.New("base query cannot be empty")
	}

	// Default operators
	if req.BaseOperator == "" {
		req.BaseOperator = "AND"
	}
	if req.RefinementOperator == "" {
		req.RefinementOperator = "AND"
	}

	// Default pagination
	size := req.Size
	if size <= 0 || size > 100 {
		size = 50
	}
	from := req.From
	if from < 0 {
		from = 0
	}

	// Parse base query
	baseFieldQueries := parseFieldQuery(req.BaseQuery, req.BaseOperator)

	var baseQuery map[string]interface{}

	// Build base query using the same logic as Search
	if len(baseFieldQueries) == 0 {
		// No field:value pairs found, use multi-field search
		fields := []string{"name", "fname", "address", "mobile", "alt", "id", "oid", "email"}
		var mustOrShould []map[string]interface{}
		operator := "should"
		if strings.ToUpper(req.BaseOperator) == "AND" {
			operator = "must"
		}

		for _, field := range fields {
			if q := buildFieldQuery(field, req.BaseQuery); q != nil {
				mustOrShould = append(mustOrShould, q)
			}
		}

		baseQuery = map[string]interface{}{
			"bool": map[string]interface{}{
				operator: mustOrShould,
			},
		}
	} else if len(baseFieldQueries) == 1 {
		// Single field:value query
		for field, value := range baseFieldQueries[0] {
			baseQuery = buildFieldQuery(field, value)
		}
	} else {
		// Multiple field:value queries with AND/OR
		var mustOrShould []map[string]interface{}
		operator := "should"
		if strings.ToUpper(req.BaseOperator) == "AND" {
			operator = "must"
		}

		for _, fq := range baseFieldQueries {
			for field, value := range fq {
				if q := buildFieldQuery(field, value); q != nil {
					mustOrShould = append(mustOrShould, q)
				}
			}
		}

		baseQuery = map[string]interface{}{
			"bool": map[string]interface{}{
				operator: mustOrShould,
			},
		}
	}

	// Build refinement queries
	var refinementQueries []map[string]interface{}
	for _, refinement := range req.Refinements {
		if refinement.Field == "" || refinement.Value == "" {
			continue
		}
		if q := buildFieldQuery(refinement.Field, refinement.Value); q != nil {
			refinementQueries = append(refinementQueries, q)
		}
	}

	// Combine base query with refinements
	var finalQuery map[string]interface{}

	if len(refinementQueries) == 0 {
		// No refinements, just use base query
		finalQuery = baseQuery
	} else {
		// Combine base query with refinements
		mustClauses := []map[string]interface{}{baseQuery}

		if len(refinementQueries) == 1 {
			mustClauses = append(mustClauses, refinementQueries[0])
		} else {
			// Multiple refinements - combine with specified operator
			refinementOperator := "must"
			if strings.ToUpper(req.RefinementOperator) == "OR" {
				refinementOperator = "should"
			}

			refinementBool := map[string]interface{}{
				"bool": map[string]interface{}{
					refinementOperator: refinementQueries,
				},
			}
			mustClauses = append(mustClauses, refinementBool)
		}

		finalQuery = map[string]interface{}{
			"bool": map[string]interface{}{
				"must": mustClauses,
			},
		}
	}

	// Add region filtering
	finalQuery = addRegionFilter(finalQuery, req.UserRegion)

	queryTimeout, requestTimeout := "5s", 10*time.Second
	if addressSearch(baseFieldQueries) || len(baseFieldQueries) == 0 {
		queryTimeout, requestTimeout = "18s", 20*time.Second
	}
	for _, refinement := range req.Refinements {
		if refinement.Field == "address" && strings.TrimSpace(refinement.Value) != "" {
			queryTimeout, requestTimeout = "18s", 20*time.Second
			break
		}
	}

	// Build search body
	searchBody := map[string]interface{}{
		"query":   finalQuery,
		"size":    size,
		"from":    from,
		"_source": true,
		"timeout": queryTimeout,
		"sort": []map[string]interface{}{
			{
				"_score": map[string]string{
					"order": "desc",
				},
			},
		},
	}

	bodyJSON, _ := json.Marshal(searchBody)
	log.Printf("Refine search query: %s", string(bodyJSON))

	// Execute search
	ctx, cancel := context.WithTimeout(parent, requestTimeout)
	defer cancel()

	startTime := time.Now()
	resp, err := s.api.Search(
		ctx,
		&opensearchapi.SearchReq{
			Indices: s.cfg.OpenSearchIndices,
			Body:    bytes.NewReader(bodyJSON),
			Params: opensearchapi.SearchParams{
				RequestCache: opensearchapi.ToPointer(true),
			},
		},
	)
	queryDuration := time.Since(startTime)

	if err != nil {
		log.Printf("Refine search failed after %v: %v", queryDuration, err)
		return nil, fmt.Errorf("error refining search: %v", err)
	}

	if resp.Timeout || resp.Shards.Failed > 0 {
		return nil, fmt.Errorf("refinement did not finish")
	}
	log.Printf("Refine search completed in %v (OpenSearch took: %dms, total hits: %d)",
		queryDuration, resp.Took, resp.Hits.Total.Value)

	return s.convertToSearchResponse(resp)
}
