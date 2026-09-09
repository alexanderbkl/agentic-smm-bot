package domain

import (
	"errors"
	"time"
)

const (
	// VideoStatusCached marks a video that has been generated and stored
	// on disk/DB but not yet attached to a saved post draft. It only lives
	// in the wizard's cache until the user decides what to do with it.
	VideoStatusCached = "cached"
	// VideoStatusSaved marks a video the user explicitly chose to keep
	// for a post (linked to a post_drafts row).
	VideoStatusSaved = "saved"
	// VideoStatusDiscarded marks a video the user discarded/deleted; rows
	// in this state are removed rather than kept around, but the constant
	// is used transiently while performing the deletion.
	VideoStatusDiscarded = "discarded"
	// VideoStatusGenerating marks a row created up front by the web API
	// (see internal/adapters/httpapi) before the VideoProvider call
	// completes, since fal.ai's Wan 2.5 generation is long-running (up to
	// ~3 minutes) and the backend has no webhook to push completion, so
	// the frontend must poll GET /api/v1/videos/{id} until the status
	// changes away from "generating".
	VideoStatusGenerating = "generating"
	// VideoStatusFailed marks a row whose VideoProvider call errored out,
	// so the web API can report the failure instead of leaving the
	// client polling forever.
	VideoStatusFailed = "failed"
)

// ErrGeneratedVideoNotFound is returned when a generated video lookup finds
// no matching record.
var ErrGeneratedVideoNotFound = errors.New("generated video not found")

// GeneratedVideo represents a video produced by a video-generation provider
// (Wan 2.5 via fal.ai, ...) from a previously generated image (image-to-
// video). The motion prompt text and the absolute path to the stored file
// are persisted so the video can be re-displayed, attached to a post, or
// cleaned up later.
type GeneratedVideo struct {
	ID          int64
	ClientID    int64
	UserID      int64
	PostDraftID *int64
	// GeneratedImageID links back to the source image this video was
	// generated from, for traceability. It is nullable (ON DELETE SET
	// NULL) since the source image may later be discarded/deleted
	// independently of the video.
	GeneratedImageID *int64
	// VariationIndex records which of the 3 wizard post variations (0-2)
	// this video was generated for, so it can be re-linked to a saved post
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
