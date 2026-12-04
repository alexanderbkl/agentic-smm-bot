package application

import (
	"context"
	"log"

	"github.com/alexanderbkl/agentic-smm-bot/internal/domain"
)

// Re-linking generated media to the draft it belongs to.
//
// A variation's image and video are generated before any draft exists, so they
// are stored with PostDraftID = nil plus the variation index they were made
// for. Saving the variation later ("Save draft", "Keep image", "Keep video")
// used to create a fresh draft and leave that media orphaned: the user had an
// image and a video on screen, and publishing still answered "add an image or
// video". Worse, saving the same variation twice produced two drafts (one with
// the video, one empty).
//
// These helpers make the draft the single owner of the variation's media: an
// existing unpublished draft is reused, and any media generated for that
// variation is attached to it.

// mediaAttachable reports whether a generated image/video should be linked to a
// draft: it must belong to the same user and variation, not be attached
// already, and not be in a state the user rejected or that never completed.
func mediaAttachable(status string, postDraftID *int64, variationIndex, draftVariation int, userID, draftUserID int64) bool {
	if postDraftID != nil {
		return false
	}
	if userID != draftUserID || variationIndex != draftVariation {
		return false
	}
	switch status {
	case domain.ImageStatusDiscarded, domain.ImageStatusFailed, domain.ImageStatusGenerating:
		return false
	}
	return true
}

// findReusableDraft returns the most recent unpublished draft for the same
// client and variation, so saving a variation a second time updates that draft
// instead of creating a duplicate. Published drafts are skipped: the user
// posting the same variation again deserves a new draft.
func (u *BotUseCase) findReusableDraft(ctx context.Context, userID, clientID int64, variation int) *domain.PostDraft {
	drafts, err := u.postDrafts.ListByClientID(ctx, clientID)
	if err != nil {
		log.Printf("find reusable draft for client %d: %v", clientID, err)
		return nil
	}
	for i := range drafts {
		d := drafts[i]
		if d.UserID != userID || d.Variation != variation {
			continue
		}
		if d.Status == domain.PostDraftStatusPublished {
			continue
		}
		return &d
	}
	return nil
}

// attachCachedMedia links every image and video already generated for this
// draft's variation but never explicitly kept, then reports whether the draft
// ended up with any media at all.
func (u *BotUseCase) attachCachedMedia(ctx context.Context, draft *domain.PostDraft) bool {
	attached := false

	images, err := u.generatedImages.ListByClientID(ctx, draft.ClientID)
	if err != nil {
		log.Printf("attach cached media: list images for client %d: %v", draft.ClientID, err)
	} else {
		for _, img := range images {
			if !mediaAttachable(img.Status, img.PostDraftID, img.VariationIndex, draft.Variation, img.UserID, draft.UserID) {
				continue
			}
			if err := u.generatedImages.AttachToPostDraft(ctx, img.ID, draft.ID); err != nil {
				log.Printf("attach cached image %d to draft %d: %v", img.ID, draft.ID, err)
				continue
			}
			attached = true
		}
	}

	videos, err := u.generatedVideos.ListByClientID(ctx, draft.ClientID)
	if err != nil {
		log.Printf("attach cached media: list videos for client %d: %v", draft.ClientID, err)
	} else {
		for _, vid := range videos {
			if !mediaAttachable(vid.Status, vid.PostDraftID, vid.VariationIndex, draft.Variation, vid.UserID, draft.UserID) {
				continue
			}
			if err := u.generatedVideos.AttachToPostDraft(ctx, vid.ID, draft.ID); err != nil {
				log.Printf("attach cached video %d to draft %d: %v", vid.ID, draft.ID, err)
				continue
			}
			attached = true
		}
	}

	return attached || u.draftHasMedia(ctx, draft.ID)
}

// draftHasMedia reports whether the draft already has an image or video
// attached, which is what decides whether it can be published to
// Instagram/TikTok.
func (u *BotUseCase) draftHasMedia(ctx context.Context, draftID int64) bool {
	images, err := u.generatedImages.ListByPostDraftID(ctx, draftID)
	if err == nil && len(images) > 0 {
		return true
	}
	videos, err := u.generatedVideos.ListByPostDraftID(ctx, draftID)
	return err == nil && len(videos) > 0
}
