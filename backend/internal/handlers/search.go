package handlers

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"notorious-backend/internal/models"
	"notorious-backend/internal/repository"
	"notorious-backend/internal/services"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

var mobileRegex = regexp.MustCompile(`^(?:\d{10,}|\+91[ -]?[6-9]\d{9}|91[ -][6-9]\d{9})$`)

// isMobileNumber checks if the query string looks like a mobile number
func isMobileNumber(query string) bool {
	return mobileRegex.MatchString(query)
}

// extractMobileNumber extracts mobile number from various query formats
// Handles: "9876543210", "mobile:9876543210", "alt:9876543210"
// Returns (mobileNumber, isMobileSearch)
func extractMobileNumber(query string) (string, bool) {
	query = strings.TrimSpace(query)

	// Case 1: Direct mobile number (e.g., "9876543210")
	if isMobileNumber(query) {
		return query, true
	}

	// Case 2: Field syntax with mobile or alt (e.g., "mobile:9876543210" or "alt:9876543210")
	if colonIdx := strings.IndexRune(query, ':'); colonIdx != -1 {
		field := strings.TrimSpace(query[:colonIdx])
		value := strings.TrimSpace(query[colonIdx+1:])

		// Check if it's a mobile or alt field with a valid mobile number
		if (strings.ToLower(field) == "mobile" || strings.ToLower(field) == "alt") && isMobileNumber(value) {
			return value, true
		}
	}

	return "", false
}

// findChar and toLower replaced by strings.IndexRune and strings.ToLower (stdlib).

type SearchHandler struct {
	openSearchService *services.OpenSearchService
	mobileSessions    *services.MobileSessions
	metrics           *repository.SearchMetrics
	userRepo          *repository.UserRepository
	searchHistoryRepo *repository.SearchHistoryRepository
	notificationSvc   *services.NotificationService
	istLocation       *time.Location
}

func NewSearchHandler(
	openSearchService *services.OpenSearchService,
	userRepo *repository.UserRepository,
	searchHistoryRepo *repository.SearchHistoryRepository,
	notificationSvc *services.NotificationService,
) *SearchHandler {
	ist, _ := time.LoadLocation("Asia/Kolkata")
	return &SearchHandler{
		openSearchService: openSearchService,
		mobileSessions:    services.NewMobileSessions(openSearchService),
		userRepo:          userRepo,
		searchHistoryRepo: searchHistoryRepo,
		notificationSvc:   notificationSvc,
		istLocation:       ist,
	}
}

var SearchMetricsVersion = "unknown"

var searchFieldPattern = regexp.MustCompile(`(?:^| AND | OR )(mobile|alt|id|oid|name|fname|address|email):`)

func (h *SearchHandler) SetSearchMetrics(metrics *repository.SearchMetrics) {
	h.metrics = metrics
}

func searchFields(query string) []string {
	allowed := map[string]bool{"mobile": true, "alt": true, "id": true, "oid": true, "name": true, "fname": true, "address": true, "email": true}
	found := map[string]bool{}
	for _, match := range searchFieldPattern.FindAllStringSubmatch(query, -1) {
		if allowed[match[1]] {
			found[match[1]] = true
		}
	}
	fields := make([]string, 0, len(found))
	for field := range found {
		fields = append(fields, field)
	}
	sort.Strings(fields)
	return fields
}

