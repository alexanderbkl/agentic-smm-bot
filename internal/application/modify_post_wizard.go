package application

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/alexanderbkl/agentic-smm-bot/internal/domain"
	"github.com/alexanderbkl/agentic-smm-bot/internal/infrastructure/i18n"
	"github.com/alexanderbkl/agentic-smm-bot/internal/ports"
)

// modifyPostVariationWizardState tracks an in-progress "✏️ Modify with
// instructions" conversation for a single chat: it locks the
// variationIndex being edited so the next free-text message is applied
// only to that cached variation, mirroring the other single-question
// wizards (e.g. scheduleWizardState).
type modifyPostVariationWizardState struct {
	clientID       int64
	variationIndex int
	lang           i18n.Language
}

// startModifyPostVariationWizard handles cbPostModify taps: it verifies
// the in-memory generated-ideas cache for this chat/client is still valid
// (mirroring regeneratePostIdeas/createPostDraftFromCache), then asks the
// user for free-text instructions describing the change they want applied
// to that single variation.
func (u *BotUseCase) startModifyPostVariationWizard(ctx context.Context, chatID int64, tgUser TelegramUser, payload string) error {
	parts := strings.SplitN(payload, ":", 2)
	if len(parts) != 2 {
		return fmt.Errorf("invalid post modify payload: %q", payload)
	}
	variationIndex, err := strconv.Atoi(parts[0])
	if err != nil {
		return fmt.Errorf("parse variation index from %q: %w", payload, err)
	}
	if variationIndex < 0 || variationIndex > 2 {
		return fmt.Errorf("invalid variation index: %d", variationIndex)
	}
	clientID, err := strconv.ParseInt(parts[1], 10, 64)
	if err != nil {
		return fmt.Errorf("parse client id from %q: %w", payload, err)
	}

	user, _, err := u.getOrCreateUser(ctx, tgUser)
	if err != nil {
		return fmt.Errorf("get or create user: %w", err)
	}
	lang := i18n.Normalize(user.PreferredLanguage)

	cache, ok := u.getGeneratedPostIdeas(chatID)
	if !ok || cache.clientID != clientID {
		return u.tg.SendMessage(chatID, i18n.T(lang, "create_post.session_expired"))
	}

	u.setModifyPostVariationWizard(chatID, &modifyPostVariationWizardState{
		clientID:       clientID,
		variationIndex: variationIndex,
		lang:           cache.lang,
	})

	return u.tg.SendMessage(chatID, i18n.T(cache.lang, "post_modify.ask_instructions", variationIndex+1))
}

// handleModifyPostVariationWizardText consumes the free-text edit
// instructions for an in-progress modify wizard, if one is active for the
// chat.
func (u *BotUseCase) handleModifyPostVariationWizardText(ctx context.Context, chatID int64, text string) (bool, error) {
	state, ok := u.getModifyPostVariationWizard(chatID)
	if !ok {
		return false, nil
	}
	trimmed := strings.TrimSpace(text)
	if strings.EqualFold(trimmed, "/cancel") {
		u.clearModifyPostVariationWizard(chatID)
		return true, u.tg.SendMessage(chatID, i18n.T(state.lang, "wizard.cancelled"))
	}
	u.clearModifyPostVariationWizard(chatID)
	return true, u.finishModifyPostVariationWizard(ctx, chatID, state, trimmed)
}

