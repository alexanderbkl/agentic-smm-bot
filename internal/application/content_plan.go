package application

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/alexanderbkl/agentic-smm-bot/internal/domain"
	"github.com/alexanderbkl/agentic-smm-bot/internal/infrastructure/i18n"
	"github.com/alexanderbkl/agentic-smm-bot/internal/ports"
)

// cbPlan routes the content plan feature. Payloads:
// "start:<client>", "days:<client>:<n>", "ppd:<n>", "page:<p>", "v:<slot>"
// (details), "gen:<slot>", "all", "keep:<slot>", "kind:<slot>", "save".
const cbPlan = "plan"

const planPageSize = 8

var (
	planDayOptions = []int{7, 14, 30}
	planPerDay     = []int{1, 2, 3}
	// planDayHours are the default local posting hours per posts/day.
	planDayHours = map[int][]int{1: {12}, 2: {9, 18}, 3: {9, 13, 19}}
	// planKindCycle rotates formats: image-heavy with some text and video.
	// planKinds are the content types the user picks from for the whole plan.
	planKinds = []string{domain.UsageKindText, domain.UsageKindImage, domain.UsageKindVideo}
	// planMasterPlanMinDays is the shortest plan that asks for the optional
	// master plan (campaign description).
	planMasterPlanMinDays = 7
)

const (
	planAwaitMaster  = "master"
	planAwaitCaption = "caption"
	planAwaitImage   = "image"
	planAwaitVideo   = "video"
)

type planSlot struct {
	at        time.Time // UTC
	kind      string    // image | text | video (intended media format)
	generated bool
	keep      bool
	variation ports.PostVariation
	// imagePath/videoPath are media the user uploaded while editing the
	// slot; when empty, media is generated from the image prompt on save.
	imagePath string
	videoPath string
}

// contentPlanState is the in-memory plan being edited in a chat. Generated
// text is cached here, so browsing never regenerates or resends media.
type contentPlanState struct {
	mu          sync.Mutex
	userID      int64
	clientID    int64
	sysprompt   string
	contentLang string
	lang        i18n.Language
	llm         string
	loc         *time.Location
	days        int
	perDay      int
	kind        string
	masterPlan  string
	// awaiting is the free-text/media input the chat is currently expected
	// to send (one of planAwait*), for the slot awaitSlot.
	awaiting  string
	awaitSlot int
	slots     []planSlot
}

func (u *BotUseCase) getPlan(chatID int64) (*contentPlanState, bool) {
	v, ok := u.plans.Load(chatID)
	if !ok {
		return nil, false
	}
	return v.(*contentPlanState), true
}