func (h *SearchHandler) Search(c *gin.Context) {
	started := time.Now()
	attemptID := uuid.New()
	var metricUserID *uuid.UUID
	var req services.SearchRequest
	var response *services.SearchResponse
	var session *services.MobileSession
	var searchErr error
	var first *services.MobilePage
	defer func() {
		if h.metrics == nil {
			return
		}
		fields := searchFields(req.Query)
		kind := "regular"
		if _, ok := extractMobileNumber(req.Query); ok {
			kind = "linked_phone"
		}
		if req.From > 0 {
			kind = "pagination"
		}
		event := repository.SearchMetric{ID: attemptID, UserID: metricUserID, Started: started, Type: kind, Kind: "search", Fields: fields, Version: SearchMetricsVersion, Status: c.Writer.Status(), FirstMS: time.Since(started).Milliseconds(), Query: &req.Query}
		switch {
		case c.Request.Context().Err() != nil:
			event.Outcome = "canceled"
			event.Failure = "client_canceled"
		case searchErr != nil:
			event.Outcome = "failed"
			event.Failure = "search_error"
			switch {
			case errors.Is(searchErr, context.DeadlineExceeded), strings.Contains(searchErr.Error(), "context deadline exceeded"), strings.Contains(searchErr.Error(), "time_exceeded_exception"):
				event.Outcome, event.Failure = "timeout", "search_timeout"
			case strings.Contains(searchErr.Error(), "account limit"):
				event.Failure = "account_session_limit"
			case strings.Contains(searchErr.Error(), "global limit"):
				event.Failure = "global_session_limit"
			}
		case event.Status == 429:
			event.Outcome = "rejected"
			event.Failure = "rate_or_quota"
		case event.Status >= 400:
			event.Outcome = "failed"
			event.Failure = "request_error"
		case response != nil && response.Partial:
			event.Outcome = "partial"
			event.Partial = true
		case response != nil:
			event.Outcome = "complete"
		default:
			event.Outcome = "failed"
			event.Failure = "request_error"
		}
		if response != nil {
			count := response.Hits.Total.Value
			event.Count = &count
			if session == nil {
				took := response.Took
				event.EngineMS = &took
				elapsed := event.FirstMS
				event.CompletionMS = &elapsed
			}
		}
		h.metrics.Record(event)
		if session != nil && first != nil && event.Status == 200 {
			go func() {
				state, total, elapsed, engine, reason := session.MetricsFinal()
				event.Count = &total
				event.CompletionMS = &elapsed
				event.EngineMS = &engine
				event.Outcome = state
				event.Partial = state != "complete"
				if event.Partial {
					event.Failure = reason
					if event.Failure == "" {
						event.Failure = "incomplete"
					}
				}
				h.metrics.Record(event)
			}()
		}
	}()
	userID, exists := c.Get("user_id")
	if !exists {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "authentication required"})
		return
	}
	uid := userID.(uuid.UUID)
	metricUserID = &uid

	user, err := h.userRepo.GetByID(c.Request.Context(), uid)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to check user limits"})
		return
	}

	if !user.IsActive {
		c.JSON(http.StatusForbidden, gin.H{"error": "account is inactive"})
		return
	}

	if c.Request.Method == "POST" {
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
	} else {
		req.Query = c.Query("q")
		if req.Query == "" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "query parameter 'q' is required"})
			return
		}

		if sizeStr := c.Query("size"); sizeStr != "" {
			var size int
			if _, err := fmt.Sscanf(sizeStr, "%d", &size); err == nil {
				req.Size = size
			}
		}

		if from := c.Query("from"); from != "" {
			fmt.Sscanf(from, "%d", &req.From)
		}

		if operator := c.Query("operator"); operator != "" {
			req.AndOr = operator
		}

		if fields := c.Query("fields"); fields != "" {
			req.Fields = []string{}
			for _, field := range c.QueryArray("fields[]") {
				if field != "" {
					req.Fields = append(req.Fields, field)
				}
			}
			if len(req.Fields) == 0 {
				for _, field := range splitAndTrim(fields, ",") {
					if field != "" {
						req.Fields = append(req.Fields, field)
					}
				}
			}
		}
	}

	if req.Size == 0 {
		req.Size = 50
	}
	if req.AndOr == "" {
		req.AndOr = "OR"
	}
	if len(req.Fields) == 0 {
		req.Fields = []string{"name", "fname", "address", "mobile", "alt", "id", "oid", "email"}
	}

	// Set user's region for filtering
	req.UserRegion = user.Region
	log.Printf("🔐 User %s searching with region: %s", user.Email, user.Region)

	// Read-only limit check for the current IST day. The counter is only
	// incremented later, and only for searches that count (results found and not
	// a repeat), so zero-result and duplicate searches stay free.
	usedToday := user.EffectiveSearchesUsedToday(time.Now(), h.istLocation)
	if usedToday >= user.DailySearchLimit {
		c.JSON(http.StatusTooManyRequests, gin.H{
			"error":               "daily search limit exceeded",
			"searches_used_today": usedToday,
			"daily_search_limit":  user.DailySearchLimit,
			"searches_remaining":  0,
			"notify_opt_in":       user.QuotaResetOptIn(),
		})
		return
	}
	user.SearchesUsedToday = usedToday

	// Check if this is a mobile number search
	// Supports both raw numbers (9876543210) and field syntax (mobile:9876543210)
	mobileNumber, isMobileSearch := extractMobileNumber(req.Query)

	// Linked/progressive mobile search is currently disabled; using legacy 4db979ac mobile logic.
	// Keep the linked-search code below commented out so it can be re-enabled in the future.
	if isMobileSearch {
		log.Printf("Using legacy mobile search (4db979ac logic) for number: %s (original query: %s)", mobileNumber, req.Query)
		response, searchErr = h.openSearchService.LegacyComprehensiveMobileSearch(c.Request.Context(), mobileNumber, req.Size, user.Region)
		if searchErr != nil {
			log.Printf("Legacy mobile search failed: %v", searchErr)
			c.JSON(http.StatusServiceUnavailable, gin.H{"code": "SEARCH_UNAVAILABLE", "error": "Search is temporarily unavailable."})
			return
		}
	} else {
		// Use regular search for non-mobile queries
		log.Printf("Using regular search for query: %s", req.Query)
		response, searchErr = h.openSearchService.Search(c.Request.Context(), req)
		if searchErr != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": searchErr.Error()})
			return
		}
	}

	/* DISABLED FOR NOW — linked/progressive mobile search preserved for future use:
	publishSession := false
	if isMobileSearch && req.Progressive && req.From == 0 {
		session, searchErr = h.mobileSessions.Begin(uid.String(), user.Region, mobileNumber)
		if searchErr != nil {
			reason := "linked_search_start_failed"
			if strings.Contains(searchErr.Error(), "account limit") {
				reason = "account_session_limit"
			} else if strings.Contains(searchErr.Error(), "global limit") {
				reason = "global_session_limit"
			}
			log.Printf("Linked search rejected attempt_id=%s account_id=%s reason=%s", attemptID, uid, reason)
		}
		if searchErr == nil {
			defer func() {
				if !publishSession {
					h.mobileSessions.Discard(session)
				}
			}()
			searchErr = session.WaitFirst(c.Request.Context())
			if searchErr == nil {
				page, err := session.Page(0, req.Size)
				searchErr = err
				if err == nil && (page.Total > 0 || page.State == "complete") {
					first = &page
					response = &services.SearchResponse{Took: page.Took, Partial: page.Partial}
					response.Hits.Total.Value = page.Total
					for _, row := range page.Results {
						response.Hits.Hits = append(response.Hits.Hits, services.DocumentHit{Source: row.Document})
					}

				} else if err == nil {
					searchErr = errors.New("initial lookup incomplete")
				}
			}
		}
		if searchErr != nil {
			log.Printf("Progressive mobile search interrupted before first results: %v", searchErr)
			c.JSON(http.StatusServiceUnavailable, gin.H{"code": "SEARCH_UNAVAILABLE"})
			return
		}
	} else if isMobileSearch {
		// Use comprehensive mobile search for better results
		log.Printf("Using comprehensive mobile search for number: %s (original query: %s)", mobileNumber, req.Query)
		response, searchErr = h.openSearchService.ComprehensiveMobileSearch(c.Request.Context(), mobileNumber, req.From, req.Size, user.Region)
		if searchErr != nil {
			log.Printf("Mobile search failed: %v", searchErr)
			c.JSON(http.StatusServiceUnavailable, gin.H{"code": "SEARCH_UNAVAILABLE", "error": "Search is temporarily unavailable."})
			return
		}
	} else {
		// Use regular search for non-mobile queries
		log.Printf("Using regular search for query: %s", req.Query)
		response, searchErr = h.openSearchService.Search(c.Request.Context(), req)
		if searchErr != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": searchErr.Error()})
			return
		}
	}
	*/

	totalResults := response.Hits.Total.Value

	// A search is a duplicate when it repeats the query the user searched last.
	isDuplicate := user.LastSearchQuery == req.Query

	if totalResults > 0 && !isDuplicate {
		// Counted search: atomically roll the day over if needed, re-check the
		// limit and increment the counter while recording the query. No row is
		// returned when a concurrent request consumed the last slot.
		used, limit, err := h.userRepo.ConsumeSearchCredit(c.Request.Context(), uid, req.Query)
		if errors.Is(err, repository.ErrSearchLimitExceeded) {
			c.JSON(http.StatusTooManyRequests, gin.H{
				"error":               "daily search limit exceeded",
				"searches_used_today": user.SearchesUsedToday,
				"daily_search_limit":  user.DailySearchLimit,
				"searches_remaining":  0,
				"notify_opt_in":       user.QuotaResetOptIn(),
			})
			return
		}
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to check user limits"})
			return
		}
		user.SearchesUsedToday = used
		user.DailySearchLimit = limit

		topResults := make([]map[string]interface{}, 0)
		topLimit := 25
		if len(response.Hits.Hits) < topLimit {
			topLimit = len(response.Hits.Hits)
		}

		for i := 0; i < topLimit; i++ {
			hit := response.Hits.Hits[i]
			topResults = append(topResults, map[string]interface{}{
				"oid":                  hit.Source.OID,
				"name":                 hit.Source.Name,
				"fname":                hit.Source.Fname,
				"mobile":               hit.Source.Mobile,
				"alt":                  hit.Source.Alt,
				"email":                hit.Source.Email,
				"address":              hit.Source.Address,
				"alt_address":          hit.Source.AltAddress,
				"year_of_registration": hit.Source.YearOfRegistration,
			})
		}

		history := &models.SearchHistory{
			UserID:       user.ID,
			Query:        req.Query,
			TotalResults: totalResults,
			TopResults:   topResults,
		}
		// Write search history asynchronously — audit record doesn't need to block response.
		// Uses context.Background() because c.Request.Context() is cancelled when response is sent.
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			if err := h.searchHistoryRepo.Create(ctx, history); err != nil {
				log.Printf("failed to save search history for user %s: %v", history.UserID, err)
				return
			}
			if session != nil && first.Partial {
				total := session.FinalTotal()
				if total > history.TotalResults {
					updateCtx, done := context.WithTimeout(context.Background(), 5*time.Second)
					defer done()
					if err := h.searchHistoryRepo.SetTotal(updateCtx, history.ID, total); err != nil {
						log.Printf("Updating linked search history: %v", err)
					}
				}
			}
		}()

		// Near-limit warning (in-app + OS push, deduped per IST day). Async
		// with its own budget so it never delays the search response.
		if h.notificationSvc != nil {
			go func(userID uuid.UUID, used, limit int) {
				ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
				defer cancel()
				if err := h.notificationSvc.NotifyQuotaWarning(ctx, userID, used, limit); err != nil {
					log.Printf("quota warning notification failed for user %s: %v", userID, err)
				}
			}(user.ID, user.SearchesUsedToday, user.DailySearchLimit)
		}
	} else {
		// Zero-result or duplicate search: free of charge, so only record the
		// query (keeping repeat detection working) without touching the counter.
		if err := h.userRepo.UpdateLastSearchQuery(c.Request.Context(), uid, req.Query); err != nil {
			log.Printf("failed to record last search query for user %s: %v", uid, err)
		}
	}

	results := make([]map[string]interface{}, 0, len(response.Hits.Hits))
	for _, hit := range response.Hits.Hits {
		results = append(results, map[string]interface{}{
			"mobile":               hit.Source.Mobile,
			"name":                 hit.Source.Name,
			"fname":                hit.Source.Fname,
			"address":              hit.Source.Address,
			"alt_address":          hit.Source.AltAddress,
			"alt":                  hit.Source.Alt,
			"id":                   hit.Source.ID,
			"oid":                  hit.Source.OID,
			"email":                hit.Source.Email,
			"year_of_registration": hit.Source.YearOfRegistration,
		})
	}

	payload := gin.H{
		"partial":             response.Partial,
		"total":               totalResults,
		"results":             results,
		"took_ms":             response.Took,
		"searches_used_today": user.SearchesUsedToday,
		"daily_search_limit":  user.DailySearchLimit,
		"searches_remaining":  user.DailySearchLimit - user.SearchesUsedToday,
		"is_duplicate":        isDuplicate && totalResults > 0,
	}
	if first != nil {
		// publishSession = true // re-enable alongside progressive mobile search above
		payload["search_id"], payload["stage"], payload["state"], payload["counts"] = first.SearchID, first.Stage, first.State, first.Counts
		for i, row := range first.Results {
			results[i]["relation_level"] = row.Level
		}
	}
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusOK, payload)
}

