package handlers

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"notorious-backend/internal/auth"
	"notorious-backend/internal/models"
	"notorious-backend/internal/repository"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"golang.org/x/sync/errgroup"
)

type AdminGinHandler struct {
	userRepo           *repository.UserRepository
	userRequestRepo    *repository.UserRequestRepository
	searchHistoryRepo  *repository.SearchHistoryRepository
	passwordChangeRepo *repository.PasswordChangeRepository
	metadataRepo       *repository.MetadataRepository
	adminSessionRepo   *repository.AdminSessionRepository
	sessionRepo        *repository.SessionRepository
	istLocation        *time.Location
}

func NewAdminGinHandler(
	userRepo *repository.UserRepository,
	userRequestRepo *repository.UserRequestRepository,
	searchHistoryRepo *repository.SearchHistoryRepository,
	passwordChangeRepo *repository.PasswordChangeRepository,
	metadataRepo *repository.MetadataRepository,
	adminSessionRepo *repository.AdminSessionRepository,
	sessionRepo *repository.SessionRepository,
) *AdminGinHandler {
	ist, _ := time.LoadLocation("Asia/Kolkata")
	return &AdminGinHandler{
		userRepo:           userRepo,
		userRequestRepo:    userRequestRepo,
		searchHistoryRepo:  searchHistoryRepo,
		passwordChangeRepo: passwordChangeRepo,
		metadataRepo:       metadataRepo,
		adminSessionRepo:   adminSessionRepo,
		sessionRepo:        sessionRepo,
		istLocation:        ist,
	}
}

func (h *AdminGinHandler) CreateUser(c *gin.Context) {
	// Maximum allowed daily search limit (security measure)
	const maxDailySearchLimit = 10000

	var req struct {
		Email            string `json:"email" binding:"required,email"`
		Password         string `json:"password" binding:"required,min=6"`
		Name             string `json:"name" binding:"required"`
		Phone            string `json:"phone"`
		Region           string `json:"region"`   // "pan-india" or "delhi-ncr"
		Platform         string `json:"platform"` // "knotorious" (default) or "knightout"
		DailySearchLimit int    `json:"daily_search_limit" binding:"required,min=1"`
		DeviceLimit      int    `json:"device_limit"`
		IsActive         bool   `json:"is_active"`
	}

	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	req.Email = strings.ToLower(strings.TrimSpace(req.Email))
	req.Phone = strings.TrimSpace(req.Phone)

	// SECURITY: Validate daily search limit has a maximum
	if req.DailySearchLimit > maxDailySearchLimit {
		c.JSON(http.StatusBadRequest, gin.H{
			"error":     fmt.Sprintf("daily_search_limit cannot exceed %d", maxDailySearchLimit),
			"max_limit": maxDailySearchLimit,
		})
		return
	}

	// Validate region
	if req.Region == "" {
		req.Region = "pan-india" // Default to pan-india
	}
	if req.Region != "pan-india" && req.Region != "delhi-ncr" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "region must be either 'pan-india' or 'delhi-ncr'"})
		return
	}

	// Validate platform
	platform := auth.PlatformKnotorious
	if strings.TrimSpace(req.Platform) != "" {
		platform = auth.NormalizePlatform(req.Platform)
		if platform == "" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "platform must be either 'knotorious' or 'knightout'"})
			return
		}
	}

	passwordHash, err := auth.HashPassword(req.Password)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to hash password"})
		return
	}

	user := &models.User{
		Email:            req.Email,
		PasswordHash:     passwordHash,
		Name:             req.Name,
		Phone:            req.Phone,
		Role:             models.RoleUser,
		Region:           req.Region,
		Platform:         platform,
		DailySearchLimit: req.DailySearchLimit,
		DeviceLimit:      req.DeviceLimit,
		IsActive:         req.IsActive,
	}

	if user.DeviceLimit == 0 {
		user.DeviceLimit = 1
	}

	if err := h.userRepo.Create(c.Request.Context(), user); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to create user"})
		return
	}

	c.JSON(http.StatusCreated, user)
}

