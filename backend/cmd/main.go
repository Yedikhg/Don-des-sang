package main

import (
	"context"
	"log"
	"os"
	"strings"
	"time"

	"urgence-sang/internal/auth"
	"urgence-sang/internal/config"
	"urgence-sang/internal/database"
	"urgence-sang/internal/handlers"
	"urgence-sang/internal/models"

	"github.com/gofiber/fiber/v2"
	"github.com/gofiber/fiber/v2/middleware/cors"
	"github.com/gofiber/fiber/v2/middleware/limiter"
	"github.com/gofiber/fiber/v2/middleware/logger"
	"github.com/gofiber/fiber/v2/middleware/recover"
)

func main() {
	config.Load()
	if err := config.ValidateJWT(); err != nil {
		log.Fatal(err)
	}

	if name := os.Getenv("DATABASE_NAME"); name != "" {
		ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
		dsn, err := database.Initialize(ctx, config.App.DatabaseURL, name)
		cancel()
		if err != nil {
			log.Fatalf("Database initialization failed: %v", err)
		}
		config.App.DatabaseURL = dsn
		log.Println("Application database initialized")
	} else if strings.EqualFold(os.Getenv("DATABASE_AUTO_MIGRATE"), "true") {
		ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
		err := database.InitializeExisting(ctx, config.App.DatabaseURL)
		cancel()
		if err != nil {
			log.Fatalf("Dedicated database initialization failed: %v", err)
		}
		log.Println("Dedicated application database initialized")
	}

	if config.App.DatabaseURL != "" {
		if err := database.Connect(config.App.DatabaseURL); err != nil {
			log.Printf("⚠️  Database not connected: %v", err)
		}
	} else {
		log.Println("⚠️  DATABASE_URL not set — running without database (set it in .env)")
	}

	app := fiber.New(fiber.Config{
		AppName:      "Urgence-Sang API v1",
		ErrorHandler: customErrorHandler,
		BodyLimit:    int(config.App.MaxUploadSize + 1024*1024),
	})

	app.Use(recover.New())
	app.Use(logger.New(logger.Config{
		Format: "[${time}] ${status} ${method} ${path} ${latency}\n",
	}))
	// Autoriser les interfaces déployées et le développement local.
	app.Use(cors.New(cors.Config{
		AllowOrigins:     "https://urgence-sang-web.onrender.com,https://blood-emergency-azure.vercel.app,https://blood-emergency-yedikhgs-projects.vercel.app,https://blood-emergency-git-main-yedikhgs-projects.vercel.app,https://don-des-sang.vercel.app,https://don-des-sang-git-main-yedikhgs-projects.vercel.app,http://localhost:5173",
		AllowHeaders:     "Origin, Content-Type, Accept, Authorization",
		AllowMethods:     "GET, POST, PUT, PATCH, DELETE, OPTIONS",
		AllowCredentials: false,
	}))

	app.Get("/health", func(c *fiber.Ctx) error {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		status := "ok"
		code := fiber.StatusOK
		dbStatus := "connected"
		if !database.Ready(ctx) {
			status = "degraded"
			code = fiber.StatusServiceUnavailable
			dbStatus = "not connected"
		}
		return c.Status(code).JSON(fiber.Map{
			"status":   status,
			"service":  "urgence-sang-api",
			"version":  "1.0.0",
			"database": dbStatus,
		})
	})

	// Guard: return 503 on all /api routes if DB is not connected
	api := app.Group("/api/v1", func(c *fiber.Ctx) error {
		if database.DB == nil {
			return c.Status(fiber.StatusServiceUnavailable).JSON(fiber.Map{
				"success": false,
				"error":   "Database not connected. Configure DATABASE_URL in your .env file.",
			})
		}
		return c.Next()
	})
	registerRoutes(api)

	log.Printf("🩸 Urgence-Sang API running on port %s", config.App.Port)
	log.Fatal(app.Listen(":" + config.App.Port))
}

func registerRoutes(api fiber.Router) {
	authH := handlers.NewAuthHandler()
	hospH := handlers.NewHospitalHandler()
	donorH := handlers.NewDonorHandler()
	adminH := handlers.NewAdminHandler()
	filesH := handlers.NewFileHandler()
	api.Get("/files/alert-videos/:name", auth.RequireAuth, filesH.Video)
	api.Get("/files/licenses/:name", auth.RequireAuth, filesH.License)

	// ── Auth (public) ─────────────────────────────────────────────────────────
	a := api.Group("/auth")
	authLimit := limiter.New(limiter.Config{Max: 30, Expiration: time.Minute, LimitReached: func(c *fiber.Ctx) error {
		return c.Status(429).JSON(fiber.Map{"success": false, "error": "Too many authentication requests; retry later"})
	}})
	a.Post("/register", authLimit, authH.Register)
	a.Post("/login", authLimit, authH.Login)
	a.Get("/me", auth.RequireAuth, authH.Me)

	// ── Hospitals (hospital role required) ────────────────────────────────────
	h := api.Group("/hospitals", auth.RequireAuth, auth.RequireRole(models.RoleHospital))
	h.Post("/alerts", hospH.CreateAlert)
	h.Get("/stats", hospH.Stats)
	h.Get("/alerts", hospH.MyAlerts)
	h.Get("/alerts/:id/status", hospH.AlertStatus)
	h.Patch("/alerts/:id/complete", hospH.CompleteAlert)
	h.Patch("/alerts/:id/cancel", hospH.CancelAlert)
	h.Get("/verification", hospH.Verification)
	h.Post("/verification/resubmit", hospH.ResubmitVerification)
	h.Post("/verify-donor", hospH.VerifyDonor)

	// ── Donors (donor role required) ──────────────────────────────────────────
	d := api.Group("/donors", auth.RequireAuth, auth.RequireRole(models.RoleDonor))
	d.Get("/nearby-alerts", donorH.NearbyAlerts)
	d.Get("/active-response", donorH.ActiveResponse)
	d.Get("/alerts/:id", donorH.GetAlert)
	d.Patch("/status", donorH.UpdateStatus)
	d.Patch("/location", donorH.UpdateLocation)
	d.Post("/respond", donorH.RespondToAlert)
	d.Get("/history", donorH.History)
	d.Get("/stats", donorH.Stats)

	// ── Admin (admin role required) ───────────────────────────────────────────
	adm := api.Group("/admin", auth.RequireAuth, auth.RequireRole(models.RoleAdmin))
	adm.Get("/pending-hospitals", adminH.PendingHospitals)
	adm.Get("/hospitals", adminH.Hospitals)
	adm.Patch("/hospitals/:id/review", adminH.ReviewHospital)
	adm.Patch("/verify-hospital/:id", adminH.VerifyHospital)
	adm.Get("/stats", adminH.Stats)
	adm.Get("/alerts", adminH.AllAlerts)
	adm.Get("/impact", adminH.ImpactReport)
}

func customErrorHandler(c *fiber.Ctx, err error) error {
	log.Printf("SERVER ERROR [%s]: %v", c.Path(), err)
	code := fiber.StatusInternalServerError
	if e, ok := err.(*fiber.Error); ok {
		code = e.Code
	}
	message := err.Error()
	if code >= 500 {
		message = "Internal server error"
	}
	return c.Status(code).JSON(fiber.Map{"success": false, "error": message})
}