func (u *BotUseCase) handlePlanCallback(ctx context.Context, chatID int64, tgUser TelegramUser, payload string) error {
	action, rest, _ := strings.Cut(payload, ":")
	switch action {
	case "start":
		id, err := strconv.ParseInt(rest, 10, 64)
		if err != nil {
			return err
		}
		return u.startPlan(ctx, chatID, tgUser, id)
	case "days":
		parts := strings.Split(rest, ":")
		if len(parts) != 2 {
			return fmt.Errorf("invalid plan payload %q", payload)
		}
		id, err1 := strconv.ParseInt(parts[0], 10, 64)
		days, err2 := strconv.Atoi(parts[1])
		if err1 != nil || err2 != nil || !containsInt(planDayOptions, days) {
			return fmt.Errorf("invalid plan payload %q", payload)
		}
		return u.askPlanKind(ctx, chatID, tgUser, id, days)
	}

	plan, ok := u.getPlan(chatID)
	if !ok {
		return u.tg.SendMessage(chatID, i18n.T(i18n.Default, "plan.session_expired"))
	}
	n, _ := strconv.Atoi(rest)
	slotIdx := func() (int, bool) { return n, n >= 0 && n < len(plan.slots) }

	switch action {
	case "ctype":
		if !containsString(planKinds, rest) {
			return fmt.Errorf("invalid plan payload %q", payload)
		}
		plan.kind = rest
		return u.askPlanPerDay(chatID, plan)
	case "ppd":
		if !containsInt(planPerDay, n) {
			return fmt.Errorf("invalid plan payload %q", payload)
		}
		plan.buildSlots(n)
		if plan.days >= planMasterPlanMinDays {
			plan.awaiting = planAwaitMaster
			return u.tg.SendMessageWithInlineKeyboard(chatID, i18n.T(plan.lang, "plan.ask_master"),
				[][]ports.InlineButton{{{Text: i18n.T(plan.lang, "plan.skip"), CallbackData: cbPlan + ":skip"}}})
		}
		return u.sendPlanOverview(chatID, plan, 0)
	case "skip":
		plan.awaiting = ""
		return u.sendPlanOverview(chatID, plan, 0)
	case "edit":
		if i, ok := slotIdx(); ok {
			return u.sendPlanEditMenu(chatID, plan, i)
		}
	case "editc", "editi", "editv":
		if i, ok := slotIdx(); ok {
			plan.awaitSlot = i
			key := ""
			switch action {
			case "editc":
				plan.awaiting, key = planAwaitCaption, "plan.ask_caption"
			case "editi":
				plan.awaiting, key = planAwaitImage, "plan.ask_image"
			default:
				plan.awaiting, key = planAwaitVideo, "plan.ask_video"
			}
			return u.tg.SendMessage(chatID, i18n.T(plan.lang, key))
		}
	case "page":
		return u.sendPlanOverview(chatID, plan, n)
	case "v":
		if i, ok := slotIdx(); ok {
			return u.sendPlanSlot(chatID, plan, i)
		}
	case "gen":
		if i, ok := slotIdx(); ok {
			if err := u.generatePlanSlots(ctx, chatID, plan, []int{i}); err != nil {
				return err
			}
			return u.sendPlanSlot(chatID, plan, i)
		}
	case "all":
		var missing []int
		for i, s := range plan.slots {
			if !s.generated {
				missing = append(missing, i)
			}
		}
		if len(missing) == 0 {
			return u.sendPlanOverview(chatID, plan, 0)
		}
		if err := u.generatePlanSlots(ctx, chatID, plan, missing); err != nil {
			return err
		}
		return u.sendPlanOverview(chatID, plan, 0)
	case "keep":
		if i, ok := slotIdx(); ok {
			plan.slots[i].keep = !plan.slots[i].keep
			return u.sendPlanSlot(chatID, plan, i)
		}
	case "kind":
		// Payload "kind:<slot>" opens the format chooser; "kind:<slot>:<format>" sets it.
		idx, format, _ := strings.Cut(rest, ":")
		i, err := strconv.Atoi(idx)
		if err != nil || i < 0 || i >= len(plan.slots) {
			return nil
		}
		if format == "" {
			return u.sendPlanKindChooser(chatID, plan, i)
		}
		if !containsString(planKinds, format) {
			return fmt.Errorf("invalid plan payload %q", payload)
		}
		plan.slots[i].kind = format
		return u.sendPlanSlot(chatID, plan, i)
	case "save":
		return u.savePlan(ctx, chatID, plan, false)
	case "savem":
		return u.savePlan(ctx, chatID, plan, true)
	}
	return nil
}

func containsInt(list []int, v int) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