func (h *SearchHandler) MobilePage(c *gin.Context) {
	uid := c.MustGet("user_id").(uuid.UUID)
	user, err := h.userRepo.GetByID(c.Request.Context(), uid)
	if err != nil {
		c.Status(http.StatusServiceUnavailable)
		return
	}
	if !user.IsActive {
		c.Status(http.StatusForbidden)
		return
	}
	job := h.mobileSessions.Lookup(c.Param("session"), uid.String(), user.Region)
	if job == nil {
		c.Status(http.StatusNotFound)
		return
	}
	if c.Request.Method == http.MethodDelete {
		reason := c.Query("reason")
		if reason != "reset" && reason != "replaced" {
			reason = "user_discarded"
		}
		h.mobileSessions.DiscardWithReason(job, reason)
		c.Status(http.StatusNoContent)
		return
	}
	from, err1 := strconv.Atoi(c.DefaultQuery("from", "0"))
	size, err2 := strconv.Atoi(c.DefaultQuery("size", "100"))
	if err1 != nil || err2 != nil || from < 0 || size < 1 || size > 100 {
		c.Status(http.StatusBadRequest)
		return
	}
	if c.Request.Method == http.MethodPost {
		job.Continue()
	}
	page, err := job.Page(from, size)
	if err != nil {
		c.Status(http.StatusGone)
		return
	}
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusOK, page)
}