func (h *AdminGinHandler) ListUsers(c *gin.Context) {
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "50"))
	offset, _ := strconv.Atoi(c.DefaultQuery("offset", "0"))
	role := c.Query("role")
	region := c.Query("region")
	search := c.Query("search")
	status := c.Query("status")
	platform := c.Query("platform")
	sortBy := c.Query("sort")
	if status != "" && status != "all" && status != "active" && status != "inactive" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid status"})
		return
	}
	if platform != "" && platform != "all" && auth.NormalizePlatform(platform) == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid platform"})
		return
	}

	if limit <= 0 {
		limit = 50
	}
	if limit > 100 {
		limit = 100
	}
	if offset < 0 {
		offset = 0
	}

	users, total, err := h.userRepo.ListSorted(c.Request.Context(), role, region, search, status, platform, sortBy, limit, offset)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to fetch users"})
		return
	}

	counts, err := h.userRepo.CountByRegion(c.Request.Context(), role, search, status)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to fetch user counts"})
		return
	}

	// Enrich users with total search count
	type UserWithStats struct {
		*models.User
		TotalSearches int `json:"total_searches"`
	}

	usersWithStats := make([]UserWithStats, len(users))
	if len(users) > 0 {
		userIDs := make([]uuid.UUID, len(users))
		for i, user := range users {
			userIDs[i] = user.ID
		}

		searchCounts, err := h.searchHistoryRepo.CountByUserIDs(c.Request.Context(), userIDs)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to fetch search counts"})
			return
		}

		for i, user := range users {
			usersWithStats[i] = UserWithStats{
				User:          user,
				TotalSearches: searchCounts[user.ID],
			}
		}
	}

	c.JSON(http.StatusOK, gin.H{
		"users":  usersWithStats,
		"total":  total,
		"counts": counts,
	})
}

func (h *AdminGinHandler) ResetDailyUsage(c *gin.Context) {
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid user ID"})
		return
	}
	if err = h.userRepo.ResetDailyUsage(c.Request.Context(), id); errors.Is(err, repository.ErrUserNotFound) {
		c.JSON(http.StatusNotFound, gin.H{"error": "user not found"})
		return
	} else if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to reset daily usage"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "Daily usage reset"})
}

func (h *AdminGinHandler) GetUser(c *gin.Context) {
	userID, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid user ID"})
		return
	}

	user, err := h.userRepo.GetByID(c.Request.Context(), userID)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "user not found"})
		return
	}

	c.JSON(http.StatusOK, user)
}

func (h *AdminGinHandler) UpdateUser(c *gin.Context) {
	// Maximum allowed daily search limit (security measure)
	const maxDailySearchLimit = 10000

	userID, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid user ID"})
		return
	}

	var req struct {
		Name                string `json:"name" binding:"required"`
		Phone               string `json:"phone"`
		Region              string `json:"region"`   // "pan-india" or "delhi-ncr"
		Platform            string `json:"platform"` // "knotorious" or "knightout"
		DailySearchLimit    int    `json:"daily_search_limit" binding:"required,min=1"`
		DeviceLimit         int    `json:"device_limit"`
		IsActive            bool   `json:"is_active"`
		LinkedSearchEnabled *bool  `json:"linked_search_enabled"`
	}

	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	// Validate region if provided
	if req.Region != "" && req.Region != "pan-india" && req.Region != "delhi-ncr" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "region must be either 'pan-india' or 'delhi-ncr'"})
		return
	}
	if strings.TrimSpace(req.Platform) != "" && auth.NormalizePlatform(req.Platform) == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "platform must be either 'knotorious' or 'knightout'"})
		return
	}

	user, err := h.userRepo.GetByID(c.Request.Context(), userID)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "user not found"})
		return
	}

	// SECURITY: Validate daily search limit cap for non-admin accounts
	if user.Role != models.RoleAdmin && req.DailySearchLimit > maxDailySearchLimit {
		c.JSON(http.StatusBadRequest, gin.H{
			"error":     fmt.Sprintf("daily_search_limit cannot exceed %d", maxDailySearchLimit),
			"max_limit": maxDailySearchLimit,
		})
		return
	}

	user.Name = req.Name
	user.Phone = req.Phone
	if req.Region != "" {
		user.Region = req.Region
	}
	if p := auth.NormalizePlatform(req.Platform); p != "" {
		user.Platform = p
	}
	user.DailySearchLimit = req.DailySearchLimit
	if req.DeviceLimit > 0 {
		user.DeviceLimit = req.DeviceLimit
	}
	user.IsActive = req.IsActive
	if req.LinkedSearchEnabled != nil {
		user.LinkedSearchEnabled = *req.LinkedSearchEnabled
	}

	if err := h.userRepo.Update(c.Request.Context(), user); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to update user"})
		return
	}

	c.JSON(http.StatusOK, user)
}

