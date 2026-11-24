// Command webapi runs the REST API that backs the Next.js web frontend
// (internal/adapters/httpapi), reusing the same Postgres-backed adapters
// and business rules (internal/application.WebUseCase) as cmd/bot's
// Telegram bot. Run this alongside cmd/bot: the bot mints one-time Web UI
// login links (see application.BotUseCase.HandleWebLoginButton) that this
// server exchanges for a JWT (POST /api/v1/auth/exchange).
package main

import (
	"context"
	"log"
	"net/http"
	"os/signal"
	"syscall"
	"time"

	"github.com/alexanderbkl/agentic-smm-bot/internal/adapters/aiagent"
	"github.com/alexanderbkl/agentic-smm-bot/internal/adapters/auth"
	"github.com/alexanderbkl/agentic-smm-bot/internal/adapters/httpapi"
	"github.com/alexanderbkl/agentic-smm-bot/internal/adapters/image"
	"github.com/alexanderbkl/agentic-smm-bot/internal/adapters/jobs"
	"github.com/alexanderbkl/agentic-smm-bot/internal/adapters/linkedinoauth"
	"github.com/alexanderbkl/agentic-smm-bot/internal/adapters/linkpreview"
	"github.com/alexanderbkl/agentic-smm-bot/internal/adapters/llm"
	"github.com/alexanderbkl/agentic-smm-bot/internal/adapters/postgres"
	"github.com/alexanderbkl/agentic-smm-bot/internal/adapters/publisher"
	"github.com/alexanderbkl/agentic-smm-bot/internal/adapters/storage"
	stripeadapter "github.com/alexanderbkl/agentic-smm-bot/internal/adapters/stripe"
	"github.com/alexanderbkl/agentic-smm-bot/internal/adapters/telegram"
	"github.com/alexanderbkl/agentic-smm-bot/internal/adapters/tiktokoauth"
	"github.com/alexanderbkl/agentic-smm-bot/internal/adapters/video"
	"github.com/alexanderbkl/agentic-smm-bot/internal/adapters/videoforge"
	"github.com/alexanderbkl/agentic-smm-bot/internal/application"
	"github.com/alexanderbkl/agentic-smm-bot/internal/infrastructure/config"
	"github.com/alexanderbkl/agentic-smm-bot/internal/infrastructure/i18n"
	"github.com/alexanderbkl/agentic-smm-bot/internal/infrastructure/imagestore"
	"github.com/alexanderbkl/agentic-smm-bot/internal/infrastructure/videostore"
	"github.com/alexanderbkl/agentic-smm-bot/internal/ports"
)

