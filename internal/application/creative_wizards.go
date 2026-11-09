package application

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/alexanderbkl/agentic-smm-bot/internal/domain"
	"github.com/alexanderbkl/agentic-smm-bot/internal/infrastructure/i18n"
	"github.com/alexanderbkl/agentic-smm-bot/internal/ports"
)

// Telegram flows for the "creative" client actions: ⚡ Newsjack Trend,
// 🔥 Roast My Draft and 🗓 One-Click Month.

const (
	cbClientNewsjack  = "client_newsjack"
	cbClientRoast     = "client_roast"
	cbClientBulkMonth = "client_bulk_month"
	// cbBulkSkip starts a One-Click Month without a theme (payload
	// "<clientID>").
	cbBulkSkip = "bulk_skip"
	// cbBulkMedia picks the post format (text/image/video) before the
	// theme is asked (payload "clientID:format").
	cbBulkMedia = "bulk_media"

	// creativeWizardTTL makes an abandoned prompt stop capturing messages.
	creativeWizardTTL = 30 * time.Minute
)

type creativeWizardKind int

const (
	creativeWizardNewsjack creativeWizardKind = iota + 1
	creativeWizardRoast
	creativeWizardBulk
)

// creativeWizardState is the per-chat state of a creative flow waiting for
// the user's input. Only one creative flow can be active per chat.
type creativeWizardState struct {
	kind      creativeWizardKind
	userID    int64
	clientID  int64
	lang      i18n.Language
	startedAt time.Time
	// mediaType is the bulk plan's post format.
	mediaType string
}

func (u *BotUseCase) setCreativeWizard(chatID int64, s *creativeWizardState) {
	s.startedAt = time.Now()
	u.creativeWizards.Store(chatID, s)
}

func (u *BotUseCase) getCreativeWizard(chatID int64, kind creativeWizardKind) (*creativeWizardState, bool) {
	v, ok := u.creativeWizards.Load(chatID)
	if !ok {
		return nil, false
	}
	s := v.(*creativeWizardState)
	if time.Since(s.startedAt) > creativeWizardTTL {
		u.creativeWizards.CompareAndDelete(chatID, v)
		return nil, false
	}
	if kind != 0 && s.kind != kind {
		return nil, false
	}
	return s, true
}

// takeCreativeWizard atomically removes and returns the chat's state, so a
// double submission can't start two generations.
func (u *BotUseCase) takeCreativeWizard(chatID int64, s *creativeWizardState) bool {
	return u.creativeWizards.CompareAndDelete(chatID, s)
}

// SetLinkPreviewer enables fetching page metadata for URLs pasted into the
// Newsjack flow. Optional.
func (u *BotUseCase) SetLinkPreviewer(p ports.LinkPreviewer) { u.linkPreviewer = p }

// bulk returns the lazily-built One-Click Month planner, wired to the
// repositories configured on the use case.
func (u *BotUseCase) bulk() *bulkPlanner {
	u.bulkOnce.Do(func() {
		u.bulkPlanner = newBulkPlanner(u.postDrafts, u.generatedImages, u.imageStore, u.jobs, u.usage, u.accounts)
		u.bulkPlanner.spawn = u.runAsync
	})
	return u.bulkPlanner
}