func containsString(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

// sendPlanKindChooser shows the three formats directly, so a slot's format
// is picked in one tap instead of being cycled.
func (u *BotUseCase) sendPlanKindChooser(chatID int64, p *contentPlanState, i int) error {
	rows := make([][]ports.InlineButton, 0, len(planKinds)+1)
	for _, k := range planKinds {
		label := planKindIcon(k) + " " + i18n.T(p.lang, "plan.choose_type_"+k)
		if p.slots[i].kind == k {
			label = "✅ " + label
		}
		rows = append(rows, []ports.InlineButton{{Text: label, CallbackData: fmt.Sprintf("%s:kind:%d:%s", cbPlan, i, k)}})
	}
	rows = append(rows, []ports.InlineButton{{Text: i18n.T(p.lang, "plan.back"), CallbackData: fmt.Sprintf("%s:v:%d", cbPlan, i)}})
	return u.tg.SendMessageWithInlineKeyboard(chatID, i18n.T(p.lang, "plan.choose_type"), rows)
}

func planKindIcon(k string) string {
	switch k {
	case domain.UsageKindVideo:
		return "🎬"
	case domain.UsageKindText:
		return "📝"
	}
	return "🖼"
}

func (u *BotUseCase) startPlan(ctx context.Context, chatID int64, tgUser TelegramUser, clientID int64) error {
	_, lang, err := u.loadOwnedClient(ctx, tgUser, clientID)
	if err != nil {
		return u.replyClientNotFound(chatID, lang, err)
	}
	var row []ports.InlineButton
	for _, d := range planDayOptions {
		row = append(row, ports.InlineButton{Text: i18n.T(lang, "plan.days_option", d), CallbackData: fmt.Sprintf("%s:days:%d:%d", cbPlan, clientID, d)})
	}
	return u.tg.SendMessageWithInlineKeyboard(chatID, i18n.T(lang, "plan.choose_days"), [][]ports.InlineButton{row})
}

func (u *BotUseCase) askPlanKind(ctx context.Context, chatID int64, tgUser TelegramUser, clientID int64, days int) error {
	client, lang, err := u.loadOwnedClient(ctx, tgUser, clientID)
	if err != nil {
		return u.replyClientNotFound(chatID, lang, err)
	}
	user, _, err := u.getOrCreateUser(ctx, tgUser)
	if err != nil {
		return err
	}
	tzName, err := u.userTimezone(ctx, user.ID)
	if err != nil {
		return err
	}
	if u.accounts != nil && tzName == "" {
		return u.tg.SendMessageWithInlineKeyboard(chatID, i18n.T(lang, "timezone.required"), timezonePicker())
	}
	llm := ""
	for _, name := range []string{ports.LLMProviderOpenAI, ports.LLMProviderGemini, ports.LLMProviderXAI, ports.LLMProviderAnthropic} {
		if _, ok := u.llmProviders[name]; ok {
			llm = name
			break
		}
	}
	u.plans.Store(chatID, &contentPlanState{
		userID: user.ID, clientID: client.ID, sysprompt: buildClientSystemPrompt(*client),
		contentLang: client.Language, lang: lang, llm: llm, loc: domain.LoadTimezone(tzName), days: days,
	})
	var kinds []ports.InlineButton
	for _, k := range planKinds {
		kinds = append(kinds, ports.InlineButton{Text: planKindIcon(k) + " " + i18n.T(lang, "plan.choose_type_"+k), CallbackData: fmt.Sprintf("%s:ctype:%s", cbPlan, k)})
	}
	var kindRows [][]ports.InlineButton
	for _, b := range kinds {
		kindRows = append(kindRows, []ports.InlineButton{b})
	}
	return u.tg.SendMessageWithInlineKeyboard(chatID, i18n.T(lang, "plan.choose_type"), kindRows)
}

func (u *BotUseCase) askPlanPerDay(chatID int64, plan *contentPlanState) error {
	lang := plan.lang
	var row []ports.InlineButton
	for _, n := range planPerDay {
		row = append(row, ports.InlineButton{Text: i18n.T(lang, "plan.perday_option", n), CallbackData: fmt.Sprintf("%s:ppd:%d", cbPlan, n)})
	}
	return u.tg.SendMessageWithInlineKeyboard(chatID, i18n.T(lang, "plan.choose_perday"), [][]ports.InlineButton{row})
}

func (p *contentPlanState) buildSlots(perDay int) {
	p.perDay = perDay
	p.slots = p.slots[:0]
	now := time.Now().In(p.loc)
	start := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, p.loc).AddDate(0, 0, 1)
	for d := 0; d < p.days; d++ {
		for _, h := range planDayHours[perDay] {
			day := start.AddDate(0, 0, d)
			at := time.Date(day.Year(), day.Month(), day.Day(), h, 0, 0, 0, p.loc).UTC()
			p.slots = append(p.slots, planSlot{at: at, kind: p.kind, keep: true})
		}
	}
}

func (p *contentPlanState) slotLabel(i int) string {
	s := p.slots[i]
	state := "⚪"
	if s.generated {
		state = "✅"
		if !s.keep {
			state = "🚫"
		}
	}
	return fmt.Sprintf("%d. %s %s %s", i+1, s.at.In(p.loc).Format("01-02 15:04"), planKindIcon(s.kind), state)
}

func shortText(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}