// RefineSearch allows users to filter existing search results without consuming search credits
func (h *SearchHandler) RefineSearch(c *gin.Context) {
	started := time.Now()
	attemptID := uuid.New()
	var metricUserID *uuid.UUID
	var req services.RefineRequest
	var response *services.SearchResponse
	var searchErr error
	defer func() {
		if h.metrics == nil {
			return
		}
		fields := searchFields(req.BaseQuery)
		for _, refinement := range req.Refinements {
			if refinement.Value != "" {
				for _, field := range []string{"mobile", "alt", "id", "oid", "name", "fname", "address", "email"} {
					if refinement.Field == field && !slices.Contains(fields, field) {
						fields = append(fields, field)
					}
				}
			}
		}
		sort.Strings(fields)
		parts := []string{req.BaseQuery}
		for _, refinement := range req.Refinements {
			if refinement.Field != "" && refinement.Value != "" {
				parts = append(parts, refinement.Field+":"+refinement.Value)
			}
		}
		query := strings.Join(parts, " "+req.RefinementOperator+" ")
		event := repository.SearchMetric{ID: attemptID, UserID: metricUserID, Started: started, Type: "regular", Kind: "refine", Fields: fields, Version: SearchMetricsVersion, Status: c.Writer.Status(), FirstMS: time.Since(started).Milliseconds(), Query: &query}
		switch {
		case c.Request.Context().Err() != nil:
			event.Outcome = "canceled"
			event.Failure = "client_canceled"
		case searchErr != nil:
			event.Outcome = "failed"
			event.Failure = "search_error"
			if strings.Contains(searchErr.Error(), "context deadline exceeded") || strings.Contains(searchErr.Error(), "time_exceeded_exception") {
				event.Outcome = "timeout"
				event.Failure = "search_timeout"
			}
		case event.Status >= 400:
			event.Outcome = "failed"
			event.Failure = "request_error"
		case response != nil && response.Partial:
			event.Outcome = "partial"
			event.Partial = true
		case response != nil:
			event.Outcome = "complete"
		default:
			event.Outcome = "failed"
			event.Failure = "request_error"
		}
		if response != nil {
			count, took, elapsed := response.Hits.Total.Value, response.Took, event.FirstMS
			event.Count = &count
			event.EngineMS = &took
			event.CompletionMS = &elapsed
		}
		h.metrics.Record(event)
	}()

	userID, exists := c.Get("user_id")
	if !exists {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "authentication required"})
		return
	}
	uid := userID.(uuid.UUID)
	metricUserID = &uid

	// Get user info for region filtering
	user, err := h.userRepo.GetByID(c.Request.Context(), uid)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to get user info"})
		return
	}

	if !user.IsActive {
		c.JSON(http.StatusForbidden, gin.H{"error": "account is inactive"})
		return
	}

	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	// Validate request
	if req.BaseQuery == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "base_query is required"})
		return
	}

	// Set user's region for filtering
	req.UserRegion = user.Region

	// Set defaults
	if req.Size == 0 {
		req.Size = 50
	}
	if req.BaseOperator == "" {
		req.BaseOperator = "OR"
	}
	if req.RefinementOperator == "" {
		req.RefinementOperator = "AND"
	}

	log.Printf("🔍 User %s refining search: base=%s, refinements=%d", user.Email, req.BaseQuery, len(req.Refinements))

	// Execute refined search
	response, searchErr = h.openSearchService.RefineSearch(c.Request.Context(), req)
	if searchErr != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": searchErr.Error()})
		return
	}

	totalResults := response.Hits.Total.Value

	// Save refinement to search history (marked as refinement, doesn't increment search count)
	if totalResults > 0 {
		topResults := make([]map[string]interface{}, 0)
		limit := 25
		if len(response.Hits.Hits) < limit {
			limit = len(response.Hits.Hits)
		}

		for i := 0; i < limit; i++ {
			hit := response.Hits.Hits[i]
			topResults = append(topResults, map[string]interface{}{
				"oid":                  hit.Source.OID,
				"name":                 hit.Source.Name,
				"fname":                hit.Source.Fname,
				"mobile":               hit.Source.Mobile,
				"alt":                  hit.Source.Alt,
				"email":                hit.Source.Email,
				"address":              hit.Source.Address,
				"alt_address":          hit.Source.AltAddress,
				"year_of_registration": hit.Source.YearOfRegistration,
			})
		}

		// Build refinement query string for history
		refinementQueryParts := []string{req.BaseQuery}
		for _, r := range req.Refinements {
			refinementQueryParts = append(refinementQueryParts, fmt.Sprintf("%s:%s", r.Field, r.Value))
		}
		refinementQuery := strings.Join(refinementQueryParts, " AND ")

		history := &models.SearchHistory{
			UserID:       user.ID,
			Query:        refinementQuery,
			TotalResults: totalResults,
			TopResults:   topResults,
			IsRefinement: true,
			// Note: BaseSearchID could be set if we track the original search ID
		}
		h.searchHistoryRepo.Create(c.Request.Context(), history)
	}

	// Format results
	results := make([]map[string]interface{}, 0, len(response.Hits.Hits))
	for _, hit := range response.Hits.Hits {
		results = append(results, map[string]interface{}{
			"mobile":               hit.Source.Mobile,
			"name":                 hit.Source.Name,
			"fname":                hit.Source.Fname,
			"address":              hit.Source.Address,
			"alt_address":          hit.Source.AltAddress,
			"alt":                  hit.Source.Alt,
			"id":                   hit.Source.ID,
			"oid":                  hit.Source.OID,
			"email":                hit.Source.Email,
			"year_of_registration": hit.Source.YearOfRegistration,
		})
	}

	c.JSON(http.StatusOK, gin.H{
		"total":               totalResults,
		"results":             results,
		"took_ms":             response.Took,
		"searches_used_today": user.SearchesUsedToday, // Unchanged - refinement doesn't count
		"daily_search_limit":  user.DailySearchLimit,
		"searches_remaining":  user.DailySearchLimit - user.SearchesUsedToday,
		"is_refinement":       true,
	})
}