func (h *AdminGinHandler) DeleteUser(c *gin.Context) {
	userID, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid user ID"})
		return
	}

	if err := h.userRepo.Delete(c.Request.Context(), userID); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to delete user"})
		return
	}

	c.JSON(http.StatusNoContent, nil)
}

// BulkUpdateUsers updates multiple users' active status at once
func (h *AdminGinHandler) BulkUpdateUsers(c *gin.Context) {
	var req struct {
		UserIDs  []string `json:"user_ids" binding:"required,min=1"`
		IsActive bool     `json:"is_active"`
	}

	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	// Convert string IDs to UUIDs
	userIDs := make([]uuid.UUID, 0, len(req.UserIDs))
	for _, idStr := range req.UserIDs {
		id, err := uuid.Parse(idStr)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": fmt.Sprintf("invalid user ID: %s", idStr)})
			return
		}
		userIDs = append(userIDs, id)
	}

	// Perform bulk update
	updated, err := h.userRepo.BulkUpdateStatus(c.Request.Context(), userIDs, req.IsActive)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to update users"})
		return
	}

	action := "deactivated"
	if req.IsActive {
		action = "activated"
	}

	c.JSON(http.StatusOK, gin.H{
		"message": fmt.Sprintf("Successfully %s %d users", action, updated),
		"updated": updated,
	})
}

// BulkDeleteUsers deletes multiple non-admin users in a single request
func (h *AdminGinHandler) BulkDeleteUsers(c *gin.Context) {
	var req struct {
		UserIDs []string `json:"user_ids" binding:"required,min=1"`
	}

	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	userIDs := make([]uuid.UUID, 0, len(req.UserIDs))
	for _, idStr := range req.UserIDs {
		id, err := uuid.Parse(idStr)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": fmt.Sprintf("invalid user ID: %s", idStr)})
			return
		}
		userIDs = append(userIDs, id)
	}

	deleted, err := h.userRepo.BulkDelete(c.Request.Context(), userIDs)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to delete users"})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"message": fmt.Sprintf("Successfully deleted %d users", deleted),
		"deleted": deleted,
	})
}

func (h *AdminGinHandler) ListUserRequests(c *gin.Context) {
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "50"))
	offset, _ := strconv.Atoi(c.DefaultQuery("offset", "0"))
	status := c.DefaultQuery("status", "pending")

	if limit > 100 {
		limit = 100
	}

	requests, err := h.userRequestRepo.ListByStatus(c.Request.Context(), status, limit, offset)
	if err != nil {
		println("Error fetching requests:", err.Error())
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to fetch requests", "details": err.Error()})
		return
	}

	c.JSON(http.StatusOK, requests)
}

func (h *AdminGinHandler) ApproveUserRequest(c *gin.Context) {
	requestID, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request ID"})
		return
	}

	var req struct {
		AdminNote string `json:"admin_note"` // Optional note explaining approval
	}

	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	// Get admin user ID from context
	adminID, _ := c.Get("user_id")
	adminUUID := adminID.(uuid.UUID)

	userRequest, err := h.userRequestRepo.GetByID(c.Request.Context(), requestID)
	if err != nil || userRequest == nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "request not found"})
		return
	}

	if userRequest.Status != "pending" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "request is not pending"})
		return
	}

	// Update request with admin note and reviewer
	adminNote := req.AdminNote
	if adminNote == "" {
		adminNote = "Request approved - awaiting user creation"
	}
	now := time.Now()

	if err := h.userRequestRepo.UpdateStatus(c.Request.Context(), requestID, "approved", &adminNote, &adminUUID, &now); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to update request status"})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"message": "Request approved successfully",
		"request": gin.H{
			"id":          userRequest.ID,
			"email":       userRequest.Email,
			"name":        userRequest.Name,
			"status":      "approved",
			"admin_note":  adminNote,
			"reviewed_by": adminUUID,
			"reviewed_at": now,
		},
	})
}

func (h *AdminGinHandler) RejectUserRequest(c *gin.Context) {
	requestID, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request ID"})
		return
	}

	var req struct {
		Reason string `json:"reason" binding:"required"`
	}

	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Rejection reason is required"})
		return
	}

	// Get admin user ID from context
	adminID, _ := c.Get("user_id")
	adminUUID := adminID.(uuid.UUID)

	// Update with admin note and reviewer
	now := time.Now()
	userRequest, _ := h.userRequestRepo.GetByID(c.Request.Context(), requestID)
	if userRequest != nil {
		userRequest.AdminNote = &req.Reason
		userRequest.ReviewedBy = &adminUUID
		userRequest.ReviewedAt = &now
	}

	if err := h.userRequestRepo.UpdateStatus(c.Request.Context(), requestID, "rejected", &req.Reason, &adminUUID, &now); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to update request status"})
		return
	}

	c.JSON(http.StatusNoContent, nil)
}