// sendPlanOverview shows a text-only summary page of the plan (no media).
func (u *BotUseCase) sendPlanOverview(chatID int64, p *contentPlanState, page int) error {
	pages := (len(p.slots) + planPageSize - 1) / planPageSize
	if page < 0 {
		page = 0
	}
	if page >= pages {
		page = pages - 1
	}
	var b strings.Builder
	generated, kept := 0, 0
	for _, s := range p.slots {
		if s.generated {
			generated++
			if s.keep {
				kept++
			}
		}
	}
	b.WriteString(i18n.T(p.lang, "plan.overview", p.days, p.perDay, generated, len(p.slots), kept, page+1, pages))
	var rows [][]ports.InlineButton
	for i := page * planPageSize; i < len(p.slots) && i < (page+1)*planPageSize; i++ {
		line := p.slotLabel(i)
		if p.slots[i].generated {
			b.WriteString("\n" + line + " " + shortText(p.slots[i].variation.Caption, 60))
		}
		rows = append(rows, []ports.InlineButton{{Text: line, CallbackData: fmt.Sprintf("%s:v:%d", cbPlan, i)}})
	}
	var nav []ports.InlineButton
	if page > 0 {
		nav = append(nav, ports.InlineButton{Text: "⬅️", CallbackData: fmt.Sprintf("%s:page:%d", cbPlan, page-1)})
	}
	if page+1 < pages {
		nav = append(nav, ports.InlineButton{Text: "➡️", CallbackData: fmt.Sprintf("%s:page:%d", cbPlan, page+1)})
	}
	if len(nav) > 0 {
		rows = append(rows, nav)
	}
	rows = append(rows,
		[]ports.InlineButton{{Text: i18n.T(p.lang, "plan.generate_all"), CallbackData: cbPlan + ":all"}},
		[]ports.InlineButton{{Text: i18n.T(p.lang, "plan.save"), CallbackData: cbPlan + ":save"}},
		[]ports.InlineButton{{Text: i18n.T(p.lang, "plan.save_media"), CallbackData: cbPlan + ":savem"}},
	)
	return u.tg.SendMessageWithInlineKeyboard(chatID, b.String(), rows)
}

// sendPlanSlot shows one slot's full text details. Media is never sent here:
// the intended format is shown as a label only.
func (u *BotUseCase) sendPlanSlot(chatID int64, p *contentPlanState, i int) error {
	s := p.slots[i]
	text := i18n.T(p.lang, "plan.slot_header", i+1, s.at.In(p.loc).Format("2006-01-02 15:04"), planKindIcon(s.kind), s.kind)
	var rows [][]ports.InlineButton
	genKey := "plan.generate_one"
	if s.generated {
		genKey = "plan.regenerate_one"
		text += fmt.Sprintf("\n\n%s\n\n🏷 %s\n\n🎨 %s", s.variation.Caption, strings.Join(s.variation.Hashtags, " "), s.variation.ImagePrompt)
		keepKey := "plan.keep_on"
		if !s.keep {
			keepKey = "plan.keep_off"
		}
		rows = append(rows, []ports.InlineButton{{Text: i18n.T(p.lang, keepKey), CallbackData: fmt.Sprintf("%s:keep:%d", cbPlan, i)}})
	} else {
		text += "\n\n" + i18n.T(p.lang, "plan.not_generated")
	}
	rows = append(rows,
		[]ports.InlineButton{{Text: i18n.T(p.lang, genKey) + priceSuffix(estimateTextCostUSD(p.llm)), CallbackData: fmt.Sprintf("%s:gen:%d", cbPlan, i)}},
		[]ports.InlineButton{{Text: i18n.T(p.lang, "plan.edit"), CallbackData: fmt.Sprintf("%s:edit:%d", cbPlan, i)}},
		[]ports.InlineButton{{Text: i18n.T(p.lang, "plan.change_format"), CallbackData: fmt.Sprintf("%s:kind:%d", cbPlan, i)}},
		[]ports.InlineButton{{Text: i18n.T(p.lang, "plan.back"), CallbackData: fmt.Sprintf("%s:page:%d", cbPlan, i/planPageSize)}},
	)
	return u.tg.SendMessageWithInlineKeyboard(chatID, text, rows)
}

