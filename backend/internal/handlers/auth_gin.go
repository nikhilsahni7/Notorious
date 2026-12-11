package handlers

import (
	"log"
	"net/http"
	"strings"
	"time"

	"notorious-backend/internal/auth"
	"notorious-backend/internal/models"
	"notorious-backend/internal/repository"
	"notorious-backend/internal/utils"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

type AuthGinHandler struct {
	userRepo         *repository.UserRepository
	userRequestRepo  *repository.UserRequestRepository
	metadataRepo     *repository.MetadataRepository
	adminSessionRepo *repository.AdminSessionRepository
	sessionRepo      *repository.SessionRepository
	jwtManager       *auth.JWTManager
}

func NewAuthGinHandler(
	userRepo *repository.UserRepository,
	userRequestRepo *repository.UserRequestRepository,
	metadataRepo *repository.MetadataRepository,
	adminSessionRepo *repository.AdminSessionRepository,
	sessionRepo *repository.SessionRepository,
	jwtManager *auth.JWTManager,
) *AuthGinHandler {
	return &AuthGinHandler{
		userRepo:         userRepo,
		userRequestRepo:  userRequestRepo,
		metadataRepo:     metadataRepo,
		adminSessionRepo: adminSessionRepo,
		sessionRepo:      sessionRepo,
		jwtManager:       jwtManager,
	}
}

func (h *AuthGinHandler) Login(c *gin.Context) {
	var req struct {
		Email    string `json:"email" binding:"required"`
		Password string `json:"password" binding:"required"`
		Platform string `json:"platform"`
	}

	if err := c.ShouldBindJSON(&req); err != nil {
		log.Printf("AUTH_LOGIN: bind failed ip=%s ua=%q err=%v", utils.GetClientIP(c.Request), c.Request.UserAgent(), err)
		c.JSON(http.StatusBadRequest, gin.H{"error": "email and password are required"})
		return
	}

	req.Email = strings.TrimSpace(strings.ToLower(req.Email))
	log.Printf("AUTH_LOGIN: attempt email=%s ip=%s", req.Email, utils.GetClientIP(c.Request))

	user, err := h.userRepo.GetByEmail(c.Request.Context(), req.Email)
	if err != nil {
		log.Printf("AUTH_LOGIN: user lookup failed email=%s err=%v", req.Email, err)
		c.JSON(http.StatusUnauthorized, gin.H{"error": "invalid credentials"})
		return
	}

	if !user.IsActive {
		log.Printf("AUTH_LOGIN: inactive account email=%s user_id=%s", req.Email, user.ID)
		c.JSON(http.StatusForbidden, gin.H{"error": "account is inactive"})
		return
	}

	if err := auth.CheckPassword(user.PasswordHash, req.Password); err != nil {
		trimmedPassword := strings.TrimSpace(req.Password)
		if trimmedPassword == req.Password || auth.CheckPassword(user.PasswordHash, trimmedPassword) != nil {
			log.Printf("AUTH_LOGIN: password mismatch email=%s user_id=%s hash_prefix=%s hash_len=%d err=%v", req.Email, user.ID, prefix(user.PasswordHash, 4), len(user.PasswordHash), err)
			c.JSON(http.StatusUnauthorized, gin.H{"error": "invalid credentials"})
			return
		}
		log.Printf("AUTH_LOGIN: password verified after trim email=%s user_id=%s", req.Email, user.ID)
	}

	log.Printf("AUTH_LOGIN: password verified email=%s user_id=%s role=%s", req.Email, user.ID, user.Role)

	// Platform isolation: admins may log into both Knotorious and Knight Out,
	// while regular users are restricted strictly to their assigned platform.
	userPlatform := auth.NormalizePlatform(user.Platform)
	if userPlatform == "" {
		userPlatform = auth.PlatformKnotorious
	}
	user.Platform = userPlatform
	reqPlatform := auth.ResolveRequestPlatform(c.GetHeader("Origin"), c.GetHeader("X-Platform"), req.Platform)
	if user.Role != models.RoleAdmin && userPlatform != reqPlatform {
		log.Printf("AUTH_LOGIN: platform mismatch email=%s user_id=%s user_platform=%s req_platform=%s", req.Email, user.ID, userPlatform, reqPlatform)
		c.JSON(http.StatusForbidden, gin.H{
			"error": "This account is not authorized for this platform.",
			"code":  "PLATFORM_MISMATCH",
		})
		return
	}

	// Device Limit Check (Skip for Admins)
	if user.Role != models.RoleAdmin && h.sessionRepo != nil {
		activeSessions, err := h.sessionRepo.CountActiveSessions(c.Request.Context(), user.ID)
		if err != nil {
			// SECURITY: Fail closed - if we can't check, deny access
			log.Printf("ERROR: Failed to check device limit for %s: %v", req.Email, err)
			c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to verify device limit"})
			return
		}

		if activeSessions >= user.DeviceLimit {
			sessions, _ := h.sessionRepo.GetActiveSessions(c.Request.Context(), user.ID)
			log.Printf("SECURITY: Device limit exceeded for %s (%d >= %d)", req.Email, activeSessions, user.DeviceLimit)
			c.JSON(http.StatusConflict, gin.H{
				"error":          "device_limit_exceeded",
				"message":        "You have reached your device limit.",
				"limit":          user.DeviceLimit,
				"active_devices": sessions,
			})
			return
		}
	}

	token, err := h.jwtManager.GenerateForPlatform(user.ID, user.Email, string(user.Role), userPlatform)
	if err != nil {
		log.Printf("AUTH_LOGIN: token generation failed email=%s user_id=%s err=%v", req.Email, user.ID, err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to generate token"})
		return
	}

	// Read-only: login must never reset or consume quota, but the response
	// should still report usage for the current IST day.
	if istLocation, err := time.LoadLocation("Asia/Kolkata"); err == nil {
		user.SearchesUsedToday = user.EffectiveSearchesUsedToday(time.Now(), istLocation)
	}

	// Create User Session
	if h.sessionRepo != nil {
		userAgent := c.Request.UserAgent()
		ip := utils.GetClientIP(c.Request)
		deviceInfo := utils.ParseUserAgent(userAgent)
		location, _ := utils.GetIPLocation(ip)

		session := &models.UserSession{
			UserID:     user.ID,
			TokenHash:  auth.HashToken(token), // Hash the token for security
			DeviceName: deviceInfo.DeviceName, // Use the friendly name we constructed
			DeviceOS:   deviceInfo.OS,
			DeviceType: deviceInfo.DeviceType,
			IPAddress:  ip,
			LastActive: time.Now(),
			CreatedAt:  time.Now(),
		}

		if location != nil {
			session.Location = location.GetLocationString()
		}

		if err := h.sessionRepo.Create(c.Request.Context(), session); err != nil {
			log.Printf("AUTH_LOGIN: failed to create session for user %s: %v", user.ID, err)
			c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to create login session"})
			return
		}
	}

	// Track admin session if user is admin (keep existing logic)
	if user.Role == models.RoleAdmin && h.adminSessionRepo != nil {
		ip := utils.GetClientIP(c.Request)
		userAgent := c.Request.UserAgent()
		deviceInfo := utils.ParseUserAgent(userAgent)

		location, _ := utils.GetIPLocation(ip)

		session := &models.AdminSession{
			AdminID:        user.ID,
			IPAddress:      &ip,
			DeviceType:     &deviceInfo.DeviceType,
			Browser:        &deviceInfo.Browser,
			BrowserVersion: &deviceInfo.BrowserVersion,
			OS:             &deviceInfo.OS,
			OSVersion:      &deviceInfo.OSVersion,
			UserAgent:      &userAgent,
			ExpiresAt:      time.Now().Add(24 * time.Hour),
		}

		if location != nil {
			session.Country = &location.Country
			session.CountryCode = &location.CountryCode
			session.City = &location.City
			if location.Latitude != 0 {
				session.Latitude = &location.Latitude
				session.Longitude = &location.Longitude
			}
			if location.Timezone != "" {
				session.Timezone = &location.Timezone
			}
		}

		_ = h.adminSessionRepo.CreateSession(c.Request.Context(), session, token)
	}

	// SECURITY: Set httpOnly cookie with secure settings
	// Cookie settings: HttpOnly, Secure (HTTPS), SameSite=Strict
	isProduction := c.Request.TLS != nil || c.GetHeader("X-Forwarded-Proto") == "https"
	c.SetSameSite(http.SameSiteStrictMode)
	c.SetCookie(
		"auth_token", // name
		token,        // value
		6*60*60,      // maxAge (6 hours in seconds)
		"/",          // path
		"",           // domain (empty = current domain)
		isProduction, // secure (true in production with HTTPS)
		true,         // httpOnly (cannot be accessed by JavaScript)
	)

	c.JSON(http.StatusOK, gin.H{
		"token": token,
		"user":  user,
	})
}

func (h *AuthGinHandler) RequestAccess(c *gin.Context) {
	var req struct {
		Email                   string `json:"email" binding:"required,email"`
		Name                    string `json:"name" binding:"required"`
		Phone                   string `json:"phone" binding:"required"`
		Platform                string `json:"platform"`
		RequestedSearchesPerDay int    `json:"requested_searches_per_day" binding:"required,min=1,max=10000"`
	}

	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	req.Email = strings.ToLower(strings.TrimSpace(req.Email))
	req.Phone = strings.TrimSpace(req.Phone)
	reqPlatform := auth.ResolveRequestPlatform(c.GetHeader("Origin"), c.GetHeader("X-Platform"), req.Platform)

	userRequest := &models.UserRequest{
		Email:                   req.Email,
		Name:                    req.Name,
		Phone:                   req.Phone,
		Platform:                reqPlatform,
		RequestedSearchesPerDay: req.RequestedSearchesPerDay,
	}

	// Capture user request metadata for admin review
	if h.metadataRepo != nil {
		ip := utils.GetClientIP(c.Request)
		userAgent := c.Request.UserAgent()
		deviceInfo := utils.ParseUserAgent(userAgent)

		userRequest.IPAddress = &ip
		userRequest.DeviceType = &deviceInfo.DeviceType
		userRequest.Browser = &deviceInfo.Browser
		userRequest.OS = &deviceInfo.OS
		userRequest.UserAgent = &userAgent

		// Get location info
		if location, err := utils.GetIPLocation(ip); err == nil && location != nil {
			userRequest.Country = &location.Country
			userRequest.City = &location.City
		}
	}

	if err := h.userRequestRepo.Create(c.Request.Context(), userRequest); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to create request"})
		return
	}

	c.JSON(http.StatusCreated, userRequest)
}

func (h *AuthGinHandler) RemoteLogout(c *gin.Context) {
	sessionIDStr := c.Param("id")
	sessionID, err := uuid.Parse(sessionIDStr)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid session id"})
		return
	}

	userID := c.MustGet("userID").(uuid.UUID)

	if err := h.sessionRepo.Delete(c.Request.Context(), sessionID, userID); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to logout device"})
		return
	}

	c.Status(http.StatusNoContent)
}