// handleCreativeWizardText consumes text for an active creative flow.
func (u *BotUseCase) handleCreativeWizardText(ctx context.Context, chatID int64, text string) (bool, error) {
	state, ok := u.getCreativeWizard(chatID, 0)
	if !ok {
		return false, nil
	}
	trimmed := strings.TrimSpace(text)
	if strings.EqualFold(trimmed, "/cancel") {
		u.takeCreativeWizard(chatID, state)
		return true, u.tg.SendMessage(chatID, i18n.T(state.lang, "wizard.cancelled"))
	}
	switch state.kind {
	case creativeWizardNewsjack:
		if trimmed == "" || strings.HasPrefix(trimmed, "/") {
			return true, u.tg.SendMessage(chatID, i18n.T(state.lang, "newsjack.empty"))
		}
		if !u.takeCreativeWizard(chatID, state) {
			return true, nil
		}
		return true, u.runNewsjack(ctx, chatID, state, trimmed)
	case creativeWizardRoast:
		if trimmed == "" || strings.HasPrefix(trimmed, "/") {
			return true, u.tg.SendMessage(chatID, i18n.T(state.lang, "roast.ask"))
		}
		if !u.takeCreativeWizard(chatID, state) {
			return true, nil
		}
		return true, u.runRoast(ctx, chatID, state, trimmed, "")
	case creativeWizardBulk:
		theme := trimmed
		if strings.EqualFold(theme, "/skip") {
			theme = ""
		} else if strings.HasPrefix(theme, "/") {
			return true, u.tg.SendMessage(chatID, i18n.T(state.lang, "bulk.ask_theme_again"))
		}
		if !u.takeCreativeWizard(chatID, state) {
			return true, nil
		}
		return true, u.startBulkMonth(ctx, chatID, state, theme)
	}
	return false, nil
}

// HandleRoastPhoto consumes a photo (with optional caption as the draft
// copy) sent while "Roast My Draft" is waiting for a draft. It returns
// handled=false when no roast is pending so the caller can fall back to
// HandleWizardPhoto.
func (u *BotUseCase) HandleRoastPhoto(ctx context.Context, chatID int64, fileID, caption string) (bool, error) {
	state, ok := u.getCreativeWizard(chatID, creativeWizardRoast)
	if !ok || !u.takeCreativeWizard(chatID, state) {
		return false, nil
	}
	return true, u.runRoast(ctx, chatID, state, strings.TrimSpace(caption), fileID)
}

// --- Newsjack ---------------------------------------------------------------

func (u *BotUseCase) startNewsjack(ctx context.Context, chatID int64, tgUser TelegramUser, clientID int64) error {
	client, lang, err := u.loadOwnedClient(ctx, tgUser, clientID)
	if err != nil {
		return u.replyClientNotFound(chatID, lang, err)
	}
	u.setCreativeWizard(chatID, &creativeWizardState{kind: creativeWizardNewsjack, userID: client.UserID, clientID: client.ID, lang: lang})
	return u.tg.SendMessage(chatID, i18n.T(lang, "newsjack.ask"))
}

func (u *BotUseCase) runNewsjack(ctx context.Context, chatID int64, state *creativeWizardState, trend string) error {
	client, err := u.clients.FindByID(ctx, state.clientID)
	if err != nil || client.UserID != state.userID {
		return u.tg.SendMessage(chatID, i18n.T(state.lang, "client.not_found"))
	}
	estimate := estimateTextCostUSD("")
	if ok, err := u.ensureCredit(ctx, chatID, state.lang, state.userID, estimate); err != nil || !ok {
		return err
	}
	if err := u.tg.SendMessage(chatID, i18n.T(state.lang, "newsjack.generating")+"\n"+estCostLine(state.lang, estimate)); err != nil {
		return err
	}

	trendInput := enrichTrendInput(ctx, u.linkPreviewer, trend)
	newsjackPrompt := buildNewsjackClientPrompt(*client)
	ideas, err := u.llm.GenerateNewsjackIdeas(ctx, newsjackPrompt, trendInput, client.Language)
	if err != nil {
		return u.replyPostIdeasFailure(chatID, state.lang, "generate newsjack ideas", err)
	}
	u.recordTextUsage(ctx, state.userID, "", ideas.CostUSD)
	u.setGeneratedPostIdeas(chatID, &generatedPostIdeasState{
		userID:         state.userID,
		clientID:       state.clientID,
		sysprompt:      buildClientSystemPrompt(*client),
		lang:           state.lang,
		contentLang:    client.Language,
		variations:     ideas.Variations,
		costUSD:        ideas.CostUSD,
		trendInput:     trendInput,
		newsjackPrompt: newsjackPrompt,
	})
	return u.sendPostVariations(chatID, state.lang, state.clientID, ideas.Variations, ideas.CostUSD)
}