// generatePlanSlots fills the given slots, one LLM call (3 variations) per
// up-to-3 slots, with a per-call credit check.
func (u *BotUseCase) generatePlanSlots(ctx context.Context, chatID int64, p *contentPlanState, idxs []int) error {
	if !p.mu.TryLock() {
		return u.tg.SendMessage(chatID, i18n.T(p.lang, "plan.busy"))
	}
	defer p.mu.Unlock()
	total := (len(idxs) + 2) / 3
	est := estimateTextCostUSD(p.llm) * float64(total)
	if ok, err := u.ensureCredit(ctx, chatID, p.lang, p.userID, estimateTextCostUSD(p.llm)); err != nil || !ok {
		return err
	}
	if err := u.tg.SendMessage(chatID, i18n.T(p.lang, "plan.generating", len(idxs))+"\n"+estCostLine(p.lang, est)); err != nil {
		return err
	}
	for start, call := 0, 1; start < len(idxs); start, call = start+3, call+1 {
		if call > 1 {
			if ok, err := u.ensureCredit(ctx, chatID, p.lang, p.userID, estimateTextCostUSD(p.llm)); err != nil || !ok {
				return err
			}
		}
		end := start + 3
		if end > len(idxs) {
			end = len(idxs)
		}
		group := idxs[start:end]
		first := p.slots[group[0]]
		topic := i18n.T(p.lang, "plan.topic_hint", group[0]/p.perDay+1, p.days, first.kind)
		if p.masterPlan != "" {
			topic += "\nCampaign master plan: " + p.masterPlan
		}
		ideas, err := u.llmByName(p.llm).GeneratePostIdeas(ctx, ports.PostIdeasRequest{
			ClientSystemPrompt: p.sysprompt, UserTopic: topic, Lang: p.contentLang, ImagePromptLang: string(p.lang),
		})
		if err != nil {
			return u.replyPostIdeasFailure(chatID, p.lang, "generate plan posts", err)
		}
		u.recordTextUsage(ctx, p.userID, p.llm, ideas.CostUSD)
		for j, idx := range group {
			p.slots[idx].variation = ideas.Variations[j]
			p.slots[idx].generated = true
			p.slots[idx].keep = true
		}
	}
	return nil
}

// needsGeneratedMedia reports whether saving the slot requires calling an
// image/video generation provider (no user-uploaded media covers it).
func (s *planSlot) needsGeneratedMedia() bool {
	if s.kind == domain.UsageKindText || s.videoPath != "" {
		return false
	}
	return s.imagePath == "" || s.kind == domain.UsageKindVideo
}

// savePlan stores every kept, generated slot as a draft scheduled at its slot time.
// When withMedia is false, media that would need generating is skipped
// (user-uploaded media is still attached).
func (u *BotUseCase) savePlan(ctx context.Context, chatID int64, p *contentPlanState, withMedia bool) error {
	if u.jobs == nil {
		return u.tg.SendMessage(chatID, i18n.T(p.lang, "post.schedule_not_configured"))
	}
	if !p.mu.TryLock() {
		return u.tg.SendMessage(chatID, i18n.T(p.lang, "plan.busy"))
	}
	defer p.mu.Unlock()
	now := time.Now().UTC()
	toGenerate := 0
	for i := range p.slots {
		if sl := &p.slots[i]; sl.generated && sl.keep && sl.at.After(now) && withMedia && sl.needsGeneratedMedia() {
			toGenerate++
		}
	}
	if toGenerate > 0 {
		if err := u.tg.SendMessage(chatID, i18n.T(p.lang, "plan.media_start", toGenerate)); err != nil {
			return err
		}
	}
	saved, failed, done := 0, 0, 0
	for i := range p.slots {
		s := &p.slots[i]
		if !s.generated || !s.keep || !s.at.After(time.Now().UTC()) {
			continue
		}
		if withMedia && s.needsGeneratedMedia() {
			done++
			key := "plan.media_progress"
			if s.kind == domain.UsageKindVideo {
				key = "plan.media_progress_video"
			}
			_ = u.tg.SendMessage(chatID, i18n.T(p.lang, key, done, toGenerate))
		}
		draft := &domain.PostDraft{
			ClientID: p.clientID, UserID: p.userID, Caption: s.variation.Caption,
			CaptionInstagram: s.variation.CaptionInstagram, CaptionTikTok: s.variation.CaptionTikTok,
			CaptionLinkedIn: s.variation.CaptionLinkedIn,
			Hashtags:        strings.Join(s.variation.Hashtags, " "), ImagePrompt: s.variation.ImagePrompt, Status: "draft",
		}
		if p.llm != "" {
			name := p.llm
			draft.LLMProvider = &name
		}
		if err := u.postDrafts.Create(ctx, draft); err != nil {
			return fmt.Errorf("create plan draft: %w", err)
		}
		if !withMedia && s.needsGeneratedMedia() {
			// text-only draft; media can be added later
		} else if err := u.attachPlanMedia(ctx, chatID, p, s, draft); err != nil {
			_ = u.deletePostDraftAssets(ctx, draft.ID)
			_ = u.postDrafts.Delete(ctx, draft.ID)
			failed++
			continue
		}
		at := s.at
		err := u.postDrafts.Schedule(ctx, draft.ID, at, chatID, func(ctx context.Context, tx *sql.Tx) (int64, error) {
			return u.jobs.EnqueuePublishPost(ctx, tx, draft.ID, chatID, "", at)
		})
		if err != nil {
			return fmt.Errorf("schedule plan draft: %w", err)
		}
		s.keep = false
		saved++
	}
	if failed > 0 {
		_ = u.tg.SendMessage(chatID, i18n.T(p.lang, "plan.media_failed", failed))
	}
	return u.tg.SendMessage(chatID, i18n.T(p.lang, "plan.saved", saved))
}

