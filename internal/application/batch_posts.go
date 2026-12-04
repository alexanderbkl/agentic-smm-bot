package application

import (
	"context"
	"fmt"
	"log"
	"regexp"
	"strconv"
	"strings"

	"github.com/alexanderbkl/agentic-smm-bot/internal/domain"
	"github.com/alexanderbkl/agentic-smm-bot/internal/infrastructure/i18n"
	"github.com/alexanderbkl/agentic-smm-bot/internal/ports"
)

// Batch post generation.
//
// The wizard used to ask "what topic?" and treat every reply as a topic, so a
// user who typed "10" (meaning ten posts) got three variations about the topic
// "10" and left. Numbers are now read as a post count and produce that many
// drafts, which is what the funnel data said users wanted all along.

const (
	// maxBatchPosts caps one request: each three posts cost one LLM call, and
	// a larger batch would spend a user's whole $1 signup credit in one tap.
	maxBatchPosts = 30
	// batchPostsPerCall mirrors the provider contract: GeneratePostIdeas always
	// returns three variations.
	batchPostsPerCall = 3
)

var batchCountPattern = regexp.MustCompile(`^\d{1,2}$`)

// parseBatchPostCount reports whether a wizard reply is a bare number that
// should be read as "generate N posts" rather than a topic. Only 2..maxBatchPosts
// qualify: "1" reads as a topic fragment and 40 is over the cap.
func parseBatchPostCount(input string) (int, bool) {
	trimmed := strings.TrimSpace(input)
	if !batchCountPattern.MatchString(trimmed) {
		return 0, false
	}
	n, err := strconv.Atoi(trimmed)
	if err != nil || n < 2 || n > maxBatchPosts {
		return 0, false
	}
	return n, true
}

// batchCalls is how many LLM calls a batch of n posts needs.
func batchCalls(posts int) int {
	calls := (posts + batchPostsPerCall - 1) / batchPostsPerCall
	if calls < 1 {
		calls = 1
	}
	return calls
}

// startBatchPosts generates up to maxBatchPosts drafts in one go, charging one
// text call per three posts. It stops on the first provider error, keeping the
// drafts already saved, and always tells the user how many they got.
func (u *BotUseCase) startBatchPosts(ctx context.Context, chatID int64, state *postWizardState, count int) error {
	lang := state.lang
	calls := batchCalls(count)
	perCall := estimateTextCostUSD(state.llm)
	estimate := perCall * float64(calls)

	if ok, err := u.ensureCredit(ctx, chatID, lang, state.userID, estimate); err != nil || !ok {
		return err
	}
	if err := u.tg.SendMessage(chatID, i18n.T(lang, "create_post.batch_start", count, formatCostUSD(estimate))); err != nil {
		return err
	}

	llm := u.llmByName(state.llm)
	saved := 0
	var lastErr error

	for call := 0; call < calls && saved < count; call++ {
		sysprompt := state.sysprompt
		if calls > 1 {
			// Keep the angle sets apart without leaking prompt text into the
			// generated copy: the model reads this as an instruction, not as
			// content.
			sysprompt = fmt.Sprintf("%s\n\nThis is variation set %d of %d. Choose a different "+
				"angle, hook and structure than the other sets so the drafts do not repeat.",
				sysprompt, call+1, calls)
		}

		ideas, err := llm.GeneratePostIdeas(ctx, ports.PostIdeasRequest{
			ClientSystemPrompt: sysprompt,
			UserTopic:          "",
			Lang:               state.contentLang,
			ImagePromptLang:    string(lang),
		})
		if err != nil {
			log.Printf("batch posts: call %d/%d failed for client %d: %v", call+1, calls, state.clientID, err)
			lastErr = err
			break
		}
		u.recordTextUsage(ctx, state.userID, state.llm, ideas.CostUSD)

		for i, variation := range ideas.Variations {
			if saved >= count {
				break
			}
			draft := draftFromVariation(state.userID, state.clientID, variation, i, ideas.CostUSD, state.llm)
			if err := u.postDrafts.Create(ctx, draft); err != nil {
				log.Printf("batch posts: persist draft %d for client %d failed: %v", saved+1, state.clientID, err)
				lastErr = err
				break
			}
			saved++
		}
		if lastErr != nil {
			break
		}
	}

	rows := [][]ports.InlineButton{{
		{Text: i18n.T(lang, "button.view_posts"), CallbackData: fmt.Sprintf("%s:%d", cbClientPosts, state.clientID)},
		{Text: i18n.T(lang, "button.new_client_post"), CallbackData: fmt.Sprintf("%s:%d", cbClientGenerate, state.clientID)},
	}}

	if saved == 0 {
		msg := i18n.T(lang, "create_post.batch_failed", llmErrorSummary(lang, lastErr))
		return u.tg.SendMessageWithInlineKeyboard(chatID, msg, rows)
	}
	if saved < count {
		msg := i18n.T(lang, "create_post.batch_partial", saved, count, llmErrorSummary(lang, lastErr))
		return u.tg.SendMessageWithInlineKeyboard(chatID, msg, rows)
	}
	msg := i18n.T(lang, "create_post.batch_done", saved, formatCostUSD(estimate))
	return u.tg.SendMessageWithInlineKeyboard(chatID, msg, rows)
}

// draftFromVariation builds the persisted draft for one LLM variation. Shared
// by the single-pick flow (createPostDraftFromCache) and the batch flow so both
// save identical rows.
func draftFromVariation(userID, clientID int64, variation ports.PostVariation, variationIndex int, costUSD *float64, llmName string) *domain.PostDraft {
	draft := &domain.PostDraft{
		ClientID:    clientID,
		UserID:      userID,
		Variation:   variationIndex,
		Caption:     variation.Caption,
		Hashtags:    strings.Join(variation.Hashtags, " "),
		ImagePrompt: variation.ImagePrompt,
		Status:      "draft",
		CostUSD:     costUSD,
		// Omni-Channel Splitter: every platform variant is saved
		// automatically alongside the generic caption.
		CaptionInstagram: variation.CaptionInstagram,
		CaptionTikTok:    variation.CaptionTikTok,
		CaptionLinkedIn:  variation.CaptionLinkedIn,
	}
	if llmName != "" {
		name := llmName
		draft.LLMProvider = &name
	}
	return draft
}