// --- Roast My Draft ---------------------------------------------------------

func (u *BotUseCase) startRoast(ctx context.Context, chatID int64, tgUser TelegramUser, clientID int64) error {
	client, lang, err := u.loadOwnedClient(ctx, tgUser, clientID)
	if err != nil {
		return u.replyClientNotFound(chatID, lang, err)
	}
	u.setCreativeWizard(chatID, &creativeWizardState{kind: creativeWizardRoast, userID: client.UserID, clientID: client.ID, lang: lang})
	return u.tg.SendMessage(chatID, i18n.T(lang, "roast.ask"))
}

// runRoast critiques draftText and/or the Telegram photo fileID in the
// background so the long-poll loop is not blocked by the vision call.
func (u *BotUseCase) runRoast(ctx context.Context, chatID int64, state *creativeWizardState, draftText, fileID string) error {
	client, err := u.clients.FindByID(ctx, state.clientID)
	if err != nil || client.UserID != state.userID {
		return u.tg.SendMessage(chatID, i18n.T(state.lang, "client.not_found"))
	}
	estimate := estimateTextCostUSD("")
	if ok, err := u.ensureCredit(ctx, chatID, state.lang, state.userID, estimate); err != nil || !ok {
		return err
	}
	if err := u.tg.SendMessage(chatID, i18n.T(state.lang, "roast.generating")+"\n"+estCostLine(state.lang, estimate)); err != nil {
		return err
	}
	draftText = truncateRunes(draftText, maxDraftTextRunes)
	bgCtx := context.WithoutCancel(ctx)
	u.runAsync(func() {
		if err := u.finishRoast(bgCtx, chatID, state, client, draftText, fileID); err != nil {
			log.Printf("roast draft for chat %d: %v", chatID, err)
		}
	})
	return nil
}

func (u *BotUseCase) finishRoast(ctx context.Context, chatID int64, state *creativeWizardState, client *domain.Client, draftText, fileID string) error {
	var image []byte
	if fileID != "" {
		data, err := u.tg.DownloadFile(fileID)
		if err != nil {
			return errors.Join(err, u.tg.SendMessage(chatID, i18n.T(state.lang, "roast.failed", "download failed")))
		}
		if len(data) > maxDraftImageBytes {
			return u.tg.SendMessage(chatID, i18n.T(state.lang, "roast.too_large"))
		}
		image = data
	}
	// The critique is read by the user, so it uses their UI language.
	critique, err := u.llm.CritiqueDraft(ctx, buildClientProfile(*client), draftText, image, string(state.lang))
	if err != nil {
		log.Printf("critique draft for chat %d: %v", chatID, err)
		return u.tg.SendMessage(chatID, i18n.T(state.lang, "roast.failed", llmErrorSummary(state.lang, err)))
	}
	u.recordTextUsage(ctx, state.userID, "", critique.CostUSD)
	msg := withActualCost(state.lang, i18n.T(state.lang, "roast.result", client.Name, critique.Text), critique.CostUSD)
	rows := [][]ports.InlineButton{
		{{Text: i18n.T(state.lang, "button.roast_again"), CallbackData: fmt.Sprintf("%s:%d", cbClientRoast, client.ID)}},
		{{Text: i18n.T(state.lang, "button.back"), CallbackData: fmt.Sprintf("%s:%d", cbClientMenu, client.ID)}},
	}
	return u.tg.SendMessageWithInlineKeyboard(chatID, msg, rows)
}

// --- One-Click Month --------------------------------------------------------

func (u *BotUseCase) bulkEstimate(mediaType string) float64 {
	return bulkPlanEstimateUSD(BulkPlanDefaultPosts, estimateTextCostUSD(""), u.bulkImageEstimate(mediaType)+u.bulkVideoEstimate(mediaType))
}

func (u *BotUseCase) bulkImageEstimate(mediaType string) float64 {
	p := defaultImageProvider(u.imageProviders)
	if p == nil || mediaType == BulkMediaText {
		return 0
	}
	return estimateImageCostUSD(p.Name())
}