// attachPlanMedia links the media for a plan slot to its post_drafts row so
// the publish_post job can find it at publish time: user-uploaded media is
// used as-is, otherwise it is generated from the slot's image prompt (for
// video slots, an image is generated first and animated).
func (u *BotUseCase) attachPlanMedia(ctx context.Context, chatID int64, p *contentPlanState, s *planSlot, draft *domain.PostDraft) error {
	postDraftID := draft.ID
	saveImage := func(path, provider string, cost *float64) error {
		return u.generatedImages.Create(ctx, &domain.GeneratedImage{
			ClientID: p.clientID, UserID: p.userID, PostDraftID: &postDraftID,
			Provider: provider, Prompt: draft.ImagePrompt, FilePath: path, CostUSD: cost, Status: domain.ImageStatusSaved,
		})
	}
	saveVideo := func(path, provider string, cost *float64) error {
		return u.generatedVideos.Create(ctx, &domain.GeneratedVideo{
			ClientID: p.clientID, UserID: p.userID, PostDraftID: &postDraftID,
			Provider: provider, Prompt: draft.ImagePrompt, FilePath: path, CostUSD: cost, Status: domain.VideoStatusSaved,
		})
	}

	if s.videoPath != "" {
		return saveVideo(s.videoPath, ports.MediaProviderUserUpload, nil)
	}
	if s.imagePath != "" && s.kind != domain.UsageKindVideo {
		return saveImage(s.imagePath, ports.MediaProviderUserUpload, nil)
	}
	if s.kind == domain.UsageKindText {
		return nil
	}
	if u.imageStore == nil {
		return fmt.Errorf("image storage not configured")
	}

	imagePath, imageProvider := s.imagePath, ports.MediaProviderUserUpload
	var imageCost *float64
	if imagePath == "" {
		provider := defaultImageProvider(u.imageProviders)
		if provider == nil {
			return fmt.Errorf("no image providers configured")
		}
		if ok, err := u.ensureCredit(ctx, chatID, p.lang, p.userID, estimateImageCostUSD(provider.Name())); err != nil || !ok {
			return errors.Join(err, errPlanNoCredit)
		}
		asset, err := provider.GenerateImage(ctx, ports.ImageGenerationRequest{Prompt: draft.ImagePrompt, Lang: string(p.lang)})
		if err != nil {
			return fmt.Errorf("generate plan image: %w", err)
		}
		if imagePath, err = u.imageStore.Save(asset.Data, asset.Extension); err != nil {
			return fmt.Errorf("save plan image: %w", err)
		}
		imageProvider, imageCost = provider.Name(), asset.CostUSD
	}
	if err := saveImage(imagePath, imageProvider, imageCost); err != nil {
		return err
	}
	if s.kind != domain.UsageKindVideo {
		return nil
	}

	vp, err := u.defaultVideoProvider()
	if err != nil {
		return err
	}
	if ok, err := u.ensureCredit(ctx, chatID, p.lang, p.userID, estimateVideoCostUSD(vp.Name(), 0)); err != nil || !ok {
		return errors.Join(err, errPlanNoCredit)
	}
	var img domain.GeneratedImage
	img.FilePath = imagePath
	imageURL, err := u.resolvePublicImageURL(ctx, img)
	if err != nil {
		return err
	}
	asset, err := vp.GenerateVideo(ctx, ports.VideoGenerationRequest{
		Prompt: ports.DefaultMotionPrompt, ImageURL: imageURL, Lang: string(p.lang),
	})
	if err != nil {
		return fmt.Errorf("generate plan video: %w", err)
	}
	videoPath, err := u.videoStore.Save(asset.Data, asset.Extension)
	if err != nil {
		return fmt.Errorf("save plan video: %w", err)
	}
	return saveVideo(videoPath, vp.Name(), asset.CostUSD)
}

