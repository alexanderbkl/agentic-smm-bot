package application

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/alexanderbkl/agentic-smm-bot/internal/domain"
	"github.com/alexanderbkl/agentic-smm-bot/internal/infrastructure/i18n"
	"github.com/alexanderbkl/agentic-smm-bot/internal/ports"
)

// Paginated post list.
//
// The old "View posts" sent every draft with all of its media, one message per
// draft: a client with 20 posts produced 40+ messages, each with a full image,
// and the newest post was buried at the bottom of the media. This renders one
// text page instead — newest first, date in the user's timezone, a one-line
// sneak peek and the media counts — and opens a draft only when it is tapped.

const (
	// postsPerPage keeps the message inside one screen and the keyboard at
	// five rows plus navigation.
	postsPerPage = 5
	// postSneakPeekRunes bounds the preview so long captions cannot push the
	// list past Telegram's message limit.
	postSneakPeekRunes = 90
)

// cbPostsPage is the page navigation callback (payload: clientID:page).
const cbPostsPage = "posts_page"

// cbPostOpen opens one draft from the list (payload: draftID).
const cbPostOpen = "post_open"

// postStatusIcon is a short visual cue for a draft's status in the list.
func postStatusIcon(status string) string {
	switch status {
	case domain.PostDraftStatusPublished:
		return "✅"
	case domain.PostDraftStatusScheduled:
		return "⏰"
	default:
		return "✏️"
	}
}

// postSneakPeek is the one-line preview of a draft: the Instagram variant when
// present (it is the longest-lived of the three), otherwise the generic
// caption, with whitespace collapsed so the list stays one line per post.
func postSneakPeek(draft domain.PostDraft) string {
	text := strings.TrimSpace(draft.CaptionInstagram)
	if text == "" {
		text = strings.TrimSpace(draft.Caption)
	}
	if text == "" {
		text = strings.TrimSpace(draft.CaptionTikTok)
	}
	if text == "" {
		return i18n.T(i18n.Default, "posts.no_text")
	}
	return shortText(text, postSneakPeekRunes)
}

// sendClientPosts lists a client's drafts, newest first, one page at a time.
func (u *BotUseCase) sendClientPosts(ctx context.Context, chatID int64, tgUser TelegramUser, clientID int64) error {
	return u.sendClientPostsPage(ctx, chatID, tgUser, clientID, 0)
}

// sendClientPostsPage renders one page of the post list. page is 0-based and
// clamped, so a stale button (a draft deleted between renders) still lands on
// a valid page instead of an empty screen.
func (u *BotUseCase) sendClientPostsPage(ctx context.Context, chatID int64, tgUser TelegramUser, clientID int64, page int) error {
	client, lang, err := u.loadOwnedClient(ctx, tgUser, clientID)
	if err != nil {
		return u.replyClientNotFound(chatID, lang, err)
	}
	user, _, err := u.getOrCreateUser(ctx, tgUser)
	if err != nil {
		return fmt.Errorf("get or create user: %w", err)
	}

	drafts, err := u.postDrafts.ListByClientID(ctx, clientID)
	if err != nil {
		return fmt.Errorf("list post drafts: %w", err)
	}
	if len(drafts) == 0 {
		return u.tg.SendMessageWithInlineKeyboard(chatID, i18n.T(lang, "post.none_yet"),
			[][]ports.InlineButton{{
				{Text: i18n.T(lang, "button.generate_content"), CallbackData: fmt.Sprintf("%s:%d", cbClientGenerate, client.ID)},
			}})
	}

	// Newest first: ListByClientID already orders by created_at DESC, but the
	// list is the whole point of this screen, so make the order explicit.
	sortDraftsNewestFirst(drafts)

	pages := (len(drafts) + postsPerPage - 1) / postsPerPage
	if page < 0 {
		page = 0
	}
	if page >= pages {
		page = pages - 1
	}

	tz, _ := u.userTimezone(ctx, user.ID)
	loc := domain.LoadTimezone(tz)

	start := page * postsPerPage
	end := start + postsPerPage
	if end > len(drafts) {
		end = len(drafts)
	}

	var b strings.Builder
	b.WriteString(i18n.T(lang, "posts.list_header", client.Name, page+1, pages, len(drafts)))

	for i := start; i < end; i++ {
		draft := drafts[i]
		created := draft.CreatedAt.In(loc).Format("2 Jan 2006 15:04")
		line := i18n.T(lang, "posts.list_item", i+1, postStatusIcon(draft.Status), created, postSneakPeek(draft))
		b.WriteString("\n\n" + line)
		// Flag drafts that cannot be published yet: two drafts with the same
		// caption are otherwise indistinguishable, and the one without media is
		// the one that silently has no publish button.
		if media := u.postMediaSummary(ctx, draft.ID); media != "" {
			b.WriteString("\n" + media)
		} else {
			b.WriteString("\n" + i18n.T(lang, "posts.no_media_marker"))
		}
	}

	var rows [][]ports.InlineButton
	for i := start; i < end; i++ {
		draft := drafts[i]
		label := i18n.T(lang, "posts.list_button", i+1, postStatusIcon(draft.Status),
			shortText(postSneakPeek(draft), 32))
		rows = append(rows, []ports.InlineButton{{
			Text:         label,
			CallbackData: fmt.Sprintf("%s:%d", cbPostOpen, draft.ID),
		}})
	}

	var nav []ports.InlineButton
	if page > 0 {
		nav = append(nav, ports.InlineButton{
			Text:         i18n.T(lang, "posts.prev"),
			CallbackData: fmt.Sprintf("%s:%d:%d", cbPostsPage, clientID, page-1),
		})
	}
	if page+1 < pages {
		nav = append(nav, ports.InlineButton{
			Text:         i18n.T(lang, "posts.next"),
			CallbackData: fmt.Sprintf("%s:%d:%d", cbPostsPage, clientID, page+1),
		})
	}
	if len(nav) > 0 {
		rows = append(rows, nav)
	}
	rows = append(rows,
		[]ports.InlineButton{
			{Text: i18n.T(lang, "button.generate_content"), CallbackData: fmt.Sprintf("%s:%d", cbClientGenerate, client.ID)},
			{Text: i18n.T(lang, "button.back"), CallbackData: fmt.Sprintf("%s:%d", cbClientMenu, client.ID)},
		},
	)

	return u.tg.SendMessageWithInlineKeyboard(chatID, b.String(), rows)
}