func splitAndTrim(s, sep string) []string {
	parts := []string{}
	for _, p := range strings.Split(s, sep) {
		trimmed := strings.TrimSpace(p)
		if trimmed != "" {
			parts = append(parts, trimmed)
		}
	}
	return parts
}

func (h *SearchHandler) Suggest(c *gin.Context) {
	// SECURITY: Require authentication and check limits (same as Search)
	userID, exists := c.Get("user_id")
	if !exists {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "authentication required"})
		return
	}
	uid := userID.(uuid.UUID)

	user, err := h.userRepo.GetByID(c.Request.Context(), uid)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to check user limits"})
		return
	}

	if !user.IsActive {
		c.JSON(http.StatusForbidden, gin.H{"error": "account is inactive"})
		return
	}

	// Read-only: suggestions must never reset or consume quota. Compare the
	// IST-day-effective usage instead of the raw stored counter.
	if user.EffectiveSearchesUsedToday(time.Now(), h.istLocation) >= user.DailySearchLimit {
		c.JSON(http.StatusTooManyRequests, gin.H{"error": "daily search limit exceeded"})
		return
	}

	query := c.Query("q")
	if query == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "query parameter 'q' is required"})
		return
	}

	req := services.SearchRequest{
		Query:      query,
		Fields:     []string{"name", "fname", "address", "mobile", "alt", "id"},
		AndOr:      "OR",
		Size:       5,
		UserRegion: user.Region, // SECURITY: Respect user's region
	}

	response, err := h.openSearchService.Search(c.Request.Context(), req)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	// Transform OpenSearch response to frontend-friendly format
	results := make([]map[string]interface{}, 0, len(response.Hits.Hits))
	for _, hit := range response.Hits.Hits {
		results = append(results, map[string]interface{}{
			"mobile":               hit.Source.Mobile,
			"name":                 hit.Source.Name,
			"fname":                hit.Source.Fname,
			"address":              hit.Source.Address,
			"alt_address":          hit.Source.AltAddress,
			"alt":                  hit.Source.Alt,
			"id":                   hit.Source.ID,
			"oid":                  hit.Source.OID,
			"email":                hit.Source.Email,
			"year_of_registration": hit.Source.YearOfRegistration,
		})
	}

	c.JSON(http.StatusOK, gin.H{
		"total":   response.Hits.Total.Value,
		"results": results,
		"took_ms": response.Took,
	})
}