// finishModifyPostVariationWizard calls LLMProvider.ModifyPostIdea with
// the cached variation's serialized text and the user's instructions,
// overwrites the target variation in the in-memory cache, and re-renders
// the message with the updated 3 variations.
func (u *BotUseCase) finishModifyPostVariationWizard(ctx context.Context, chatID int64, state *modifyPostVariationWizardState, instructions string) error {
	cache, ok := u.getGeneratedPostIdeas(chatID)
	if !ok || cache.clientID != state.clientID {
		return u.tg.SendMessage(chatID, i18n.T(state.lang, "create_post.session_expired"))
	}

	if ok, err := u.ensureCredit(ctx, chatID, cache.lang, cache.userID, estimateTextCostUSD(cache.llm)); err != nil || !ok {
		return err
	}
	if err := u.tg.SendMessage(chatID, i18n.T(cache.lang, "post_modify.modifying")+"\n"+estCostLine(cache.lang, estimateTextCostUSD(cache.llm))); err != nil {
		return err
	}

	original := cache.variations[state.variationIndex]
	updated, err := u.llmByName(cache.llm).ModifyPostIdea(ctx, cache.sysprompt, serializePostVariation(original), instructions)
	if err != nil {
		return errors.Join(fmt.Errorf("modify post idea: %w", err), u.tg.SendMessage(chatID, i18n.T(cache.lang, "post_modify.failed")))
	}

	u.recordTextUsage(ctx, cache.userID, cache.llm, updated.CostUSD)
	cache.variations[state.variationIndex] = *updated
	if updated.CostUSD != nil {
		total := *updated.CostUSD
		if cache.costUSD != nil {
			total += *cache.costUSD
		}
		cache.costUSD = &total
	}
	u.setGeneratedPostIdeas(chatID, cache)

	return u.sendPostVariations(chatID, cache.lang, cache.clientID, cache.variations, cache.costUSD)
}

// serializePostVariation renders a PostVariation as plain text for the
// "Original post variation" section of ModifyPostIdea's prompt.
func serializePostVariation(variation ports.PostVariation) string {
	return fmt.Sprintf("Caption: %s\nInstagram caption: %s\nTikTok caption: %s\nLinkedIn caption: %s\nHashtags: %s\nImage prompt: %s",
		variation.Caption,
		variation.CaptionInstagram,
		variation.CaptionTikTok,
		variation.CaptionLinkedIn,
		strings.TrimSpace(strings.Join(variation.Hashtags, " ")),
		variation.ImagePrompt,
	)
}

// formatVariationCaptions renders a variation's copy for Telegram: the
// Instagram, TikTok and LinkedIn variants when the LLM produced them
// (Omni-Channel Splitter), otherwise the generic caption.
func formatVariationCaptions(variation ports.PostVariation) string {
	ig := strings.TrimSpace(variation.CaptionInstagram)
	tt := strings.TrimSpace(variation.CaptionTikTok)
	li := strings.TrimSpace(variation.CaptionLinkedIn)
	if ig == "" && tt == "" && li == "" {
		return variation.Caption
	}
	var parts []string
	if ig != "" {
		parts = append(parts, "📸 Instagram:\n"+ig)
	}
	if tt != "" {
		parts = append(parts, "🎵 TikTok:\n"+tt)
	}
	if li != "" {
		parts = append(parts, "💼 LinkedIn:\n"+li)
	}
	return strings.Join(parts, "\n\n")
}

// formatDraftCaptions is formatVariationCaptions for a saved draft, with
// each platform variant shortened to a snippet for list views.
func formatDraftCaptions(draft domain.PostDraft, snippetLen int) string {
	ig := strings.TrimSpace(draft.CaptionInstagram)
	tt := strings.TrimSpace(draft.CaptionTikTok)
	li := strings.TrimSpace(draft.CaptionLinkedIn)
	if ig == "" && tt == "" && li == "" {
		return draft.Caption
	}
	var parts []string
	if ig != "" {
		parts = append(parts, "📸 Instagram: "+shortText(ig, snippetLen))
	}
	if tt != "" {
		parts = append(parts, "🎵 TikTok: "+shortText(tt, snippetLen))
	}
	if li != "" {
		parts = append(parts, "💼 LinkedIn: "+shortText(li, snippetLen))
	}
	return strings.Join(parts, "\n\n")
}

func (u *BotUseCase) setModifyPostVariationWizard(chatID int64, state *modifyPostVariationWizardState) {
	u.modifyPostVariationWizardsMu.Lock()
	defer u.modifyPostVariationWizardsMu.Unlock()
	u.modifyPostVariationWizards[chatID] = state
}

func (u *BotUseCase) getModifyPostVariationWizard(chatID int64) (*modifyPostVariationWizardState, bool) {
	u.modifyPostVariationWizardsMu.Lock()
	defer u.modifyPostVariationWizardsMu.Unlock()
	state, ok := u.modifyPostVariationWizards[chatID]
	return state, ok
}

func (u *BotUseCase) clearModifyPostVariationWizard(chatID int64) {
	u.modifyPostVariationWizardsMu.Lock()
	defer u.modifyPostVariationWizardsMu.Unlock()
	delete(u.modifyPostVariationWizards, chatID)
}