// postMediaLine renders the media status under a draft's caption, e.g.
// "🖼 1 · 🎬 1" or "⚠️ no image or video yet".
func postMediaLine(lang i18n.Language, images, videos int) string {
	var parts []string
	if images > 0 {
		parts = append(parts, fmt.Sprintf("🖼 %d", images))
	}
	if videos > 0 {
		parts = append(parts, fmt.Sprintf("🎬 %d", videos))
	}
	if len(parts) == 0 {
		return i18n.T(lang, "post.media_none")
	}
	return i18n.T(lang, "post.media_some", strings.Join(parts, " · "))
}

// postMediaSummary renders "🖼 1 · 🎬 1" for a draft, or "" when it has none.
func (u *BotUseCase) postMediaSummary(ctx context.Context, draftID int64) string {
	var parts []string
	if images, err := u.generatedImages.ListByPostDraftID(ctx, draftID); err == nil && len(images) > 0 {
		parts = append(parts, fmt.Sprintf("🖼 %d", len(images)))
	}
	if videos, err := u.generatedVideos.ListByPostDraftID(ctx, draftID); err == nil && len(videos) > 0 {
		parts = append(parts, fmt.Sprintf("🎬 %d", len(videos)))
	}
	return strings.Join(parts, " · ")
}

// openPost shows one draft with its media and actions, as reached from the list.
func (u *BotUseCase) openPost(ctx context.Context, chatID int64, tgUser TelegramUser, draftID int64) error {
	draft, lang, err := u.loadOwnedPostDraft(ctx, tgUser, draftID)
	if err != nil {
		return u.replyPostNotFound(chatID, lang, err)
	}
	client, err := u.clients.FindByID(ctx, draft.ClientID)
	if err != nil {
		return u.replyClientNotFound(chatID, lang, err)
	}
	return u.sendPostDraftWithMedia(ctx, chatID, lang, *draft, client.HasLinkedInCredentials())
}

// sortDraftsNewestFirst orders drafts by creation time, newest first, breaking
// ties on ID so the order is stable across pages.
func sortDraftsNewestFirst(drafts []domain.PostDraft) {
	// Insertion sort: pages hold a handful of drafts and this avoids pulling in
	// sort.Slice's closure allocation for a list that is almost always ordered.
	for i := 1; i < len(drafts); i++ {
		for j := i; j > 0; j-- {
			newer := drafts[j].CreatedAt.After(drafts[j-1].CreatedAt) ||
				(drafts[j].CreatedAt.Equal(drafts[j-1].CreatedAt) && drafts[j].ID > drafts[j-1].ID)
			if !newer {
				break
			}
			drafts[j], drafts[j-1] = drafts[j-1], drafts[j]
		}
	}
}

// parsePagePayload parses "clientID:page" for cbPostsPage.
func parsePagePayload(payload string) (clientID int64, page int, err error) {
	parts := strings.Split(payload, ":")
	if len(parts) != 2 {
		return 0, 0, fmt.Errorf("invalid posts page payload: %q", payload)
	}
	clientID, err = strconv.ParseInt(parts[0], 10, 64)
	if err != nil {
		return 0, 0, fmt.Errorf("parse client id from %q: %w", payload, err)
	}
	page, err = strconv.Atoi(parts[1])
	if err != nil {
		return 0, 0, fmt.Errorf("parse page from %q: %w", payload, err)
	}
	return clientID, page, nil
}