// ExportEODReport generates a CSV file with all searches from today for the logged-in user (midnight to now IST)
func (h *SearchHandler) ExportEODReport(c *gin.Context) {
	userID, exists := c.Get("user_id")
	if !exists {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "authentication required"})
		return
	}
	uid := userID.(uuid.UUID)

	// Calculate today's start and end times in IST
	now := time.Now().In(h.istLocation)
	startOfDay := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, h.istLocation)
	endOfDay := startOfDay.Add(24 * time.Hour)

	// Get today's searches from the database for this user only
	histories, err := h.searchHistoryRepo.GetTodaySearchesByUserID(c.Request.Context(), uid, startOfDay, endOfDay)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to retrieve search history"})
		return
	}

	filename := fmt.Sprintf("EOD_Report_%s.csv", now.Format("2006-01-02"))

	// Set CSV headers
	c.Header("Content-Type", "text/csv")
	c.Header("Content-Disposition", fmt.Sprintf("attachment; filename=%s", filename))

	// Write CSV header row (without Result Number)
	c.Writer.Write([]byte("Search ID,Timestamp,Total Results,OID,Name,Father Name,Mobile,Alt Phone,Email,Address,Alt Address,Year of Registration\n"))

	// Process each search history record
	for searchID, history := range histories {
		// Parse top results
		topResults, ok := history.TopResults.([]interface{})
		if !ok {
			continue
		}

		// Format timestamp in IST
		timestamp := history.SearchedAt.In(h.istLocation).Format("2006-01-02 15:04:05")
		totalResults := history.TotalResults

		// Limit to top 25 results
		maxResults := len(topResults)
		if maxResults > 25 {
			maxResults = 25
		}

		// Write each result as a CSV row
		for resultNum := 0; resultNum < maxResults; resultNum++ {
			result, ok := topResults[resultNum].(map[string]interface{})
			if !ok {
				continue
			}

			// Helper function to safely get string values
			getStringValue := func(key string) string {
				if val, ok := result[key]; ok && val != nil {
					return fmt.Sprintf("%v", val)
				}
				return ""
			}

			// Format address by replacing ! with comma
			formatAddress := func(addr string) string {
				if addr == "" {
					return ""
				}
				return escapeCSV(addr)
			}

			// Build CSV row
			row := fmt.Sprintf("%d,%s,%d,%s,%s,%s,%s,%s,%s,%s,%s,%s\n",
				searchID+1,                                        // Search ID (1-indexed)
				timestamp,                                         // Timestamp
				totalResults,                                      // Total Results
				escapeCSV(getStringValue("oid")),                  // OID
				escapeCSV(getStringValue("name")),                 // Name
				escapeCSV(getStringValue("fname")),                // Father Name
				escapeCSV(getStringValue("mobile")),               // Mobile
				escapeCSV(getStringValue("alt")),                  // Alt Phone
				escapeCSV(getStringValue("email")),                // Email
				formatAddress(getStringValue("address")),          // Address
				formatAddress(getStringValue("alt_address")),      // Alt Address
				escapeCSV(getStringValue("year_of_registration")), // Year of Registration
			)

			c.Writer.Write([]byte(row))
		}
	}
}

// escapeCSV escapes CSV values by wrapping in quotes if they contain special characters.
// Uses stdlib string operations for O(n) performance instead of += concatenation.
func escapeCSV(value string) string {
	if value == "" {
		return ""
	}
	// Replace ! with comma for addresses
	value = strings.ReplaceAll(value, "!", ",")

	// If the value contains comma, quote, or newline, wrap in quotes and escape quotes
	if !strings.ContainsAny(value, ",\"\n\r") {
		return value
	}

	// Escape existing quotes by doubling them, then wrap in quotes
	return `"` + strings.ReplaceAll(value, `"`, `""`) + `"`
}