func (u *BotUseCase) bulkVideoEstimate(mediaType string) float64 {
	if mediaType != BulkMediaVideo {
		return 0
	}
	return estimateVideoCostUSD(ports.VideoProviderWan25, 0)
}

func (u *BotUseCase) bulkImageProvider(mediaType string) ports.ImageProvider {
	if mediaType == BulkMediaText {
		return nil
	}
	return defaultImageProvider(u.imageProviders)
}

func (u *BotUseCase) bulkVideoGen(mediaType string) *bulkVideoGen {
	vp := u.videoProviders[ports.VideoProviderWan25]
	if mediaType != BulkMediaVideo || vp == nil {
		return nil
	}
	return &bulkVideoGen{provider: vp, estimate: estimateVideoCostUSD(vp.Name(), 0), duration: ports.MinVideoDurationSeconds,
		repo: u.generatedVideos, store: u.videoStore, publicURL: u.resolvePublicImageURL}
}

func (u *BotUseCase) startBulkMonthWizard(ctx context.Context, chatID int64, tgUser TelegramUser, clientID int64) error {
	client, lang, err := u.loadOwnedClient(ctx, tgUser, clientID)
	if err != nil {
		return u.replyClientNotFound(chatID, lang, err)
	}
	rows := make([][]ports.InlineButton, 0, len(planKinds))
	for _, k := range planKinds {
		rows = append(rows, []ports.InlineButton{{
			Text:         planKindIcon(k) + " " + i18n.T(lang, "plan.choose_type_"+k) + priceSuffix(u.bulkEstimate(k)),
			CallbackData: fmt.Sprintf("%s:%d:%s", cbBulkMedia, client.ID, k),
		}})
	}
	return u.tg.SendMessageWithInlineKeyboard(chatID, i18n.T(lang, "plan.choose_type"), rows)
}

// bulkChooseMedia handles the format choice and then asks for the theme.
func (u *BotUseCase) bulkChooseMedia(ctx context.Context, chatID int64, tgUser TelegramUser, payload string) error {
	idStr, mediaType, _ := strings.Cut(payload, ":")
	clientID, err := strconv.ParseInt(idStr, 10, 64)
	if err != nil || !containsString(planKinds, mediaType) {
		return fmt.Errorf("invalid bulk media payload %q", payload)
	}
	client, lang, err := u.loadOwnedClient(ctx, tgUser, clientID)
	if err != nil {
		return u.replyClientNotFound(chatID, lang, err)
	}
	if mediaType == BulkMediaVideo && u.videoProviders[ports.VideoProviderWan25] == nil {
		return u.tg.SendMessage(chatID, i18n.T(lang, "bulk.failed", "video generation is not configured"))
	}
	u.setCreativeWizard(chatID, &creativeWizardState{kind: creativeWizardBulk, userID: client.UserID, clientID: client.ID, lang: lang, mediaType: mediaType})
	rows := [][]ports.InlineButton{
		{{Text: i18n.T(lang, "bulk.skip"), CallbackData: fmt.Sprintf("%s:%d", cbBulkSkip, client.ID)}},
	}
	return u.tg.SendMessageWithInlineKeyboard(chatID, i18n.T(lang, "bulk.ask_theme", BulkPlanDefaultPosts, formatCostUSD(u.bulkEstimate(mediaType))), rows)
}

// bulkSkip handles the "Skip" button of the One-Click Month theme prompt.
func (u *BotUseCase) bulkSkip(ctx context.Context, chatID int64, clientID int64) error {
	state, ok := u.getCreativeWizard(chatID, creativeWizardBulk)
	if !ok || state.clientID != clientID || !u.takeCreativeWizard(chatID, state) {
		return u.tg.SendMessage(chatID, i18n.T(i18n.Default, "create_post.session_expired"))
	}
	return u.startBulkMonth(ctx, chatID, state, "")
}

