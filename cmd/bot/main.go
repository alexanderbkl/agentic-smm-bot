package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"os/signal"
	"strings"
	"sync"
	"syscall"
	"time"
	_ "time/tzdata" // embed zone data so timezones resolve on minimal hosts

	"github.com/alexanderbkl/agentic-smm-bot/internal/adapters/aiagent"
	"github.com/alexanderbkl/agentic-smm-bot/internal/adapters/image"
	"github.com/alexanderbkl/agentic-smm-bot/internal/adapters/jobs"
	"github.com/alexanderbkl/agentic-smm-bot/internal/adapters/linkedinoauth"
	"github.com/alexanderbkl/agentic-smm-bot/internal/adapters/linkpreview"
	"github.com/alexanderbkl/agentic-smm-bot/internal/adapters/llm"
	"github.com/alexanderbkl/agentic-smm-bot/internal/adapters/postgres"
	"github.com/alexanderbkl/agentic-smm-bot/internal/adapters/publisher"
	"github.com/alexanderbkl/agentic-smm-bot/internal/adapters/storage"
	"github.com/alexanderbkl/agentic-smm-bot/internal/adapters/telegram"
	"github.com/alexanderbkl/agentic-smm-bot/internal/adapters/tiktokoauth"
	"github.com/alexanderbkl/agentic-smm-bot/internal/adapters/video"
	"github.com/alexanderbkl/agentic-smm-bot/internal/adapters/videoforge"
	"github.com/alexanderbkl/agentic-smm-bot/internal/application"
	"github.com/alexanderbkl/agentic-smm-bot/internal/domain"
	"github.com/alexanderbkl/agentic-smm-bot/internal/infrastructure/config"
	"github.com/alexanderbkl/agentic-smm-bot/internal/infrastructure/imagestore"
	"github.com/alexanderbkl/agentic-smm-bot/internal/infrastructure/videostore"
	"github.com/alexanderbkl/agentic-smm-bot/internal/ports"
	tgbotapi "github.com/go-telegram-bot-api/telegram-bot-api/v5"
)