func (h *AuthGinHandler) RevokeSession(c *gin.Context) {
	var req struct {
		Email     string `json:"email" binding:"required,email"`
		Password  string `json:"password" binding:"required"`
		SessionID string `json:"session_id" binding:"required"`
	}

	if err := c.ShouldBindJSON(&req); err != nil {
		log.Printf("AUTH_REVOKE: bind failed ip=%s err=%v", utils.GetClientIP(c.Request), err)
		c.JSON(http.StatusBadRequest, gin.H{"error": "email, password, and session_id are required"})
		return
	}

	req.Email = strings.TrimSpace(strings.ToLower(req.Email))

	user, err := h.userRepo.GetByEmail(c.Request.Context(), req.Email)
	if err != nil {
		log.Printf("AUTH_REVOKE: user lookup failed email=%s err=%v", req.Email, err)
		c.JSON(http.StatusUnauthorized, gin.H{"error": "invalid credentials"})
		return
	}

	if err := auth.CheckPassword(user.PasswordHash, req.Password); err != nil {
		trimmedPassword := strings.TrimSpace(req.Password)
		if trimmedPassword == req.Password || auth.CheckPassword(user.PasswordHash, trimmedPassword) != nil {
			log.Printf("AUTH_REVOKE: password mismatch email=%s user_id=%s hash_prefix=%s hash_len=%d err=%v", req.Email, user.ID, prefix(user.PasswordHash, 4), len(user.PasswordHash), err)
			c.JSON(http.StatusUnauthorized, gin.H{"error": "invalid credentials"})
			return
		}
		log.Printf("AUTH_REVOKE: password verified after trim email=%s user_id=%s", req.Email, user.ID)
	}

	sessionID, err := uuid.Parse(req.SessionID)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid session id"})
		return
	}

	if err := h.sessionRepo.Delete(c.Request.Context(), sessionID, user.ID); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to revoke session"})
		return
	}

	c.JSON(http.StatusOK, gin.H{"message": "session revoked successfully"})
}

