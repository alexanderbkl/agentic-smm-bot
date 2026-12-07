package application

import (
	"context"
	"log"

	"github.com/alexanderbkl/agentic-smm-bot/internal/domain"
	"github.com/alexanderbkl/agentic-smm-bot/internal/ports"
)

const (
	defaultContentSessionLimit = 20
	maxContentSessionLimit     = 100
	// maxSessionAlternates caps how many replaced variants are kept in a
	// session's metadata "alternates" history.
	maxSessionAlternates = 20
)

// SetContentSessions enables persistence of Content Engine generations.
func (w *WebUseCase) SetContentSessions(repo ports.ContentSessionRepository) {
	w.contentSessions = repo
}

func toSessionVariation(v ports.PostVariation) domain.ContentSessionVariation {
	hashtags := v.Hashtags
	if hashtags == nil {
		hashtags = []string{}
	}
	return domain.ContentSessionVariation{
		Caption:          v.Caption,
		CaptionInstagram: v.CaptionInstagram,
		CaptionTikTok:    v.CaptionTikTok,
		CaptionLinkedIn:  v.CaptionLinkedIn,
		Hashtags:         hashtags,
		ImagePrompt:      v.ImagePrompt,
		CostUSD:          v.CostUSD,
	}
}

// saveContentSession persists a generation and returns its ID, or 0 when
// persistence is disabled or fails: the (already paid for) generation must
// still reach the user, so failures are only logged.
func (w *WebUseCase) saveContentSession(ctx context.Context, kind string, userID int64, client domain.Client, topic, lang, systemPrompt string, variations [3]ports.PostVariation) int64 {
	return w.saveContentSessionWithMetadata(ctx, kind, userID, client, topic, lang, systemPrompt, variations, nil)
}

// saveContentSessionWithMetadata is saveContentSession for flows that also
// carry per-kind payloads (roast critique and draft input, alternates, …)
// in the session's metadata JSONB object.
func (w *WebUseCase) saveContentSessionWithMetadata(ctx context.Context, kind string, userID int64, client domain.Client, topic, lang, systemPrompt string, variations [3]ports.PostVariation, metadata map[string]any) int64 {
	if w.contentSessions == nil {
		return 0
	}
	session := &domain.ContentSession{
		ClientID:     client.ID,
		UserID:       userID,
		Kind:         kind,
		Topic:        topic,
		Language:     lang,
		SystemPrompt: systemPrompt,
		Metadata:     metadata,
		Status:       domain.ContentSessionStatusActive,
	}
	for _, v := range variations {
		session.Variations = append(session.Variations, toSessionVariation(v))
	}
	if err := w.contentSessions.Create(ctx, session); err != nil {
		log.Printf("web: save content session: %v", err)
		return 0
	}
	return session.ID
}

// loadOwnedContentSession returns the session when it belongs to the user
// and the given client; a session owned by someone else is ErrForbidden.
func (w *WebUseCase) loadOwnedContentSession(ctx context.Context, userID, clientID, sessionID int64) (*domain.ContentSession, error) {
	if w.contentSessions == nil {
		return nil, domain.ErrContentSessionNotFound
	}
	session, err := w.contentSessions.FindByID(ctx, sessionID)
	if err != nil {
		return nil, err
	}
	if session.UserID != userID || session.ClientID != clientID {
		return nil, ErrForbidden
	}
	return session, nil
}

// appendSessionAlternate records a variant replaced by post_modify in the
// session's metadata "alternates" history (newest last, capped at
// maxSessionAlternates) so iterative edits survive page reloads. Best
// effort: failures are only logged.
func (w *WebUseCase) appendSessionAlternate(ctx context.Context, session *domain.ContentSession, replaced domain.ContentSessionVariation) {
	metadata := session.Metadata
	if metadata == nil {
		metadata = map[string]any{}
	}
	alternates, _ := metadata["alternates"].([]any)
	alternates = append(alternates, map[string]any{
		"caption":           replaced.Caption,
		"caption_instagram": replaced.CaptionInstagram,
		"caption_tiktok":    replaced.CaptionTikTok,
		"caption_linkedin":  replaced.CaptionLinkedIn,
		"hashtags":          replaced.Hashtags,
		"image_prompt":      replaced.ImagePrompt,
		"cost_usd":          replaced.CostUSD,
	})
	if len(alternates) > maxSessionAlternates {
		alternates = alternates[len(alternates)-maxSessionAlternates:]
	}
	metadata["alternates"] = alternates
	if err := w.contentSessions.UpdateMetadata(ctx, session.ID, metadata); err != nil {
		log.Printf("web: update content session %d metadata: %v", session.ID, err)
	}
}

// ListContentSessions returns the client's content sessions newest first,
// plus the total count. kind, when non-empty, restricts the result to one
// Content Engine flow.
func (w *WebUseCase) ListContentSessions(ctx context.Context, userID, clientID int64, kind string, limit, offset int) ([]domain.ContentSession, int64, error) {
	if _, err := w.loadOwnedClient(ctx, userID, clientID); err != nil {
		return nil, 0, err
	}
	if w.contentSessions == nil {
		return []domain.ContentSession{}, 0, nil
	}
	if limit <= 0 {
		limit = defaultContentSessionLimit
	}
	if limit > maxContentSessionLimit {
		limit = maxContentSessionLimit
	}
	if offset < 0 {
		offset = 0
	}
	return w.contentSessions.ListByClientID(ctx, clientID, kind, limit, offset)
}

// GetContentSession returns one persisted session by id. The list endpoint is
// paginated, so a session older than the last page is not reachable through it;
// resuming from the Generated content page needs a direct lookup.
func (w *WebUseCase) GetContentSession(ctx context.Context, userID, clientID, sessionID int64) (*domain.ContentSession, error) {
	if _, err := w.loadOwnedClient(ctx, userID, clientID); err != nil {
		return nil, err
	}
	return w.loadOwnedContentSession(ctx, userID, clientID, sessionID)
}

// CompleteContentSession marks a session as turned into a draft. It is
// best effort: a failure never affects the already saved draft.
func (w *WebUseCase) CompleteContentSession(ctx context.Context, userID, clientID, sessionID int64) {
	if sessionID == 0 || w.contentSessions == nil {
		return
	}
	session, err := w.loadOwnedContentSession(ctx, userID, clientID, sessionID)
	if err != nil {
		return
	}
	if err := w.contentSessions.UpdateStatus(ctx, session.ID, domain.ContentSessionStatusCompleted); err != nil {
		log.Printf("web: complete content session %d: %v", session.ID, err)
	}
}