func (h *AdminGinHandler) GetSearchHistory(c *gin.Context) {
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "50"))
	offset, _ := strconv.Atoi(c.DefaultQuery("offset", "0"))
	search := c.Query("search")

	if limit > 100 {
		limit = 100
	}

	histories, total, err := h.searchHistoryRepo.GetAllWithUsers(c.Request.Context(), limit, offset, search)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to fetch search history"})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"history": histories,
		"total":   total,
	})
}

func (h *AdminGinHandler) GetUserSearchHistory(c *gin.Context) {
	userID, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid user ID"})
		return
	}

	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "50"))
	offset, _ := strconv.Atoi(c.DefaultQuery("offset", "0"))

	if limit > 100 {
		limit = 100
	}

	histories, err := h.searchHistoryRepo.GetByUserID(c.Request.Context(), userID, limit, offset)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to fetch search history"})
		return
	}

	c.JSON(http.StatusOK, histories)
}

func (h *AdminGinHandler) ChangeUserPassword(c *gin.Context) {
	userID, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid user ID"})
		return
	}

	var req struct {
		NewPassword string `json:"new_password" binding:"required,min=6"`
	}

	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	passwordHash, err := auth.HashPassword(req.NewPassword)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to hash password"})
		return
	}

	if err := h.userRepo.UpdatePassword(c.Request.Context(), userID, passwordHash); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to update password"})
		return
	}

	c.JSON(http.StatusOK, gin.H{"message": "password updated successfully"})
}

func (h *AdminGinHandler) ListPasswordChangeRequests(c *gin.Context) {
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "50"))
	offset, _ := strconv.Atoi(c.DefaultQuery("offset", "0"))
	status := c.DefaultQuery("status", "pending")

	if limit > 100 {
		limit = 100
	}

	requests, err := h.passwordChangeRepo.ListByStatus(c.Request.Context(), status, limit, offset)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to fetch requests"})
		return
	}

	c.JSON(http.StatusOK, requests)
}

func (h *AdminGinHandler) ApprovePasswordChangeRequest(c *gin.Context) {
	requestID, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request ID"})
		return
	}

	adminID, exists := c.Get("user_id")
	if !exists {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "admin authentication required"})
		return
	}

	var req struct {
		NewPassword string  `json:"new_password" binding:"required,min=6"`
		AdminNotes  *string `json:"admin_notes"`
	}

	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	passwordRequest, err := h.passwordChangeRepo.GetByID(c.Request.Context(), requestID)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "request not found"})
		return
	}

	passwordHash, err := auth.HashPassword(req.NewPassword)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to hash password"})
		return
	}

	// Update user password
	if err := h.userRepo.UpdatePassword(c.Request.Context(), passwordRequest.UserID, passwordHash); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to update password"})
		return
	}

	// Update request status
	if err := h.passwordChangeRepo.UpdateStatus(c.Request.Context(), requestID, "approved", req.AdminNotes, &passwordHash, adminID.(uuid.UUID)); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to update request status"})
		return
	}

	c.JSON(http.StatusOK, gin.H{"message": "password change approved"})
}

func (h *AdminGinHandler) RejectPasswordChangeRequest(c *gin.Context) {
	requestID, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request ID"})
		return
	}

	adminID, exists := c.Get("user_id")
	if !exists {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "admin authentication required"})
		return
	}

	var req struct {
		AdminNotes string `json:"admin_notes"`
	}
	c.ShouldBindJSON(&req)

	var notes *string
	if req.AdminNotes != "" {
		notes = &req.AdminNotes
	}

	if err := h.passwordChangeRepo.UpdateStatus(c.Request.Context(), requestID, "rejected", notes, nil, adminID.(uuid.UUID)); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to update request status"})
		return
	}

	c.JSON(http.StatusOK, gin.H{"message": "password change rejected"})
}