func main() {
	cfg := config.Load()
	if cfg.JWTSecret == "" {
		log.Fatal("JWT_SECRET is required")
	}

	db, err := postgres.NewGormDB(cfg)
	if err != nil {
		log.Fatalf("database connection failed: %v", err)
	}

	imageStore, err := imagestore.NewStore(cfg.ImagesStorageDir)
	if err != nil {
		log.Fatalf("image store failed: %v", err)
	}

	videoStore, err := imagestore.NewStore(cfg.VideosStorageDir)
	if err != nil {
		log.Fatalf("video store failed: %v", err)
	}

	var objectStorage ports.ObjectStorage
	if cfg.S3Bucket != "" {
		s3Storage, err := storage.NewS3Storage(context.Background(), storage.S3Config{
			Bucket:          cfg.S3Bucket,
			Region:          cfg.S3Region,
			Endpoint:        cfg.S3Endpoint,
			PublicBaseURL:   cfg.S3PublicBaseURL,
			AccessKeyID:     cfg.S3AccessKeyID,
			SecretAccessKey: cfg.S3SecretKey,
			UsePathStyle:    cfg.S3UsePathStyle,
		})
		if err != nil {
			log.Fatalf("s3 object storage failed: %v", err)
		}
		objectStorage = s3Storage
	}

	tiktokOAuth := tiktokoauth.NewService(tiktokoauth.Config{
		ClientKey:    cfg.TikTokClientKey,
		ClientSecret: cfg.TikTokClientSecret,
		RedirectURI:  cfg.TikTokRedirectURI,
		StateSecret:  cfg.TikTokStateSecret,
		WebReturnURL: cfg.WebUIBaseURL,
	}, postgres.NewClientRepository(db))
	tiktokPublisher := publisher.NewTikTokAdapter()
	tiktokPublisher.SetTokenRefresher(tiktokOAuth)

	linkedinOAuth := linkedinoauth.NewService(linkedinoauth.Config{
		ClientID:     cfg.LinkedInClientID,
		ClientSecret: cfg.LinkedInClientSecret,
		RedirectURI:  cfg.LinkedInRedirectURI,
		StateSecret:  cfg.LinkedInStateSecret,
		WebReturnURL: cfg.WebUIBaseURL,
	}, postgres.NewClientRepository(db))

	publishers := map[string]ports.SocialPublisher{
		ports.PublisherLinkedIn:  publisher.NewLinkedInAdapter(cfg.LinkedInAPIVersion),
		ports.PublisherInstagram: publisher.NewInstagramAdapter(cfg.InstagramAPIVersion),
		ports.PublisherTikTok:    tiktokPublisher,
	}

	// tg is optional here: it only enables scheduled-post completion
	// notifications (jobs.PublishPostWorker.Telegram), since Telegram is
	// still the only notification channel. Without TELEGRAM_BOT_TOKEN,
	// scheduling still works, it just won't notify the user on
	// success/failure.
	var tg ports.TelegramSender
	botUsername := ""
	if cfg.TelegramBotToken != "" {
		client, err := telegram.NewClient(cfg.TelegramBotToken, cfg.TelegramBotDebug)
		if err != nil {
			log.Fatalf("telegram client failed: %v", err)
		}
		tg = client
		botUsername = client.BotUsername()
	}

	sqlDB, err := db.DB()
	if err != nil {
		log.Fatalf("get sql db from gorm: %v", err)
	}

	publishPostWorker := &jobs.PublishPostWorker{
		Publishers:      publishers,
		PostDrafts:      postgres.NewPostDraftRepository(db),
		GeneratedImages: postgres.NewGeneratedImageRepository(db),
		GeneratedVideos: postgres.NewGeneratedVideoRepository(db),
		Clients:         postgres.NewClientRepository(db),
		Users:           postgres.NewUserRepository(db),
		ObjectStorage:   objectStorage,
		Telegram:        tg,
	}

	videoProjectStore, err := videostore.New(cfg.VideoProjectsStorageDir)
	if err != nil {
		log.Fatalf("video project store failed: %v", err)
	}
	videoStudio := application.NewVideoStudio(
		postgres.NewVideoProjectRepository(db),
		postgres.NewClientRepository(db),
		videoforge.New(videoforge.Config{
			ScriptPath:   cfg.VideoForgeScript,
			PythonBinary: cfg.VideoForgePython,
			WhisperCLI:   cfg.WhisperCLIPath,
			ModelsDir:    cfg.WhisperModelsDir,
			ENModel:      cfg.WhisperENModel,
			MultiModel:   cfg.WhisperMultiModel,
			Threads:      cfg.WhisperThreads,
			FontsDir:     cfg.VideoForgeFontsDir,
		}),
		llm.NewLLMProvider(cfg.LLMProvider),
		nil,
		videoProjectStore,
	)
	videoStudio.MaxUploadBytes = cfg.VideoMaxUploadMB * 1024 * 1024
	videoStudio.SetBilling(postgres.NewAccountRepository(db), postgres.NewUsageRepository(db))
	if runner := llm.NewRefuselessRunner(); runner != nil {
		videoStudio.SetTranslationLLM(runner)
		videoStudio.SetAnalysisLLM(runner)
		log.Printf("video studio: translation and analysis with %s", llm.RefuselessModelLabel())
	}
	if vision, label := llm.NewVideoVisionRunner(cfg.VideoVisionProvider, cfg.VideoVisionModel); vision != nil {
		videoStudio.SetVisionLLM(vision)
		log.Printf("video studio: ranking shorts with vision model %s", label)
	}

	videoWorker := &jobs.ProcessVideoWorker{Process: func(ctx context.Context, projectID int64, finalAttempt bool) error {
		return videoStudio.ProcessProject(ctx, projectID, finalAttempt)
	}}
	riverClient, err := jobs.NewClient(sqlDB, publishPostWorker, videoWorker)
	if err != nil {
		log.Fatalf("river client setup failed: %v", err)
	}
	jobEnqueuer := jobs.NewEnqueuer(riverClient)
	videoStudio.SetJobEnqueuer(jobEnqueuer)

	webUseCase := application.NewWebUseCase(
		postgres.NewUserRepository(db),
		postgres.NewClientRepository(db),
		llm.NewLLMProvider(cfg.LLMProvider),
		postgres.NewPostDraftRepository(db),
		image.NewImageProviders(),
		postgres.NewGeneratedImageRepository(db),
		imageStore,
		video.NewVideoProviders(objectStorage),
		postgres.NewGeneratedVideoRepository(db),
		videoStore,
		publishers,
		objectStorage,
		jobEnqueuer,
		postgres.NewLoginTokenRepository(db),
	)

	webUseCase.SetLLMProviders(llm.NewLLMProviders())
	webUseCase.SetLinkPreviewer(linkpreview.New())
	webUseCase.SetContentSessions(postgres.NewContentSessionRepository(db))
	webUseCase.SetPricingRepository(postgres.NewPricingRepository(db))
	webUseCase.SetReferrals(postgres.NewReferralRepository(db), postgres.NewWithdrawalRepository(db), botUsername)
	webUseCase.SetUsageRepository(postgres.NewUsageRepository(db))
	webUseCase.SetAccounts(postgres.NewAccountRepository(db), cfg.AdminTelegramIDs)
	webUseCase.SetIntegrations(tiktokOAuth, cfg.ContactEmail, cfg.ContactTelegram)
	webUseCase.SetLinkedInOAuth(linkedinOAuth)

	tokens := auth.NewTokenIssuer(cfg.JWTSecret)
	server := httpapi.NewServer(webUseCase, tokens, cfg.WebAPICORSOrigin)
	server.SetVideoStudio(videoStudio)

	// AI console, shared with the Telegram flow so the allowlist and the
	// approval rules are identical from both clients.
	aiTools := aiagent.NewRegistry(aiagent.Config{RepoRoot: "/usr/agentic-smm-bot", ServicePrefix: "smm-"})
	aiConsole := application.NewAIConsole(postgres.NewAIConsoleRepository(db), aiagent.NewClient(), aiTools)
	if len(cfg.AIConsoleTelegramIDs) > 0 {
		aiConsole.SetAllowlist(cfg.AIConsoleTelegramIDs)
	} else {
		aiConsole.SetAllowlist(cfg.AdminTelegramIDs)
	}
	webUseCase.SetAIConsoleWeb(aiConsole)
	server.SetTelegramLogin(cfg.TelegramBotToken)
	server.SetAPITokens(application.NewAPITokenUseCase(postgres.NewAPITokenRepository(db), postgres.NewUserRepository(db)))
	if cfg.StripeSecretKey != "" {
		server.SetBilling(application.NewBilling(
			postgres.NewStripeRepository(db),
			stripeadapter.NewClient(cfg.StripeSecretKey, cfg.StripeWebhookSecret),
			cfg.WebUIBaseURL,
			cfg.StripeCurrency,
		))
	}

	rootMux := http.NewServeMux()
	if tiktokOAuth.Enabled() {
		rootMux.Handle("GET /oauth/tiktok/callback", tiktokOAuth.CallbackHandler(func(st tiktokoauth.State, success bool) {
			if tg == nil {
				return
			}
			key := "client.tiktok_oauth_failed"
			if success {
				key = "client.tiktok_oauth_success"
			}
			if err := tg.SendMessage(st.ChatID, i18n.T(i18n.Normalize(st.Lang), key)); err != nil {
				log.Printf("tiktok oauth notify failed: %v", err)
			}
		}))
	} else {
		log.Printf("TikTok OAuth callback disabled: set TIKTOK_CLIENT_KEY, TIKTOK_CLIENT_SECRET and TIKTOK_REDIRECT_URI")
	}
	if linkedinOAuth.Enabled() {
		rootMux.Handle("GET /oauth/linkedin/callback", linkedinOAuth.CallbackHandler(func(st linkedinoauth.State, success bool) {
			if tg == nil {
				return
			}
			key := "client.linkedin_oauth_failed"
			if success {
				key = "client.linkedin_oauth_success"
			}
			if err := tg.SendMessage(st.ChatID, i18n.T(i18n.Normalize(st.Lang), key)); err != nil {
				log.Printf("linkedin oauth notify failed: %v", err)
			}
		}))
	} else {
		log.Printf("LinkedIn OAuth callback disabled: set LINKEDIN_CLIENT_ID, LINKEDIN_CLIENT_SECRET and LINKEDIN_REDIRECT_URI")
	}
	rootMux.Handle("/", server.Handler())

	httpServer := &http.Server{
		Addr:              ":" + cfg.WebAPIPort,
		Handler:           rootMux,
		ReadHeaderTimeout: 10 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	if riverClient != nil {
		if err := riverClient.Start(ctx); err != nil {
			log.Fatalf("river client start failed: %v", err)
		}
		defer func() {
			shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			_ = riverClient.Stop(shutdownCtx)
		}()
	}

	// Video Studio safety net. A worker that is OOM-killed or restarted mid
	// render never gets to write a terminal status, and River has by then
	// discarded the job, so the project sits at "processing" forever. Reap
	// those rows on boot and then every few minutes. Abandoned resumable
	// uploads are pruned on the same schedule.
	go func() {
		reap := func() {
			reapCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			if n, err := videoStudio.ReconcileOrphans(reapCtx); err != nil {
				log.Printf("video studio: reconcile orphaned projects: %v", err)
			} else if n > 0 {
				log.Printf("video studio: marked %d orphaned project(s) as failed", n)
			}
			if n, err := videoStudio.PruneStaleUploads(application.VideoUploadTTL); err != nil {
				log.Printf("video studio: prune stale uploads: %v", err)
			} else if n > 0 {
				log.Printf("video studio: removed %d abandoned upload(s)", n)
			}
		}
		reap()
		ticker := time.NewTicker(5 * time.Minute)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				reap()
			}
		}
	}()

	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = httpServer.Shutdown(shutdownCtx)
	}()

	log.Printf("webapi listening on %s", httpServer.Addr)
	if err := httpServer.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		log.Fatalf("webapi server failed: %v", err)
	}
}