func main() {
	cfg := config.Load()
	if cfg.TelegramBotToken == "" {
		log.Fatal("TELEGRAM_BOT_TOKEN is required")
	}

	db, err := postgres.NewGormDB(cfg)
	if err != nil {
		log.Fatalf("database connection failed: %v", err)
	}

	tg, err := telegram.NewClient(cfg.TelegramBotToken, cfg.TelegramBotDebug)
	if err != nil {
		log.Fatalf("telegram client failed: %v", err)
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

	socialPublisher := publisher.NewInstagramAdapter(cfg.InstagramAPIVersion)
	tiktokPublisher := publisher.NewTikTokAdapter()
	tiktokOAuth := tiktokoauth.NewService(tiktokoauth.Config{
		ClientKey:    cfg.TikTokClientKey,
		ClientSecret: cfg.TikTokClientSecret,
		RedirectURI:  cfg.TikTokRedirectURI,
		StateSecret:  cfg.TikTokStateSecret,
	}, postgres.NewClientRepository(db))
	tiktokPublisher.SetTokenRefresher(tiktokOAuth)
	linkedinOAuth := linkedinoauth.NewService(linkedinoauth.Config{
		ClientID:     cfg.LinkedInClientID,
		ClientSecret: cfg.LinkedInClientSecret,
		RedirectURI:  cfg.LinkedInRedirectURI,
		StateSecret:  cfg.LinkedInStateSecret,
	}, postgres.NewClientRepository(db))
	publishers := map[string]ports.SocialPublisher{
		ports.PublisherInstagram: socialPublisher,
		ports.PublisherTikTok:    tiktokPublisher,
		ports.PublisherLinkedIn:  publisher.NewLinkedInAdapter(cfg.LinkedInAPIVersion),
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

	riverClient, err := jobs.NewClient(sqlDB, publishPostWorker, nil)
	if err != nil {
		log.Fatalf("river client setup failed: %v", err)
	}
	jobEnqueuer := jobs.NewEnqueuer(riverClient)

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
		jobEnqueuer,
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

	imageDisplayName := cfg.DisplayImageProviderName
	if imageDisplayName == "" {
		imageDisplayName = application.FormatImageModelName(cfg.ImageModel)
	}

	useCase := application.NewBotUseCase(
		tg,
		postgres.NewHealthRepository(db),
		postgres.NewUserRepository(db),
		postgres.NewUserMessageRepository(db),
		postgres.NewClientRepository(db),
		llm.NewLLMProvider(cfg.LLMProvider),
		postgres.NewPostDraftRepository(db),
		image.NewImageProviders(),
		imageDisplayName,
		postgres.NewGeneratedImageRepository(db),
		imageStore,
		video.NewVideoProviders(objectStorage),
		postgres.NewGeneratedVideoRepository(db),
		videoStore,
		publishers,
		objectStorage,
		jobEnqueuer,
		postgres.NewLoginTokenRepository(db),
		cfg.WebUIBaseURL,
	)
	if cfg.WebUIBaseURL == "" {
		log.Println("WARNING: WEB_UI_BASE_URL is empty; /weblogin will reply \"not configured\"")
	} else {
		log.Printf("web login links will use base URL %q", cfg.WebUIBaseURL)
	}
	useCase.SetVideoStudio(videoStudio)

	// AI console: a chat with an agent that can inspect and operate this
	// server. Read-only tools run immediately; anything mutating is parked
	// until the owner taps Approve. The allowlist is separate from the admin
	// role: admin means "manage users and credit", not "run commands".
	aiTools := aiagent.NewRegistry(aiagent.Config{
		RepoRoot:      "/usr/agentic-smm-bot",
		ServicePrefix: "smm-",
	})
	aiConsole := application.NewAIConsole(postgres.NewAIConsoleRepository(db), aiagent.NewClient(), aiTools)
	if len(cfg.AIConsoleTelegramIDs) > 0 {
		aiConsole.SetAllowlist(cfg.AIConsoleTelegramIDs)
	} else {
		aiConsole.SetAllowlist(cfg.AdminTelegramIDs)
	}
	useCase.SetAIConsole(aiConsole)
	if aiConsole.Enabled() && len(cfg.AIConsoleTelegramIDs) == 0 && len(cfg.AdminTelegramIDs) == 0 {
		log.Printf("ai console: model is configured but the allowlist is empty (set AI_CONSOLE_TELEGRAM_IDS), so nobody can use it")
	} else {
		log.Printf("ai console: enabled=%t allowlist=%d model=%s key=%s",
			aiConsole.Enabled(), len(cfg.AIConsoleTelegramIDs), aiConsole.Model(), aiConsole.Provider())
	}
	useCase.SetLLMProviders(llm.NewLLMProviders())
	useCase.SetLinkPreviewer(linkpreview.New())
	useCase.SetTikTokOAuth(tiktokOAuth)
	useCase.SetLinkedInOAuth(linkedinOAuth)
	if tiktokOAuth.Enabled() {
		notifier := &tiktokoauth.ExpiryNotifier{
			Store: postgres.NewClientRepository(db),
			Users: postgres.NewUserRepository(db),
			TG:    tg,
		}
		go notifier.Run(context.Background())
	}
	useCase.SetContact(cfg.ContactEmail, cfg.ContactTelegram)
	useCase.SetUsageRepository(postgres.NewUsageRepository(db))
	useCase.SetReferralRepository(postgres.NewReferralRepository(db), tg.BotUsername())
	useCase.SetPricingRepository(postgres.NewPricingRepository(db))
	useCase.SetSupportRepository(postgres.NewSupportRepository(db))
	useCase.SetWithdrawalRepository(postgres.NewWithdrawalRepository(db))
	useCase.SetAccounts(postgres.NewAccountRepository(db), cfg.AdminTelegramIDs)

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	if riverClient != nil {
		if err := riverClient.Start(ctx); err != nil {
			log.Fatalf("river client start failed: %v", err)
		}
		defer func() {
			// Use a background context for Stop since ctx may already be
			// cancelled by the shutdown signal that triggered this defer.
			stopCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			if err := riverClient.Stop(stopCtx); err != nil {
				log.Printf("river client stop failed: %v", err)
			}
		}()
	}

	updates := tg.Updates()

	// Handlers used to run inline in this loop, so one user's post
	// generation, image render or 20 MB upload download stalled every other
	// user's messages until it finished. Each update now runs on a bounded
	// worker pool, and a per-chat mutex keeps one chat's updates in order
	// (a wizard's steps must not overtake each other).
	var (
		chatLocks sync.Map
		slots     = make(chan struct{}, botUpdateConcurrency)
	)

	for update := range updates {
		key := updateChatKey(update)
		slots <- struct{}{}
		go func(update tgbotapi.Update, key int64) {
			defer func() { <-slots }()
			if key != 0 {
				mu, _ := chatLocks.LoadOrStore(key, &sync.Mutex{})
				lock := mu.(*sync.Mutex)
				lock.Lock()
				defer lock.Unlock()
			}
			handleUpdate(useCase, update)
		}(update, key)
	}
}

// botUpdateConcurrency bounds how many Telegram updates are handled at once.
// Generous enough that a slow media job never blocks a plain /start, small
// enough that a burst cannot exhaust file descriptors or the DB pool.
const botUpdateConcurrency = 16

// updateChatKey returns the chat an update belongs to, so updates from the
// same chat are handled one at a time. 0 means "no ordering needed".
func updateChatKey(u tgbotapi.Update) int64 {
	if u.CallbackQuery != nil && u.CallbackQuery.Message != nil {
		return u.CallbackQuery.Message.Chat.ID
	}
	if u.Message != nil {
		return u.Message.Chat.ID
	}
	if u.PreCheckoutQuery != nil && u.PreCheckoutQuery.From != nil {
		return u.PreCheckoutQuery.From.ID
	}
	return 0
}

// handleUpdate dispatches a single Telegram update to its handler.
func handleUpdate(useCase *application.BotUseCase, update tgbotapi.Update) {
	if pc := update.PreCheckoutQuery; pc != nil {
		if err := useCase.HandlePreCheckout(context.Background(), pc.ID, toTelegramUser(pc.From), pc.Currency, pc.TotalAmount, pc.InvoicePayload); err != nil {
			log.Printf("handle pre-checkout failed: %v", err)
		}
		return
	}
	if update.CallbackQuery != nil {
		handleCallbackQuery(useCase, update.CallbackQuery)
		return
	}

	if update.Message == nil {
		return
	}

	if sp := update.Message.SuccessfulPayment; sp != nil && update.Message.From != nil {
		if err := useCase.HandleSuccessfulPayment(context.Background(), update.Message.Chat.ID, toTelegramUser(update.Message.From), sp.Currency, sp.TotalAmount, sp.InvoicePayload, sp.TelegramPaymentChargeID); err != nil {
			log.Printf("handle successful payment failed: %v", err)
		}
		return
	}

	storeMessage(useCase, update)

	if len(update.Message.Photo) > 0 {
		handlePhotoMessage(useCase, update.Message)
		return
	}
	if update.Message.Video != nil {
		handleVideoMessage(useCase, update.Message)
		return
	}
	if update.Message.Document != nil {
		handleDocumentMessage(useCase, update.Message)
		return
	}

	from := update.Message.From
	text := update.Message.Text

	switch {
	case strings.EqualFold(text, "/start"), strings.HasPrefix(strings.ToLower(text), "/start "):
		if from == nil {
			log.Printf("handle /start failed: missing sender info")
			return
		}

		if err := useCase.HandleStart(context.Background(), update.Message.Chat.ID, toTelegramUser(from), update.Message.CommandArguments()); err != nil {
			log.Printf("handle /start failed: %v", err)
		}
	case strings.EqualFold(text, "/language"), application.MatchesMenuButton(text, application.MenuKeyLanguage):
		if from == nil {
			log.Printf("handle language failed: missing sender info")
			return
		}

		if err := useCase.HandleLanguageButton(context.Background(), update.Message.Chat.ID, toTelegramUser(from)); err != nil {
			log.Printf("handle language failed: %v", err)
		}
	case strings.EqualFold(text, "/weblogin"), application.MatchesMenuButton(text, application.MenuKeyWebLogin):
		if from == nil {
			log.Printf("handle web login failed: missing sender info")
			return
		}

		if err := useCase.HandleWebLoginButton(context.Background(), update.Message.Chat.ID, toTelegramUser(from)); err != nil {
			log.Printf("handle web login failed: %v", err)
		}
	case strings.EqualFold(text, "/usage"), application.MatchesMenuButton(text, application.MenuKeyUsage):
		if from == nil {
			log.Printf("handle usage failed: missing sender info")
			return
		}

		if err := useCase.HandleUsageButton(context.Background(), update.Message.Chat.ID, toTelegramUser(from)); err != nil {
			log.Printf("handle usage failed: %v", err)
		}
	case strings.EqualFold(text, "/support"), application.MatchesMenuButton(text, application.MenuKeySupport):
		if from == nil {
			return
		}
		if err := useCase.HandleSupportButton(context.Background(), update.Message.Chat.ID, toTelegramUser(from)); err != nil {
			log.Printf("handle support failed: %v", err)
		}
	case strings.EqualFold(text, "/buy"), application.MatchesMenuButton(text, application.MenuKeyBuyCredit):
		if from == nil {
			return
		}
		if err := useCase.HandleBuyCommand(context.Background(), update.Message.Chat.ID, toTelegramUser(from)); err != nil {
			log.Printf("handle buy failed: %v", err)
		}
	case strings.EqualFold(text, "/referral"), application.MatchesMenuButton(text, application.MenuKeyReferral):
		if from == nil {
			return
		}
		if err := useCase.HandleReferralButton(context.Background(), update.Message.Chat.ID, toTelegramUser(from)); err != nil {
			log.Printf("handle referral failed: %v", err)
		}
	case strings.EqualFold(text, "/admin"), application.MatchesMenuButton(text, application.MenuKeyAdmin):
		if from == nil {
			return
		}
		if err := useCase.HandleAdminCommand(context.Background(), update.Message.Chat.ID, toTelegramUser(from)); err != nil {
			log.Printf("handle admin failed: %v", err)
		}
	case strings.EqualFold(text, "/timezone"), application.MatchesMenuButton(text, application.MenuKeyTimezone):
		if from == nil {
			log.Printf("handle timezone failed: missing sender info")
			return
		}
		if err := useCase.HandleTimezoneButton(context.Background(), update.Message.Chat.ID, toTelegramUser(from)); err != nil {
			log.Printf("handle timezone failed: %v", err)
		}
	case application.MatchesMenuButton(text, application.MenuKeyNewClient):
		if from == nil {
			log.Printf("handle new client failed: missing sender info")
			return
		}

		if err := useCase.HandleNewClientButton(context.Background(), update.Message.Chat.ID, toTelegramUser(from)); err != nil {
			log.Printf("handle new client failed: %v", err)
		}
	case application.MatchesMenuButton(text, application.MenuKeyMyClients):
		if from == nil {
			log.Printf("handle my clients failed: missing sender info")
			return
		}

		if err := useCase.HandleMyClientsButton(context.Background(), update.Message.Chat.ID, toTelegramUser(from)); err != nil {
			log.Printf("handle my clients failed: %v", err)
		}
	case strings.EqualFold(text, "/video"), application.MatchesMenuButton(text, application.MenuKeyVideoStudio):
		if from == nil {
			log.Printf("handle video studio failed: missing sender info")
			return
		}
		if err := useCase.HandleVideoStudioButton(context.Background(), update.Message.Chat.ID, toTelegramUser(from)); err != nil {
			log.Printf("handle video studio failed: %v", err)
		}
	case strings.EqualFold(text, "/ai"), application.MatchesMenuButton(text, application.MenuKeyAIConsole):
		if from == nil {
			log.Printf("handle ai console failed: missing sender info")
			return
		}
		if err := useCase.HandleAIConsoleButton(context.Background(), update.Message.Chat.ID, toTelegramUser(from)); err != nil {
			log.Printf("handle ai console failed: %v", err)
		}
	case strings.EqualFold(text, "/create_post"), application.MatchesMenuButton(text, application.MenuKeyCreatePost):
		if from == nil {
			log.Printf("handle create post failed: missing sender info")
			return
		}

		if err := useCase.HandleCreatePostCommand(context.Background(), update.Message.Chat.ID, toTelegramUser(from)); err != nil {
			log.Printf("handle create post failed: %v", err)
		}
	default:
		// A chat in console mode sends its plain text to the agent.
		if from != nil {
			handled, err := useCase.HandleAIConsoleText(context.Background(), update.Message.Chat.ID, toTelegramUser(from), text)
			if err != nil {
				log.Printf("handle ai console text failed: %v", err)
				return
			}
			if handled {
				return
			}
		}

		if from != nil {
			handled, err := useCase.HandleVideoStudioText(context.Background(), update.Message.Chat.ID, toTelegramUser(from), text)
			if err != nil {
				log.Printf("handle video studio text failed: %v", err)
				return
			}
			if handled {
				return
			}
		}

		handled, err := useCase.HandleWizardText(context.Background(), update.Message.Chat.ID, text)
		if err != nil {
			log.Printf("handle wizard text failed: %v", err)
			return
		}
		if handled {
			return
		}

		if from == nil {
			log.Printf("handle unrecognized text failed: missing sender info")
			if err := useCase.HandleMessageResponse(context.Background(), update.Message.Chat.ID, fmt.Sprintf("Could not get a valid response for: %s", text)); err != nil {
				log.Printf("handle message response failed: %v", err)
			}
			return
		}

		if err := useCase.HandleUnrecognizedText(context.Background(), update.Message.Chat.ID, toTelegramUser(from), text); err != nil {
			log.Printf("handle message response failed: %v", err)
		}
	}
}

func handleCallbackQuery(useCase *application.BotUseCase, cb *tgbotapi.CallbackQuery) {
	if cb.Message == nil || cb.From == nil {
		log.Printf("handle callback query failed: missing message or sender info")
		return
	}

	callback := application.CallbackQuery{
		ID:           cb.ID,
		ChatID:       cb.Message.Chat.ID,
		MessageID:    cb.Message.MessageID,
		TelegramUser: toTelegramUser(cb.From),
		Data:         cb.Data,
	}

	// Console callbacks are handled before the client-menu router, which
	// would otherwise ignore them.
	if strings.HasPrefix(cb.Data, "ai:") {
		if err := useCase.HandleAIConsoleCallback(context.Background(), cb.Message.Chat.ID, toTelegramUser(cb.From), cb.Data); err != nil {
			log.Printf("handle ai console callback failed: %v", err)
		}
		return
	}

	if err := useCase.HandleCallbackQuery(context.Background(), callback); err != nil {
		log.Printf("handle callback query failed: %v", err)
	}
}

// handlePhotoMessage feeds an uploaded photo into an in-progress
// imageWizardState (see BotUseCase.HandleWizardPhoto), used by the
// "Generate from examples"/"Edit image" flows. Telegram sends every photo
// as a slice of PhotoSize thumbnails ordered smallest to largest, so the
// last entry is the highest resolution available. A caption sent
// alongside the photo (as in a single photo+caption message) is fed
// through HandleWizardText right after, so "edit image" can be completed
// in one message.
func handlePhotoMessage(useCase *application.BotUseCase, msg *tgbotapi.Message) {
	photo := msg.Photo[len(msg.Photo)-1]

	// "Roast My Draft" consumes the photo and its caption together.
	if handled, err := useCase.HandleRoastPhoto(context.Background(), msg.Chat.ID, photo.FileID, msg.Caption); handled || err != nil {
		if err != nil {
			log.Printf("handle roast photo failed: %v", err)
		}
		return
	}

	handled, err := useCase.HandleWizardPhoto(context.Background(), msg.Chat.ID, photo.FileID)
	if err != nil {
		log.Printf("handle wizard photo failed: %v", err)
		return
	}
	if !handled {
		return
	}

	if caption := strings.TrimSpace(msg.Caption); caption != "" {
		if _, err := useCase.HandleWizardText(context.Background(), msg.Chat.ID, caption); err != nil {
			log.Printf("handle wizard photo caption failed: %v", err)
		}
	}
}

func handleVideoMessage(useCase *application.BotUseCase, msg *tgbotapi.Message) {
	if msg.From != nil {
		handled, err := useCase.HandleVideoStudioVideo(context.Background(), msg.Chat.ID, toTelegramUser(msg.From), msg.Video.FileID, msg.Video.FileName, int64(msg.Video.FileSize))
		if err != nil {
			log.Printf("handle video studio upload failed: %v", err)
			return
		}
		if handled {
			return
		}
	}

	handled, err := useCase.HandleWizardVideo(context.Background(), msg.Chat.ID, msg.Video.FileID)
	if err != nil {
		log.Printf("handle wizard video failed: %v", err)
		return
	}
	if !handled {
		return
	}
}

// handleDocumentMessage routes a file attachment: while a Video Studio
// upload is pending, video files create a project (larger clips arrive as
// documents rather than videos); anything else is ignored.
func handleDocumentMessage(useCase *application.BotUseCase, msg *tgbotapi.Message) {
	if msg.From == nil || msg.Document == nil {
		return
	}
	doc := msg.Document
	handled, err := useCase.HandleVideoStudioDocument(context.Background(), msg.Chat.ID, toTelegramUser(msg.From), doc.FileID, doc.FileName, doc.MimeType, int64(doc.FileSize))
	if err != nil {
		log.Printf("handle video studio document failed: %v", err)
	}
	_ = handled
}

func toTelegramUser(from *tgbotapi.User) application.TelegramUser {
	return application.TelegramUser{
		TelegramID:   from.ID,
		Username:     from.UserName,
		FirstName:    from.FirstName,
		LanguageCode: from.LanguageCode,
	}
}

func storeMessage(useCase *application.BotUseCase, update tgbotapi.Update) {
	message := toDomainMessage(update)
	if err := useCase.HandleIncomingMessage(context.Background(), message); err != nil {
		log.Printf("store message failed: %v", err)
	}
}
func toDomainMessage(update tgbotapi.Update) domain.UserMessage {
	msg := update.Message
	text := msg.Text
	if text == "" {
		text = msg.Caption
	}
	if text == "" {
		text = "[non-text message]"
	}

	entities := "[]"
	if len(msg.Entities) > 0 {
		if raw, err := json.Marshal(msg.Entities); err == nil {
			entities = string(raw)
		}
	}

	metadata := map[string]interface{}{
		"chat_type": msg.Chat.Type,
	}
	if msg.Caption != "" {
		metadata["caption"] = msg.Caption
	}
	metadataJSON := "{}"
	if raw, err := json.Marshal(metadata); err == nil {
		metadataJSON = string(raw)
	}

	command := ""
	isCommand := msg.IsCommand()
	if isCommand {
		cmd := strings.TrimSpace(msg.Command())
		if cmd != "" {
			command = "/" + strings.ToLower(cmd)
		}
	}

	telegramUserID := int64(0)
	username := ""
	firstName := ""
	lastName := ""
	languageCode := ""
	isBot := false
	if msg.From != nil {
		telegramUserID = int64(msg.From.ID)
		username = msg.From.UserName
		firstName = msg.From.FirstName
		lastName = msg.From.LastName
		languageCode = msg.From.LanguageCode
		isBot = msg.From.IsBot
	}

	messageDate := time.Now().UTC()
	if msg.Time().Unix() > 0 {
		messageDate = msg.Time().UTC()
	}

	return domain.UserMessage{
		TelegramUpdateID:  int64(update.UpdateID),
		TelegramMessageID: int64(msg.MessageID),
		ChatID:            msg.Chat.ID,
		TelegramUserID:    telegramUserID,
		Username:          username,
		FirstName:         firstName,
		LastName:          lastName,
		LanguageCode:      languageCode,
		IsBot:             isBot,
		MessageText:       text,
		MessageEntities:   entities,
		IsCommand:         isCommand,
		Command:           command,
		Metadata:          metadataJSON,
		MessageDate:       messageDate,
	}
}