// GetUserDetails retrieves user with metadata (IP, location, device info)
func (h *AdminGinHandler) GetUserDetails(c *gin.Context) {
	userID, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid user ID"})
		return
	}

	user, err := h.userRepo.GetByID(c.Request.Context(), userID)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "user not found"})
		return
	}

	var metadata *models.UserMetadata
	if h.metadataRepo != nil {
		metadata, _ = h.metadataRepo.GetUserMetadata(c.Request.Context(), userID)
	}

	var sessions []models.UserSession
	if h.sessionRepo != nil {
		sessions, _ = h.sessionRepo.GetActiveSessions(c.Request.Context(), userID)
	}

	c.JSON(http.StatusOK, gin.H{
		"user":     user,
		"metadata": metadata,
		"sessions": sessions,
	})
}

// GetAdminSessions retrieves all active admin sessions
func (h *AdminGinHandler) GetAdminSessions(c *gin.Context) {
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "100"))
	offset, _ := strconv.Atoi(c.DefaultQuery("offset", "0"))

	if limit > 500 {
		limit = 500
	}

	sessions, err := h.adminSessionRepo.GetActiveSessions(c.Request.Context(), limit, offset)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to fetch sessions"})
		return
	}

	c.JSON(http.StatusOK, sessions)
}

// InvalidateSession invalidates/deletes an admin session
func (h *AdminGinHandler) InvalidateSession(c *gin.Context) {
	sessionID, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid session ID"})
		return
	}

	if err := h.adminSessionRepo.InvalidateSession(c.Request.Context(), sessionID); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to invalidate session"})
		return
	}

	c.JSON(http.StatusOK, gin.H{"message": "session invalidated successfully"})
}

// DeleteUserSession deletes a user session (for admin use)
func (h *AdminGinHandler) DeleteUserSession(c *gin.Context) {
	sessionID, err := uuid.Parse(c.Param("sessionId"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid session ID"})
		return
	}

	// Admin can delete any user session
	if h.sessionRepo != nil {
		if err := h.sessionRepo.DeleteByID(c.Request.Context(), sessionID); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to delete user session"})
			return
		}
	}

	c.JSON(http.StatusOK, gin.H{"message": "user session deleted successfully"})
}

// GetDashboardStats returns counts of pending requests and overall stats for admin dashboard
func (h *AdminGinHandler) GetDashboardStats(c *gin.Context) {
	ctx := c.Request.Context()

	var pendingUserRequests int
	var pendingPasswordRequests int
	var totalUsers int
	var activeUsers int
	var totalSearches int

	group, groupCtx := errgroup.WithContext(ctx)

	group.Go(func() error {
		return recoverDashboardStatsPanic("pending_user_requests", func() error {
			count, err := h.userRequestRepo.CountByStatus(groupCtx, "pending")
			if err != nil {
				return err
			}
			pendingUserRequests = count
			return nil
		})
	})

	group.Go(func() error {
		return recoverDashboardStatsPanic("pending_password_requests", func() error {
			count, err := h.passwordChangeRepo.CountByStatus(groupCtx, "pending")
			if err != nil {
				return err
			}
			pendingPasswordRequests = count
			return nil
		})
	})

	group.Go(func() error {
		return recoverDashboardStatsPanic("total_users", func() error {
			count, err := h.userRepo.CountTotal(groupCtx)
			if err != nil {
				return err
			}
			totalUsers = count
			return nil
		})
	})

	group.Go(func() error {
		return recoverDashboardStatsPanic("active_users", func() error {
			count, err := h.userRepo.CountActive(groupCtx)
			if err != nil {
				return err
			}
			activeUsers = count
			return nil
		})
	})

	group.Go(func() error {
		return recoverDashboardStatsPanic("total_searches", func() error {
			count, err := h.searchHistoryRepo.CountAll(groupCtx)
			if err != nil {
				return err
			}
			totalSearches = count
			return nil
		})
	})

	if err := group.Wait(); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to load dashboard stats"})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"pending_user_requests":     pendingUserRequests,
		"pending_password_requests": pendingPasswordRequests,
		"total_users":               totalUsers,
		"active_users":              activeUsers,
		"total_searches":            totalSearches,
	})
}

func recoverDashboardStatsPanic(metric string, fn func() error) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("panic while loading %s: %v", metric, r)
		}
	}()

	return fn()
}

