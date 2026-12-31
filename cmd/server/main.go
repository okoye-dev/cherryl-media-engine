package main

import (
	"context"
	"log"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/okoye-dev/cherryl-media-engine/internal/auth"
	"github.com/okoye-dev/cherryl-media-engine/internal/config"
	"github.com/okoye-dev/cherryl-media-engine/internal/handlers"
	"github.com/okoye-dev/cherryl-media-engine/internal/migrate"
	"github.com/okoye-dev/cherryl-media-engine/internal/services"
	"github.com/okoye-dev/cherryl-media-engine/internal/storage"
	"github.com/okoye-dev/cherryl-media-engine/internal/store"
)

func isAllowedOrigin(origin string) bool {
	if origin == "" {
		return false
	}
	u, err := url.Parse(origin)
	if err != nil {
		return false
	}
	hostname := strings.ToLower(u.Hostname())
	return hostname == "localhost" ||
		hostname == "127.0.0.1" ||
		strings.HasSuffix(hostname, ".local") ||
		strings.HasSuffix(hostname, "cherrylmedia.com") ||
		strings.HasSuffix(hostname, "vercel.app") ||
		strings.HasSuffix(hostname, "onrender.com")
}

func securityMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// 1. Security Response Headers
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "SAMEORIGIN")
		w.Header().Set("Referrer-Policy", "strict-origin-when-cross-origin")
		w.Header().Set("X-XSS-Protection", "1; mode=block")
		w.Header().Set("Permissions-Policy", "camera=(), microphone=(), geolocation=()")

		// 2. Strict CORS with origin verification
		origin := r.Header.Get("Origin")
		if origin != "" && isAllowedOrigin(origin) {
			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Set("Access-Control-Allow-Credentials", "true")
			w.Header().Set("Vary", "Origin")
		} else {
			w.Header().Set("Access-Control-Allow-Origin", "*")
		}
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
		w.Header().Set("Access-Control-Expose-Headers", "X-Total-Count, X-Page, X-Page-Size, X-Total-Pages")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization, X-Requested-With, Range")

		// 3. Preflight fast response
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}

		next.ServeHTTP(w, r)
	})
}

