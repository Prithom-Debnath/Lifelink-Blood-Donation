package routes

import (
	"os"

	"lifelink/internal/config"
	"lifelink/internal/handlers"
	"lifelink/internal/middleware"
	"lifelink/internal/notifications"
	"lifelink/internal/repositories"

	"github.com/gin-gonic/gin"
)

// SetupRouter initializes the Gin engine, attaches middleware, and registers all API routes.
func SetupRouter(
	cfg *config.Config,
	donorRepo repositories.DonorRepository,
	requestRepo repositories.BloodRequestRepository,
	userRepo repositories.UserRepository,
) *gin.Engine {
	// Set Gin mode based on the environment configuration
	if cfg.AppEnv == "production" {
		gin.SetMode(gin.ReleaseMode)
	} else {
		gin.SetMode(gin.DebugMode)
	}

	// gin.Default() comes with standard Logger and Recovery middleware
	router := gin.Default()

	// Locate and serve web frontend assets
	webDir := ""
	if _, err := os.Stat("web/index.html"); err == nil {
		webDir = "web"
	} else if _, err := os.Stat("../../web/index.html"); err == nil {
		webDir = "../../web"
	}

	if webDir != "" {
		router.StaticFile("/", webDir+"/index.html")
		router.Static("/static", webDir)
	}

	// API route group with consistent /api prefix
	api := router.Group("/api")
	authRequired := middleware.AuthMiddleware(cfg.JWTSecret)
	{
		api.GET("/health", handlers.HealthCheck)

		// Live network statistics endpoint
		statsHandler := handlers.NewStatsHandler(donorRepo, requestRepo)
		api.GET("/stats", statsHandler.GetStats)

		// Register user authentication and profile endpoints if a repository is provided
		if userRepo != nil {
			authHandler := handlers.NewAuthHandler(userRepo, cfg).WithCleanupRepos(donorRepo, requestRepo)
			auth := api.Group("/auth")
			{
				auth.POST("/register", authHandler.Register)
				auth.POST("/login", authHandler.Login)
				auth.GET("/me", middleware.AuthMiddleware(cfg.JWTSecret), authHandler.GetMe)
				auth.PUT("/me", middleware.AuthMiddleware(cfg.JWTSecret), authHandler.UpdateMe)
				auth.DELETE("/me", middleware.AuthMiddleware(cfg.JWTSecret), authHandler.DeleteMe)
			}
		}

		// Register donor endpoints if a repository is provided
		if donorRepo != nil {
			donorHandler := handlers.NewDonorHandler(donorRepo, userRepo)
			api.POST("/donors", authRequired, donorHandler.CreateDonor)
			api.GET("/donors", donorHandler.ListDonors)
			api.GET("/donors/mine", authRequired, donorHandler.ListMyDonors)
			api.PUT("/donors/mine", authRequired, donorHandler.SetMyDonorAvailability)
			api.GET("/donors/:id", donorHandler.GetDonorByID)
			api.PUT("/donors/:id", authRequired, donorHandler.UpdateDonor)
			api.POST("/donors/:id/donations", authRequired, donorHandler.RecordDonation)
			api.DELETE("/donors/:id", authRequired, donorHandler.DeleteDonor)

			// Register donor matching endpoint
			matchHandler := handlers.NewMatchHandler(donorRepo)
			api.GET("/matches", matchHandler.FindMatches)
		}

		// Register blood request endpoints if a repository is provided
		if requestRepo != nil {
			emailNotifier := notifications.NewEmailNotifier(notifications.SMTPConfig{
				Host:     cfg.SMTPHost,
				Port:     cfg.SMTPPort,
				Username: cfg.SMTPUsername,
				Password: cfg.SMTPPassword,
				From:     cfg.SMTPFrom,
			})
			requestHandler := handlers.NewBloodRequestHandler(requestRepo, donorRepo, emailNotifier).WithUserRepo(userRepo)
			api.POST("/requests", authRequired, requestHandler.CreateBloodRequest)
			api.GET("/requests", requestHandler.ListBloodRequests)
			api.GET("/requests/mine", authRequired, requestHandler.ListMyBloodRequests)
			api.GET("/requests/:id", requestHandler.GetBloodRequestByID)
			api.PUT("/requests/:id", authRequired, requestHandler.UpdateBloodRequest)
			api.PATCH("/requests/:id/status", authRequired, requestHandler.UpdateBloodRequestStatus)
			api.POST("/requests/:id/offers", authRequired, requestHandler.OfferToDonate)
			api.DELETE("/requests/:id", authRequired, requestHandler.DeleteBloodRequest)
		}
	}

	return router
}