func (h *AuthGinHandler) Logout(c *gin.Context) {
	var tokenString string

	// SECURITY: First try to get token from httpOnly cookie
	if cookie, err := c.Cookie("auth_token"); err == nil && cookie != "" {
		tokenString = cookie
	} else {
		// Fallback to Authorization header
		authHeader := c.GetHeader("Authorization")
		if authHeader == "" {
			c.JSON(http.StatusUnauthorized, gin.H{"error": "not authenticated"})
			return
		}

		parts := strings.Split(authHeader, " ")
		if len(parts) != 2 || parts[0] != "Bearer" {
			c.JSON(http.StatusUnauthorized, gin.H{"error": "invalid authorization header format"})
			return
		}
		tokenString = parts[1]
	}

	tokenHash := auth.HashToken(tokenString)

	if err := h.sessionRepo.InvalidateSessionByTokenHash(c.Request.Context(), tokenHash); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to logout"})
		return
	}

	// SECURITY: Clear the httpOnly cookie
	c.SetSameSite(http.SameSiteStrictMode)
	c.SetCookie(
		"auth_token", // name
		"",           // value (empty)
		-1,           // maxAge (-1 = delete immediately)
		"/",          // path
		"",           // domain
		true,         // secure
		true,         // httpOnly
	)

	c.JSON(http.StatusOK, gin.H{"message": "logged out successfully"})
}

func prefix(s string, n int) string {
	if n <= 0 {
		return ""
	}
	if len(s) <= n {
		return s
	}
	return s[:n]
}