func (u *BotUseCase) startBulkMonth(ctx context.Context, chatID int64, state *creativeWizardState, theme string) error {
	client, err := u.clients.FindByID(ctx, state.clientID)
	if err != nil || client.UserID != state.userID {
		return u.tg.SendMessage(chatID, i18n.T(state.lang, "client.not_found"))
	}
	if ok, err := u.ensureCredit(ctx, chatID, state.lang, state.userID, u.bulkEstimate(state.mediaType)); err != nil || !ok {
		return err
	}

	timezone := ""
	if u.accounts != nil {
		if acct, err := u.accounts.Get(ctx, state.userID); err == nil {
			timezone = acct.Timezone
		}
	}
	lang := state.lang
	clientName := client.Name
	clientID := client.ID
	req := bulkPlanRequest{
		userID:        state.userID,
		clientID:      client.ID,
		chatID:        chatID,
		client:        *client,
		theme:         truncateRunes(theme, 500),
		lang:          client.Language,
		imageLang:     string(lang),
		count:         BulkPlanDefaultPosts,
		llm:           u.llm,
		imageProvider: u.bulkImageProvider(state.mediaType),
		imageEstimate: u.bulkImageEstimate(state.mediaType),
		mediaType:     state.mediaType,
		video:         u.bulkVideoGen(state.mediaType),
		timezone:      timezone,
		onDone: func(job BulkPlanJob) {
			if err := u.sendBulkSummary(chatID, lang, clientID, clientName, timezone, job); err != nil {
				log.Printf("send bulk plan summary to chat %d: %v", chatID, err)
			}
		},
	}
	// Reply before starting: in tests runAsync is synchronous and the
	// summary must come after this acknowledgement.
	if err := u.tg.SendMessage(chatID, i18n.T(lang, "bulk.started")); err != nil {
		return err
	}
	if _, err := u.bulk().start(req); err != nil {
		return u.tg.SendMessage(chatID, i18n.T(lang, "bulk.failed", err.Error()))
	}
	return nil
}

func (u *BotUseCase) sendBulkSummary(chatID int64, lang i18n.Language, clientID int64, clientName, timezone string, job BulkPlanJob) error {
	if job.Status == BulkPlanStatusFailed {
		return u.tg.SendMessage(chatID, i18n.T(lang, "bulk.failed", job.Error))
	}
	loc := domain.LoadTimezone(timezone)
	scheduled := 0
	var b strings.Builder
	for i, it := range job.Items {
		if it.PostDraftID == 0 {
			continue
		}
		when := i18n.T(lang, "bulk.unscheduled")
		if it.ScheduledAt != nil {
			scheduled++
			when = it.ScheduledAt.In(loc).Format("Mon 02 Jan 15:04")
		}
		mark := "🖼"
		if it.VideoID != nil {
			mark = "🎬"
		} else if it.ImageID == nil {
			mark = "📝"
		}
		fmt.Fprintf(&b, "\n%d. %s %s — %s", i+1, mark, when, truncateRunes(firstLine(it.Caption), 60))
		if it.Error != "" {
			fmt.Fprintf(&b, " ⚠️ %s", it.Error)
		}
	}
	tzName := timezone
	if tzName == "" {
		tzName = "UTC"
	}
	msg := i18n.T(lang, "bulk.done", clientName, job.Completed, scheduled) + "\n" + b.String() + "\n\n" + i18n.T(lang, "bulk.timezone_hint", tzName)
	rows := [][]ports.InlineButton{
		{{Text: i18n.T(lang, "button.view_posts"), CallbackData: fmt.Sprintf("%s:%d", cbClientPosts, clientID)}},
		{{Text: i18n.T(lang, "button.back"), CallbackData: fmt.Sprintf("%s:%d", cbClientMenu, clientID)}},
	}
	return u.tg.SendMessageWithInlineKeyboard(chatID, msg, rows)
}

func firstLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return strings.TrimSpace(s[:i])
	}
	return s
}

// creativeState holds the fields BotUseCase needs for these flows; it is
// embedded in BotUseCase.
type creativeState struct {
	creativeWizards sync.Map
	linkPreviewer   ports.LinkPreviewer
	bulkOnce        sync.Once
	bulkPlanner     *bulkPlanner
}