var errPlanNoCredit = errors.New("insufficient credit for plan media")

func (u *BotUseCase) sendPlanEditMenu(chatID int64, p *contentPlanState, i int) error {
	return u.tg.SendMessageWithInlineKeyboard(chatID, i18n.T(p.lang, "plan.edit_menu", i+1), [][]ports.InlineButton{
		{{Text: "📝 " + i18n.T(p.lang, "plan.type_text"), CallbackData: fmt.Sprintf("%s:editc:%d", cbPlan, i)}},
		{{Text: "🖼 " + i18n.T(p.lang, "plan.type_image"), CallbackData: fmt.Sprintf("%s:editi:%d", cbPlan, i)}},
		{{Text: "🎬 " + i18n.T(p.lang, "plan.type_video"), CallbackData: fmt.Sprintf("%s:editv:%d", cbPlan, i)}},
		{{Text: i18n.T(p.lang, "plan.back"), CallbackData: fmt.Sprintf("%s:v:%d", cbPlan, i)}},
	})
}

// handlePlanText consumes free text for the master plan or an inline
// caption edit when the chat's content plan is waiting for it.
func (u *BotUseCase) handlePlanText(ctx context.Context, chatID int64, text string) (bool, error) {
	p, ok := u.getPlan(chatID)
	if !ok || (p.awaiting != planAwaitMaster && p.awaiting != planAwaitCaption) {
		return false, nil
	}
	text = strings.TrimSpace(text)
	switch p.awaiting {
	case planAwaitMaster:
		p.awaiting = ""
		if !strings.EqualFold(text, "/skip") {
			p.masterPlan = text
		}
		return true, u.sendPlanOverview(chatID, p, 0)
	default:
		p.awaiting = ""
		if text == "" || p.awaitSlot >= len(p.slots) {
			return true, nil
		}
		s := &p.slots[p.awaitSlot]
		s.variation.Caption = text
		// A hand-written caption replaces the LLM's platform variants, so
		// publishing falls back to it on every platform.
		s.variation.CaptionInstagram = ""
		s.variation.CaptionTikTok = ""
		s.variation.CaptionLinkedIn = ""
		s.generated = true
		s.keep = true
		return true, u.sendPlanSlot(chatID, p, p.awaitSlot)
	}
}

// handlePlanMedia stores a photo/video uploaded for a plan slot.
func (u *BotUseCase) handlePlanMedia(ctx context.Context, chatID int64, fileID string, video bool) (bool, error) {
	p, ok := u.getPlan(chatID)
	want := planAwaitImage
	if video {
		want = planAwaitVideo
	}
	if !ok || p.awaiting != want || p.awaitSlot >= len(p.slots) {
		return false, nil
	}
	data, err := u.tg.DownloadFile(fileID)
	if err != nil {
		return true, fmt.Errorf("download plan media: %w", err)
	}
	s := &p.slots[p.awaitSlot]
	if video {
		path, err := u.videoStore.Save(data, ".mp4")
		if err != nil {
			return true, fmt.Errorf("save plan video: %w", err)
		}
		s.videoPath, s.kind = path, domain.UsageKindVideo
	} else {
		path, err := u.imageStore.Save(data, ".jpg")
		if err != nil {
			return true, fmt.Errorf("save plan image: %w", err)
		}
		s.imagePath, s.videoPath = path, ""
		if s.kind == domain.UsageKindText {
			s.kind = domain.UsageKindImage
		}
	}
	p.awaiting = ""
	s.generated = true
	s.keep = true
	return true, u.sendPlanSlot(chatID, p, p.awaitSlot)
}
