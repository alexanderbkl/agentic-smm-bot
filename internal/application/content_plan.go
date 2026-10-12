package application

import (
	"context"
	"database/sql"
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
	planKindCycle = []string{domain.UsageKindImage, domain.UsageKindText, domain.UsageKindImage, domain.UsageKindVideo}
)

type planSlot struct {
	at        time.Time // UTC
	kind      string    // image | text | video (intended media format)
	generated bool
	keep      bool
	variation ports.PostVariation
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
	slots       []planSlot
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
		return u.askPlanPerDay(ctx, chatID, tgUser, id, days)
	}

	plan, ok := u.getPlan(chatID)
	if !ok {
		return u.tg.SendMessage(chatID, i18n.T(i18n.Default, "plan.session_expired"))
	}
	n, _ := strconv.Atoi(rest)
	slotIdx := func() (int, bool) { return n, n >= 0 && n < len(plan.slots) }

	switch action {
	case "ppd":
		if !containsInt(planPerDay, n) {
			return fmt.Errorf("invalid plan payload %q", payload)
		}
		plan.buildSlots(n)
		return u.sendPlanOverview(chatID, plan, 0)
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
		if i, ok := slotIdx(); ok {
			plan.slots[i].kind = nextPlanKind(plan.slots[i].kind)
			return u.sendPlanSlot(chatID, plan, i)
		}
	case "save":
		return u.savePlan(ctx, chatID, plan)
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

func nextPlanKind(k string) string {
	switch k {
	case domain.UsageKindImage:
		return domain.UsageKindVideo
	case domain.UsageKindVideo:
		return domain.UsageKindText
	}
	return domain.UsageKindImage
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

func (u *BotUseCase) askPlanPerDay(ctx context.Context, chatID int64, tgUser TelegramUser, clientID int64, days int) error {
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
			p.slots = append(p.slots, planSlot{at: at, kind: planKindCycle[len(p.slots)%len(planKindCycle)], keep: true})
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
		ideas, err := u.llmByName(p.llm).GeneratePostIdeas(ctx, ports.PostIdeasRequest{
			ClientSystemPrompt: p.sysprompt, UserTopic: topic, Lang: p.contentLang,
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

// savePlan stores every kept, generated slot as a draft scheduled at its slot time.
func (u *BotUseCase) savePlan(ctx context.Context, chatID int64, p *contentPlanState) error {
	if u.jobs == nil {
		return u.tg.SendMessage(chatID, i18n.T(p.lang, "post.schedule_not_configured"))
	}
	saved := 0
	for i := range p.slots {
		s := &p.slots[i]
		if !s.generated || !s.keep || !s.at.After(time.Now().UTC()) {
			continue
		}
		draft := &domain.PostDraft{
			ClientID: p.clientID, UserID: p.userID, Caption: s.variation.Caption,
			Hashtags: strings.Join(s.variation.Hashtags, " "), ImagePrompt: s.variation.ImagePrompt, Status: "draft",
		}
		if p.llm != "" {
			name := p.llm
			draft.LLMProvider = &name
		}
		if err := u.postDrafts.Create(ctx, draft); err != nil {
			return fmt.Errorf("create plan draft: %w", err)
		}
		at := s.at
		err := u.postDrafts.Schedule(ctx, draft.ID, at, chatID, func(ctx context.Context, tx *sql.Tx) (int64, error) {
			return u.jobs.EnqueuePublishPost(ctx, tx, draft.ID, chatID, at)
		})
		if err != nil {
			return fmt.Errorf("schedule plan draft: %w", err)
		}
		s.keep = false
		saved++
	}
	return u.tg.SendMessage(chatID, i18n.T(p.lang, "plan.saved", saved))
}