func main() {
	cfg := config.Load()

	// S3 Storage setup (S3, Cloudflare R2, MinIO)
	s3Storage, err := storage.NewS3Storage(&cfg.S3)
	if err != nil {
		log.Fatalf("failed to initialize S3 storage: %v", err)
	}

	// Database setup (PostgreSQL / Supabase)
	var articleStore store.ArticleStore
	var uploadStore store.UploadStore
	var userStore store.UserStore
	var settingsStore store.SettingsStore
	var sectionStore store.SectionStore
	var subscriberStore store.SubscriberStore
	var publicationStore store.PublicationStore

	if cfg.Database.URL != "" {
		ctx := context.Background()
		pool, err := store.NewPool(ctx, cfg.Database.URL)
		if err != nil {
			log.Fatalf("failed to connect to postgres: %v", err)
		}
		defer pool.Close()

		if err := pool.Ping(ctx); err != nil {
			log.Fatalf("failed to ping postgres: %v", err)
		}
		log.Println("connected to PostgreSQL successfully")

		if err := migrate.Run(ctx, pool); err != nil {
			log.Fatalf("migration failed: %v", err)
		}

		pg := store.NewPGStore(pool)
		articleStore = pg
		uploadStore = pg
		userStore = pg
		settingsStore = pg
		sectionStore = pg
		subscriberStore = pg
		publicationStore = pg
	} else {
		mem := store.NewMemoryStore()
		articleStore = mem
		uploadStore = mem
		userStore = mem
		settingsStore = mem
		sectionStore = mem
		subscriberStore = mem
		publicationStore = mem
	}

	// Initialize Auth Verifier (supports local HMAC and Supabase ECC JWKS)
	verifier := auth.InitDefaultVerifier(cfg.JWTSecret, cfg.Supabase.JWKSURL)
	if cfg.Supabase.KeyID != "" && cfg.Supabase.PublicKeyX != "" && cfg.Supabase.PublicKeyY != "" {
		if err := verifier.RegisterECKey(cfg.Supabase.KeyID, cfg.Supabase.PublicKeyX, cfg.Supabase.PublicKeyY); err != nil {
			log.Printf("Warning: failed to register Supabase EC public key: %v", err)
		} else {
			log.Printf("Supabase ECC Auth registered: kid=%s", cfg.Supabase.KeyID)
		}
	}
	if cfg.Supabase.JWKSURL != "" {
		go func() {
			if err := verifier.FetchJWKS(); err != nil {
				log.Printf("JWKS discovery initial sync note: %v", err)
			}
		}()
	}

	// Domain & Application Services layer (Dependency Injection)
	mediaResolver := services.NewMediaResolver(s3Storage)
	articleService := services.NewArticleService(articleStore, mediaResolver)
	sectionService := services.NewSectionService(sectionStore, articleStore, mediaResolver)
	settingsService := services.NewSettingsService(settingsStore)

	// The admin account comes from ADMIN_EMAIL and ADMIN_PASSWORD (set both on the host).
	if changed, err := auth.EnsureAdmin(context.Background(), userStore, cfg.AdminEmail, cfg.AdminPassword); err != nil {
		log.Printf("Warning: admin account not set up: %v", err)
	} else if changed {
		log.Printf("Admin account ready: %s", cfg.AdminEmail)
	} else if cfg.AdminEmail == "" || cfg.AdminPassword == "" {
		log.Println("ADMIN_EMAIL / ADMIN_PASSWORD not set: no admin account is created or changed on this start.")
	}
	if cfg.JWTSecret == "" && !cfg.Supabase.IsAuthEnabled() {
		log.Println("Warning: JWT_SECRET is empty, so nobody can sign in. Set JWT_SECRET on the host.")
	}

	// Anything that changes data or shows private data goes through admin(). Reading published
	// content stays public, because the website needs it.
	admin := func(h http.HandlerFunc) http.HandlerFunc { return auth.RequireAdmin(cfg.JWTSecret, h) }
	isAdmin := func(r *http.Request) bool { return auth.IsAdmin(r, cfg.JWTSecret) }

	mux := http.NewServeMux()
	articleHandler := handlers.NewArticleHandlerWithService(articleService).WithAdminCheck(isAdmin)
	uploadHandler := handlers.NewUploadHandler(s3Storage, uploadStore)
	authHandler := handlers.NewAuthHandler(userStore, cfg.JWTSecret, cfg.Supabase)
	settingsHandler := handlers.NewSettingsHandlerWithService(settingsService)
	sectionsHandler := handlers.NewSectionsHandlerWithService(sectionService).WithAdminCheck(isAdmin)
	subscriberHandler := handlers.NewSubscriberHandler(subscriberStore)

	// Authentication routes
	mux.HandleFunc("POST /api/auth/login", authHandler.Login)
	mux.HandleFunc("POST /api/auth/logout", authHandler.Logout)
	mux.HandleFunc("GET /api/auth/me", authHandler.Me)

	// Article routes
	mux.HandleFunc("GET /api/articles/check-slug", admin(articleHandler.CheckSlug))
	mux.HandleFunc("GET /api/tags", articleHandler.ListTags)
	mux.HandleFunc("GET /api/articles/featured", articleHandler.GetFeatured)
	mux.HandleFunc("POST /api/articles/{id}/featured", admin(articleHandler.SetFeatured))
	mux.HandleFunc("PUT /api/articles/{id}/featured", admin(articleHandler.SetFeatured))
	mux.HandleFunc("GET /api/curation/search", admin(articleHandler.SearchCurated))
	mux.HandleFunc("GET /api/articles", articleHandler.ListArticles)
	mux.HandleFunc("GET /api/articles/", articleHandler.GetArticle)
	mux.HandleFunc("POST /api/articles", admin(articleHandler.SaveArticle))
	mux.HandleFunc("PATCH /api/articles/{id}", admin(articleHandler.PatchArticle))
	mux.HandleFunc("POST /api/articles/{id}/publish", admin(articleHandler.PublishArticle))
	mux.HandleFunc("PUT /api/articles/{id}/publish", admin(articleHandler.PublishArticle))
	mux.HandleFunc("GET /api/links/resolve", admin(articleHandler.ResolveLink))

	// Posts that a person makes by hand on X and LinkedIn
	publicationHandler := handlers.NewPublicationHandler(articleService, publicationStore)
	mux.HandleFunc("GET /api/publications", admin(publicationHandler.Status))
	mux.HandleFunc("GET /api/articles/{id}/publications", admin(publicationHandler.List))
	mux.HandleFunc("PUT /api/articles/{id}/publications/{channel}", admin(publicationHandler.Mark))
	mux.HandleFunc("DELETE /api/articles/{id}/publications/{channel}", admin(publicationHandler.Unmark))

	// Notification subscribers routes
	mux.HandleFunc("GET /api/subscribers", admin(subscriberHandler.ListSubscribers))
	mux.HandleFunc("POST /api/subscribers", subscriberHandler.AddSubscriber)
	mux.HandleFunc("DELETE /api/subscribers", admin(subscriberHandler.RemoveSubscriber))
	mux.HandleFunc("GET /api/subscribers/dispatches", admin(subscriberHandler.ListDispatches))

	// Curated layout sections routes
	mux.HandleFunc("GET /api/sections", sectionsHandler.GetSections)
	mux.HandleFunc("GET /api/sections/", sectionsHandler.GetSectionByKey)
	mux.HandleFunc("POST /api/sections", admin(sectionsHandler.UpdateSections))
	mux.HandleFunc("PUT /api/sections", admin(sectionsHandler.UpdateSections))

	// Site settings & configurable copy routes
	mux.HandleFunc("GET /api/settings", settingsHandler.GetSettings)
	mux.HandleFunc("POST /api/settings", admin(settingsHandler.UpdateSettings))
	mux.HandleFunc("PUT /api/settings", admin(settingsHandler.UpdateSettings))
	mux.HandleFunc("PUT /api/settings/editorial-copy", admin(settingsHandler.SaveEditorialCopy))
	mux.HandleFunc("PATCH /api/settings/editorial-copy", admin(settingsHandler.PatchEditorialCopy))
	mux.HandleFunc("POST /api/settings/editorial-copy", admin(settingsHandler.SaveEditorialCopy))

	// AI discovery candidates and sources routes
	mux.HandleFunc("GET /api/candidates", admin(articleHandler.ListCandidates))
	mux.HandleFunc("GET /api/candidates/", admin(articleHandler.GetCandidate))
	mux.HandleFunc("GET /api/sources", admin(articleHandler.ListSources))

	// Presigned S3 upload & confirm landing routes
	mux.HandleFunc("POST /api/uploads/presign", admin(uploadHandler.PresignUpload))
	mux.HandleFunc("POST /api/uploads/confirm", admin(uploadHandler.ConfirmUpload))
	mux.HandleFunc("POST /api/files/presign-upload", admin(uploadHandler.PresignUpload))
	mux.HandleFunc("PUT /api/uploads/direct", admin(uploadHandler.DirectUpload))
	mux.HandleFunc("POST /api/uploads/direct", admin(uploadHandler.DirectUpload))

	// Local uploaded files static server (fallback)
	_ = os.MkdirAll("./uploads", 0755)
	mux.Handle("GET /uploads/", http.StripPrefix("/uploads/", http.FileServer(http.Dir("./uploads"))))

	// Health check
	mux.HandleFunc("GET /api/health", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		status := map[string]any{
			"status":   "online",
			"service":  "cherryl-media-engine",
			"s3":       s3Storage.IsConfigured(),
			"database": cfg.Database.URL != "",
		}
		_, _ = w.Write([]byte(`{"status":"online","service":"cherryl-media-engine"}`))
		_ = status
	})

	server := &http.Server{
		Addr:              ":" + cfg.Port,
		Handler:           securityMiddleware(mux),
		ReadTimeout:       15 * time.Second,
		ReadHeaderTimeout: 10 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	log.Printf("Cherryl Media Engine running on http://localhost:%s\n", cfg.Port)
	if err := server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		log.Fatalf("Server failed: %v", err)
	}
}