// GetOnlineUsers returns list of user IDs currently online (active in last 60 seconds)
func (h *AdminGinHandler) GetOnlineUsers(c *gin.Context) {
	// Users are considered "online" if their last_active is within the last 60 seconds
	const onlineThresholdSeconds = 60

	if h.sessionRepo == nil {
		c.JSON(http.StatusOK, gin.H{"online_user_ids": []string{}})
		return
	}

	userIDs, err := h.sessionRepo.GetOnlineUserIDs(c.Request.Context(), onlineThresholdSeconds)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to fetch online users"})
		return
	}

	// Convert UUIDs to strings
	stringIDs := make([]string, len(userIDs))
	for i, id := range userIDs {
		stringIDs[i] = id.String()
	}

	c.JSON(http.StatusOK, gin.H{"online_user_ids": stringIDs})
}

// GenerateUserEOD generates End of Day report for a specific user
func (h *AdminGinHandler) GenerateUserEOD(c *gin.Context) {
	userID, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid user ID"})
		return
	}

	// Get user details
	user, err := h.userRepo.GetByID(c.Request.Context(), userID)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "user not found"})
		return
	}

	// Calculate today's start and end times in IST
	now := time.Now().In(h.istLocation)
	startOfDay := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, h.istLocation)
	endOfDay := startOfDay.Add(24 * time.Hour)

	// Get today's search history for this user only using repository method
	userSearches, err := h.searchHistoryRepo.GetTodaySearchesByUserID(c.Request.Context(), userID, startOfDay, endOfDay)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to fetch search history"})
		return
	}

	// Set headers for file download
	filename := user.Name + "_EOD_" + now.Format("2006-01-02") + ".csv"
	c.Header("Content-Description", "File Transfer")
	c.Header("Content-Disposition", "attachment; filename="+filename)
	c.Header("Content-Type", "text/csv")

	// Write CSV header row
	c.Writer.Write([]byte("Search ID,Timestamp,Total Results,OID,Name,Father Name,Mobile,Alt Phone,Email,Address,Alt Address,Year of Registration\n"))

	// Helper function to escape CSV values
	escapeCSV := func(value string) string {
		if value == "" {
			return ""
		}
		// Replace ! with comma for addresses
		value = strings.ReplaceAll(value, "!", ",")

		// If contains special chars, wrap in quotes
		needsQuotes := false
		for _, ch := range value {
			if ch == ',' || ch == '"' || ch == '\n' || ch == '\r' {
				needsQuotes = true
				break
			}
		}

		if needsQuotes {
			// Escape existing quotes by doubling them, built in one pass —
			// the previous char-by-char `escaped += ...` allocated a fresh
			// string per character (quadratic copies for long values).
			var b strings.Builder
			b.Grow(len(value) + 2)
			b.WriteByte('"')
			for _, ch := range value {
				if ch == '"' {
					b.WriteString("\"\"")
				} else {
					b.WriteRune(ch)
				}
			}
			b.WriteByte('"')
			return b.String()
		}
		return value
	}

	// Helper to safely get string values from result map
	getStringValue := func(result map[string]interface{}, key string) string {
		if val, ok := result[key]; ok && val != nil {
			return fmt.Sprintf("%v", val)
		}
		return ""
	}

	// Process each search history record
	for searchID, history := range userSearches {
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

			// Build CSV row
			row := fmt.Sprintf("%d,%s,%d,%s,%s,%s,%s,%s,%s,%s,%s,%s\n",
				searchID+1,                               // Search ID (1-indexed)
				timestamp,                                // Timestamp
				totalResults,                             // Total Results
				escapeCSV(getStringValue(result, "oid")), // OID
				escapeCSV(getStringValue(result, "name")),                 // Name
				escapeCSV(getStringValue(result, "fname")),                // Father Name
				escapeCSV(getStringValue(result, "mobile")),               // Mobile
				escapeCSV(getStringValue(result, "alt")),                  // Alt Phone
				escapeCSV(getStringValue(result, "email")),                // Email
				escapeCSV(getStringValue(result, "address")),              // Address
				escapeCSV(getStringValue(result, "alt_address")),          // Alt Address
				escapeCSV(getStringValue(result, "year_of_registration")), // Year of Registration
			)

			c.Writer.Write([]byte(row))
		}
	}
}

func (h *AdminGinHandler) GetSearchMetrics(c *gin.Context) {
	before := time.Now().Add(time.Second)
	if value := c.Query("before"); value != "" {
		parsed, err := time.Parse(time.RFC3339Nano, value)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid cursor"})
			return
		}
		before = parsed
	}
	metrics, err := h.searchHistoryRepo.RecentMetrics(c.Request.Context(), before, 100)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to load search metrics"})
		return
	}
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusOK, gin.H{"metrics": metrics})
}
