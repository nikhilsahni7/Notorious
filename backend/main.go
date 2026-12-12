package main

// CI trigger: backend deploy test.
import (
	"context"
	"errors"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"notorious-backend/internal/config"
	"notorious-backend/internal/handlers"
	"notorious-backend/internal/services"

	"notorious-backend/internal/auth"
	"notorious-backend/internal/database"
	"notorious-backend/internal/middleware"
	"notorious-backend/internal/repository"
	"notorious-backend/internal/scheduler"
	"notorious-backend/internal/utils"
	chatws "notorious-backend/internal/websocket"

	"github.com/gin-contrib/cors"
	"github.com/gin-gonic/gin"
	"github.com/joho/godotenv"
)

// ci cd check
func main() {
	if err := godotenv.Load(); err != nil {
		log.Println("No .env file found, using system environment variables")
	}

	cfg := config.Load()

	databaseURL := os.Getenv("DATABASE_URL")
	jwtSecret := os.Getenv("JWT_SECRET")

	var db *database.DB
	var authMiddleware *middleware.GinAuthMiddleware
	var authHandler *handlers.AuthGinHandler
	var adminHandler *handlers.AdminGinHandler
	var userHandler *handlers.UserGinHandler
	var userPasswordHandler *handlers.UserPasswordGinHandler
	var searchHandler *handlers.SearchHandler
	var chatHandler *handlers.ChatHandler
	var wsHub *chatws.Hub
	var statsHandler *handlers.StatsGinHandler
	var notificationHandler *handlers.NotificationHandler
	var pushHandler *handlers.PushHandler

	if databaseURL != "" && jwtSecret != "" {
		var err error
		db, err = database.NewPostgresDB(databaseURL)
		if err != nil {
			log.Fatalf("CRITICAL: Failed to connect to database: %v. The server cannot start without a database.", err)
		} else {

			log.Println("Successfully connected to PostgreSQL database for knotorious")

			// Run migrations
			if err := db.RunMigrations("./migrations"); err != nil {
				log.Fatalf("Failed to run migrations: %v", err)
			}

			userRepo := repository.NewUserRepository(db)
			userRequestRepo := repository.NewUserRequestRepository(db)
			searchHistoryRepo := repository.NewSearchHistoryRepository(db)
			passwordChangeRepo := repository.NewPasswordChangeRepository(db)
			metadataRepo := repository.NewMetadataRepository(db)
			adminSessionRepo := repository.NewAdminSessionRepository(db)
			sessionRepo := repository.NewSessionRepository(db)
			notificationRepo := repository.NewNotificationRepository(db)
			pushSubRepo := repository.NewPushSubscriptionRepository(db)
			pushSender := services.NewPushSender()

			// Initialize GeoIP (optional - falls back to API if not available)
			geoipPath := os.Getenv("GEOIP_DB_PATH")
			if geoipPath == "" {
				geoipPath = "./GeoLite2-City.mmdb"
			}
			utils.InitGeoIP(geoipPath)

			jwtManager := auth.NewJWTManager(jwtSecret, 6*time.Hour)
			authMiddleware = middleware.NewGinAuthMiddleware(jwtManager, sessionRepo)

			// Notifications (in-app bell + web push) — created before the
			// search handler, which fires near-limit warnings through it.
			notificationSvc := services.NewNotificationService(notificationRepo, pushSubRepo, sessionRepo, pushSender)
			notificationHandler = handlers.NewNotificationHandler(notificationRepo, userRepo)
			pushHandler = handlers.NewPushHandler(pushSubRepo, pushSender)

			authHandler = handlers.NewAuthGinHandler(userRepo, userRequestRepo, metadataRepo, adminSessionRepo, sessionRepo, jwtManager)
			adminHandler = handlers.NewAdminGinHandler(userRepo, userRequestRepo, searchHistoryRepo, passwordChangeRepo, metadataRepo, adminSessionRepo, sessionRepo)
			userHandler = handlers.NewUserGinHandler(searchHistoryRepo, metadataRepo, sessionRepo, notificationRepo)
			userPasswordHandler = handlers.NewUserPasswordGinHandler(passwordChangeRepo, userRepo)
			searchHandler = handlers.NewSearchHandler(services.NewOpenSearchService(cfg), userRepo, searchHistoryRepo, notificationSvc)
			searchHandler.SetSearchMetrics(repository.NewSearchMetrics(db))

			// Initialize chat system
			chatRepo := repository.NewChatRepository(db)
			wsHub = chatws.NewHub(chatRepo, jwtManager)
			go wsHub.Run()
			chatHandler = handlers.NewChatHandler(chatRepo, wsHub)
			log.Println("Chat system initialized with WebSocket hub")

			// Initialize stats handler
			statsHandler = handlers.NewStatsGinHandler(db)

			resetter := scheduler.NewSearchLimitResetter(userRepo)
			ctx := context.Background()
			resetter.Start(ctx)

			quotaResetNotifier := scheduler.NewQuotaResetNotifier(userRepo, notificationRepo, notificationSvc)
			quotaResetNotifier.Start(ctx)
		}
	}

	uploadService := services.NewUploadService(cfg)
	uploadHandler := handlers.NewUploadHandler(uploadService)

	r := gin.New()
	// WebSocket authentication currently uses a query token. Gin's default
	// request logger includes query strings, so skip access logging this route.
	r.Use(gin.LoggerWithConfig(gin.LoggerConfig{SkipPaths: []string{"/ws"}}), gin.Recovery())
	if err := r.SetTrustedProxies([]string{"127.0.0.1", "::1"}); err != nil {
		log.Fatalf("invalid trusted proxy configuration: %v", err)
	}

	// CORS configuration - allow frontend origins and common headers

	allowOrigins := []string{
		"http://localhost:3000", "http://localhost:3001",
		"https://knotorious.us", "https://notorious-sigma.vercel.app",
		"https://www.knotorious.us", "https://jobhuntworldknotorious.online", "https://www.jobhuntworldknotorious.online",
		"https://knotorious.sbs", "https://www.knotorious.sbs", "https://knotoriousai.online",
		"https://www.knotoriousai.online", "https://notoriousapp.netlify.app/", "https://www.notoriousapp.netlify.app/",
		"https://knightout.online", "https://www.knightout.online",
	}
	for _, envName := range []string{"EXTRA_CORS_ORIGINS", "KNIGHTOUT_ORIGINS", "KNOTORIOUS_ORIGINS"} {
		for _, item := range strings.Split(os.Getenv(envName), ",") {
			if origin := strings.TrimSpace(item); origin != "" {
				allowOrigins = append(allowOrigins, origin)
			}
		}
	}

	r.Use(cors.New(cors.Config{
		AllowOrigins:     allowOrigins,
		AllowMethods:     []string{"GET", "POST", "PUT", "PATCH", "DELETE", "OPTIONS"},
		AllowHeaders:     []string{"Origin", "Content-Type", "Accept", "Authorization", "X-Platform"},
		ExposeHeaders:    []string{"Content-Length"},
		AllowCredentials: true,
		MaxAge:           12 * time.Hour,
	}))

	// Block automated tools (python-requests, curl, postman, etc.)
	r.Use(middleware.BotBlocker())

	r.GET("/health", func(c *gin.Context) {
		c.JSON(200, gin.H{"status": "ok"})
	})

	r.GET("/deploy", func(c *gin.Context) {
		c.JSON(200, gin.H{"status": "deploy successful"})
	})

	if authHandler != nil {
		// Rate limit login attempts (10 per minute per IP)
		r.POST("/auth/login", middleware.AuthRateLimiter(), authHandler.Login)
		// Rate limit access requests heavily (5 per hour per IP) - prevents spam
		r.POST("/auth/request-access", middleware.AccessRequestRateLimiter(), authHandler.RequestAccess)
		r.POST("/auth/revoke-session", middleware.AuthRateLimiter(), authHandler.RevokeSession)
		if authMiddleware != nil {
			r.POST("/auth/logout", authMiddleware.AuthRequired(), authHandler.Logout)
		}
	}

	if authMiddleware != nil && userHandler != nil {
		userRoutes := r.Group("/api/user")
		userRoutes.Use(authMiddleware.AuthRequired())
		{
			userRoutes.GET("/search-history", userHandler.GetSearchHistory)
			userRoutes.GET("/metadata", userHandler.GetMetadata)
			userRoutes.POST("/heartbeat", userHandler.Heartbeat) // Presence tracking
		}
	}

	if authMiddleware != nil && userPasswordHandler != nil {
		passwordRoutes := r.Group("/api/user/password-change")
		passwordRoutes.Use(authMiddleware.AuthRequired())
		{
			passwordRoutes.POST("/request", userPasswordHandler.RequestPasswordChange)
			passwordRoutes.GET("/requests", userPasswordHandler.GetPasswordChangeRequests)
			passwordRoutes.POST("/change", userPasswordHandler.ChangePassword)
		}
	}

	if authMiddleware != nil && adminHandler != nil {
		adminRoutes := r.Group("/api/admin")
		// Rate limit admin routes (120 per minute per admin, fallback to IP)
		adminRoutes.Use(authMiddleware.AuthRequired(), authMiddleware.RequireRole("admin"), middleware.AdminRateLimiter())
		{
			// User management
			adminRoutes.GET("/users", adminHandler.ListUsers)
			adminRoutes.POST("/users", adminHandler.CreateUser)
			adminRoutes.GET("/users/:id", adminHandler.GetUser)
			adminRoutes.GET("/users/:id/details", adminHandler.GetUserDetails) // NEW: Get user with metadata
			adminRoutes.PUT("/users/:id", adminHandler.UpdateUser)
			adminRoutes.POST("/users/:id/reset-daily-usage", adminHandler.ResetDailyUsage)
			adminRoutes.DELETE("/users/:id", adminHandler.DeleteUser)
			adminRoutes.POST("/users/:id/change-password", adminHandler.ChangeUserPassword)
			adminRoutes.GET("/users/:id/eod-report", adminHandler.GenerateUserEOD) // NEW: Generate EOD for user
			adminRoutes.POST("/users/bulk-update", adminHandler.BulkUpdateUsers)   // Bulk update user status
			adminRoutes.POST("/users/bulk-delete", adminHandler.BulkDeleteUsers)   // Bulk delete non-admin users

			// User requests
			adminRoutes.GET("/user-requests", adminHandler.ListUserRequests)
			adminRoutes.POST("/user-requests/:id/approve", adminHandler.ApproveUserRequest)
			adminRoutes.POST("/user-requests/:id/reject", adminHandler.RejectUserRequest)

			// Password change requests
			adminRoutes.GET("/password-change-requests", adminHandler.ListPasswordChangeRequests)
			adminRoutes.POST("/password-change-requests/:id/approve", adminHandler.ApprovePasswordChangeRequest)
			adminRoutes.POST("/password-change-requests/:id/reject", adminHandler.RejectPasswordChangeRequest)

			// Search history
			adminRoutes.GET("/search-history", adminHandler.GetSearchHistory)
			adminRoutes.GET("/search-metrics", adminHandler.GetSearchMetrics)
			adminRoutes.GET("/users/:id/search-history", adminHandler.GetUserSearchHistory)

			// Session management
			adminRoutes.GET("/sessions", adminHandler.GetAdminSessions)                     // Get all admin sessions
			adminRoutes.DELETE("/sessions/:id", adminHandler.InvalidateSession)             // Invalidate admin session
			adminRoutes.DELETE("/user-sessions/:sessionId", adminHandler.DeleteUserSession) // Delete user session

			// Dashboard stats
			adminRoutes.GET("/dashboard-stats", adminHandler.GetDashboardStats) // NEW: Get pending request counts
			adminRoutes.GET("/users/online", adminHandler.GetOnlineUsers)       // Get currently online users

			// Detailed stats endpoints
			if statsHandler != nil {
				adminRoutes.GET("/stats/user/:userId", statsHandler.GetUserStats)
				adminRoutes.GET("/stats/system", statsHandler.GetSystemStats)
			}
		}
	}

	// Chat routes (authenticated, any role)
	if authMiddleware != nil && chatHandler != nil {
		// WebSocket endpoint (auth via query param)
		r.GET("/ws", wsHub.HandleUpgrade)

		chatRoutes := r.Group("/api/chat")
		chatRoutes.Use(authMiddleware.AuthRequired())
		{
			chatRoutes.GET("/conversations", chatHandler.GetConversations)
			chatRoutes.GET("/admins", chatHandler.GetChatAdmins)
			chatRoutes.GET("/messages/:userId", chatHandler.GetMessages)
			chatRoutes.DELETE("/messages/:messageId", chatHandler.DeleteMessage)
			chatRoutes.GET("/unread", chatHandler.GetUnreadCount)
			chatRoutes.POST("/read/:userId", chatHandler.MarkAsRead)
			chatRoutes.GET("/broadcasts", chatHandler.GetBroadcasts)
			chatRoutes.GET("/broadcast-capabilities", chatHandler.GetBroadcastCapabilities)
			chatRoutes.POST("/broadcasts/:broadcastId/read", chatHandler.MarkBroadcastRead)
			chatRoutes.GET("/online", chatHandler.GetOnlineUsers)
			chatRoutes.GET("/unread-per-user", chatHandler.GetUnreadPerUser)
		}
	}

	// Notification routes (authenticated)
	if authMiddleware != nil && notificationHandler != nil {
		notificationRoutes := r.Group("/api/notifications")
		notificationRoutes.Use(authMiddleware.AuthRequired())
		{
			notificationRoutes.GET("", notificationHandler.List)
			notificationRoutes.GET("/unread-count", notificationHandler.UnreadCount)
			notificationRoutes.GET("/prefs", notificationHandler.GetPrefs)
			notificationRoutes.PUT("/prefs", notificationHandler.UpdatePrefs)
			notificationRoutes.POST("/read-all", notificationHandler.MarkAllRead)
			notificationRoutes.POST("/:id/read", notificationHandler.MarkRead)
		}
	}

	// Web push subscription routes (authenticated)
	if authMiddleware != nil && pushHandler != nil {
		pushRoutes := r.Group("/api/push")
		pushRoutes.Use(authMiddleware.AuthRequired())
		{
			pushRoutes.GET("/public-key", pushHandler.PublicKey)
			pushRoutes.POST("/subscribe", pushHandler.Subscribe)
			pushRoutes.POST("/unsubscribe", pushHandler.Unsubscribe)
		}
	}

	uploadGroup := r.Group("/upload")
	uploadGroup.POST("/init", uploadHandler.InitUpload)
	uploadGroup.POST("/presign", uploadHandler.PresignPart)
	uploadGroup.POST("/complete", uploadHandler.CompleteUpload)
	uploadGroup.POST("/abort", uploadHandler.AbortUpload)

	if authMiddleware != nil && searchHandler != nil {
		if secret := os.Getenv("TELEGRAM_SEARCH_SECRET"); len(secret) >= 32 {
			internal := gin.New()
			if err := internal.SetTrustedProxies(nil); err != nil {
				log.Fatalf("invalid internal proxy configuration: %v", err)
			}
			internal.Use(gin.Recovery())
			internal.POST("/internal/telegram/search", middleware.NewRateLimiter(120, time.Minute).Limit(), searchHandler.TelegramSearch(secret))
			internal.POST("/internal/telegram/admin/search", searchHandler.TelegramAdminSearch(secret))
			internalAddr := os.Getenv("INTERNAL_LISTEN_ADDR")
			if internalAddr == "" {
				internalAddr = "127.0.0.1:8081"
			}
			listener, err := net.Listen("tcp", internalAddr)
			if err != nil {
				log.Fatalf("cannot start private search listener: %v", err)
			}
			server := &http.Server{Handler: internal, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 20 * time.Second, WriteTimeout: 20 * time.Second, IdleTimeout: 30 * time.Second}
			go func() {
				if err := server.Serve(listener); err != nil && err != http.ErrServerClosed {
					log.Printf("private search listener stopped: %v", err)
				}
			}()
		}
		pages := r.Group("/search/sessions", authMiddleware.AuthRequired(), middleware.NewRateLimiter(300, time.Minute).Limit())
		pages.GET("/:session", searchHandler.MobilePage)
		pages.DELETE("/:session", searchHandler.MobilePage)
		pages.POST("/:session/continue", searchHandler.MobilePage)
		searchRoutes := r.Group("/search")
		// Rate limit search (100 per minute per IP)
		searchRoutes.Use(authMiddleware.AuthRequired(), middleware.SearchRateLimiter())
		{
			searchRoutes.GET("", searchHandler.Search)
			searchRoutes.POST("", searchHandler.Search)
			searchRoutes.POST("/refine", searchHandler.RefineSearch)
			searchRoutes.GET("/suggest", searchHandler.Suggest)
			searchRoutes.GET("/export-eod", searchHandler.ExportEODReport)
		}
	}

	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}

	log.Printf("Server starting on port %s", port)
	srv := &http.Server{Addr: ":" + port, Handler: r}
	stopping, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	done := make(chan error, 1)
	go func() { done <- srv.ListenAndServe() }()
	select {
	case err := <-done:
		if !errors.Is(err, http.ErrServerClosed) {
			log.Fatalf("Public API listener failed: %v", err)
		}
	case <-stopping.Done():
		ctx, cancel := context.WithTimeout(context.Background(), 65*time.Second)
		defer cancel()
		if err := srv.Shutdown(ctx); err != nil {
			log.Printf("Public API shutdown: %v", err)
		}
	}
}
