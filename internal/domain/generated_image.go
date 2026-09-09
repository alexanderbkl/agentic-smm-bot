package domain

import (
	"errors"
	"time"
)

const (
	// ImageStatusCached marks an image that has been generated and stored
	// on disk/DB but not yet attached to a saved post draft. It only lives
	// in the wizard's cache until the user decides what to do with it.
	ImageStatusCached = "cached"
	// ImageStatusSaved marks an image the user explicitly chose to keep
	// for a post (linked to a post_drafts row).
	ImageStatusSaved = "saved"
	// ImageStatusDiscarded marks an image the user discarded/deleted; rows
	// in this state are removed rather than kept around, but the constant
	// is used transiently while performing the deletion.
	ImageStatusDiscarded = "discarded"
	// ImageStatusGenerating marks a row created up front by the web API
	// (see internal/adapters/httpapi) before the ImageProvider call
	// completes, so a client polling GET /api/v1/images/{id} can observe
	// generation in progress. Telegram's synchronous-reply flow doesn't
	// need this state since it only persists a row once generation
	// succeeds.
	ImageStatusGenerating = "generating"
	// ImageStatusFailed marks a row whose ImageProvider call errored out,
	// so the web API can report the failure instead of leaving the
	// client polling forever.
	ImageStatusFailed = "failed"
)

// ErrGeneratedImageNotFound is returned when a generated image lookup finds
// no matching record.
var ErrGeneratedImageNotFound = errors.New("generated image not found")

// GeneratedImage represents an image produced by an image-generation
// provider (DALL-E, ...) from a post draft's image prompt. The
// prompt text and the absolute path to the stored file are persisted so the
// image can be re-displayed, attached to a post, or cleaned up later.
type GeneratedImage struct {
	ID          int64
	ClientID    int64
	UserID      int64
	PostDraftID *int64
	// VariationIndex records which of the 3 wizard post variations (0-2)
	// this image was generated for, so it can be re-linked to a saved post
	// draft later even if that draft doesn't exist yet at generation time.
	VariationIndex int
	Provider       string
	Prompt         string
	FilePath       string
	CostUSD        *float64
	Status         string
	CreatedAt      time.Time
	UpdatedAt      time.Time
}
