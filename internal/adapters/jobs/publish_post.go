// Package jobs contains the River-backed background job queue used to
// durably schedule work (currently: publishing a scheduled post draft) so
// it survives process restarts/crashes. River persists jobs in Postgres
// (see database/migrations/000010_create_river_job_queue_tables.up.sql),
// so once a job is enqueued in the same transaction as its triggering
// domain change, it is guaranteed to run even if the process is killed
// before it gets the chance (transactional outbox / transactional
// enqueueing pattern).
package jobs

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"

	"github.com/alexanderbkl/agentic-smm-bot/internal/domain"
	"github.com/alexanderbkl/agentic-smm-bot/internal/infrastructure/i18n"
	"github.com/alexanderbkl/agentic-smm-bot/internal/ports"
	"github.com/riverqueue/river"
)

// QueueDefault is the River queue used for all jobs in this package. A
// dedicated queue name is kept (rather than River's built-in "default")
// so future job kinds (e.g. LinkedIn/YouTube publishing) can share it or
// be split into their own queues without touching this constant.
const QueueDefault = "default"

// PublishPostArgs is the payload for a "publish_post" River job: it
// identifies the post draft to publish and the chat to notify with the
// outcome, since the worker runs with no in-flight Telegram update to
// reply to.
type PublishPostArgs struct {
	PostDraftID int64 `json:"post_draft_id"`
	ChatID      int64 `json:"chat_id"`
	// Platform selects which ports.SocialPublisher (keyed by
	// ports.PublisherInstagram/ports.PublisherTikTok/ports.PublisherLinkedIn)
	// to publish through. LinkedIn has no native scheduling API for
	// personal profiles, so a job scheduled for LinkedIn simply fires the
	// publisher at the user-chosen UTC time.
	// Left empty for jobs enqueued before this field existed (or without an
	// explicit platform), in which case the worker defaults to
	// ports.PublisherInstagram unless the client only has TikTok/LinkedIn
	// connected.
	Platform string `json:"platform,omitempty"`
}

// Kind implements river.JobArgs.
func (PublishPostArgs) Kind() string { return "publish_post" }

// InsertOpts implements river.JobArgsWithInsertOpts, routing every
// publish_post job onto QueueDefault.
func (PublishPostArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{Queue: QueueDefault}
}

// PublishPostWorker publishes a scheduled post draft to its client's
// configured social platform (currently Instagram) by reusing the same
// ports.SocialPublisher/ports.PostDraftRepository/ports.GeneratedImageRepository/
// ports.GeneratedVideoRepository ports already used by the synchronous
// "Publish now" flow in internal/application. It notifies the original
// chat of the outcome via ports.TelegramSender, since scheduled jobs run
// detached from any Telegram update.
type PublishPostWorker struct {
	river.WorkerDefaults[PublishPostArgs]

	Publishers      map[string]ports.SocialPublisher
	PostDrafts      ports.PostDraftRepository
	GeneratedImages ports.GeneratedImageRepository
	GeneratedVideos ports.GeneratedVideoRepository
	Clients         ports.ClientRepository
	Users           ports.UserRepository
	ObjectStorage   ports.ObjectStorage
	Telegram        ports.TelegramSender
}

// Work implements river.Worker. Returning an error causes River to retry
// the job according to its configured backoff policy; failures no retry
// can fix are cancelled instead (see cancelPermanent). The outcome is
// always reported back to the user's chat.
func (w *PublishPostWorker) Work(ctx context.Context, job *river.Job[PublishPostArgs]) error {
	lang := i18n.Default

	draft, err := w.PostDrafts.FindByID(ctx, job.Args.PostDraftID)
	if err != nil {
		w.notify(job.Args.ChatID, i18n.T(lang, "post.publish_failed", ports.PlatformLabel(job.Args.Platform)))
		err = fmt.Errorf("find post draft %d: %w", job.Args.PostDraftID, err)
		if errors.Is(err, domain.ErrPostDraftNotFound) {
			return river.JobCancel(err)
		}
		return err
	}

	if draft.Status == domain.PostDraftStatusPublished {
		// Already published (e.g. the user manually published it before
		// the scheduled time arrived); nothing left to do.
		return nil
	}

	if w.Users != nil {
		if user, err := w.Users.FindByTelegramID(ctx, job.Args.ChatID); err == nil && user != nil {
			lang = i18n.Normalize(user.PreferredLanguage)
		}
	}

	client, err := w.Clients.FindByID(ctx, draft.ClientID)
	if err != nil {
		w.notify(job.Args.ChatID, i18n.T(lang, "post.publish_failed", ports.PlatformLabel(job.Args.Platform)))
		return fmt.Errorf("find client %d: %w", draft.ClientID, err)
	}

	platform := job.Args.Platform
	if platform == "" {
		// Jobs enqueued without an explicit platform publish to Instagram,
		// unless the client is only connected to TikTok or LinkedIn.
		platform = ports.PublisherInstagram
		switch {
		case client.HasInstagramCredentials():
		case client.HasTikTokCredentials():
			platform = ports.PublisherTikTok
		case client.HasLinkedInCredentials():
			platform = ports.PublisherLinkedIn
		}
	}

	switch platform {
	case ports.PublisherTikTok:
		if !client.HasTikTokCredentials() {
			w.notify(job.Args.ChatID, i18n.T(lang, "post.publish_missing_credentials", ports.PlatformLabel(job.Args.Platform)))
			return w.cancelPermanent(ctx, draft.ID, fmt.Errorf("client %d has no tiktok credentials", client.ID))
		}
	case ports.PublisherLinkedIn:
		if !client.HasLinkedInCredentials() {
			w.notify(job.Args.ChatID, i18n.T(lang, "post.publish_missing_credentials", ports.PlatformLabel(job.Args.Platform)))
			return w.cancelPermanent(ctx, draft.ID, fmt.Errorf("client %d has no linkedin credentials", client.ID))
		}
	default:
		platform = ports.PublisherInstagram
		if !client.HasInstagramCredentials() {
			w.notify(job.Args.ChatID, i18n.T(lang, "post.publish_missing_credentials", ports.PlatformLabel(job.Args.Platform)))
			return w.cancelPermanent(ctx, draft.ID, fmt.Errorf("client %d has no instagram credentials", client.ID))
		}
	}

	publisher := w.Publishers[platform]
	if publisher == nil {
		w.notify(job.Args.ChatID, i18n.T(lang, "post.publish_not_configured"))
		return w.cancelPermanent(ctx, draft.ID, fmt.Errorf("no publisher configured for platform %q", platform))
	}

	videos, err := w.GeneratedVideos.ListByPostDraftID(ctx, draft.ID)
	if err != nil {
		w.notify(job.Args.ChatID, i18n.T(lang, "post.publish_failed", ports.PlatformLabel(job.Args.Platform)))
		return fmt.Errorf("list videos for post draft %d: %w", draft.ID, err)
	}

	images, err := w.GeneratedImages.ListByPostDraftID(ctx, draft.ID)
	if err != nil {
		w.notify(job.Args.ChatID, i18n.T(lang, "post.publish_failed", ports.PlatformLabel(job.Args.Platform)))
		return fmt.Errorf("list images for post draft %d: %w", draft.ID, err)
	}

	// LinkedIn is the only platform that can publish a text-only post.
	if len(videos) == 0 && len(images) == 0 && platform != ports.PublisherLinkedIn {
		w.notify(job.Args.ChatID, i18n.T(lang, "post.publish_missing_media"))
		return w.cancelPermanent(ctx, draft.ID, fmt.Errorf("post draft %d has no attached images or videos", draft.ID))
	}

	opts := ports.PublishOptions{}
	// A video takes precedence over an image (it's generated from one, so
	// it's the more "final" content) and is published as an Instagram
	// Reel.
	if len(videos) > 0 {
		videoURL, err := w.resolvePublicVideoURL(ctx, draft.ID, videos[0])
		if err != nil {
			w.notify(job.Args.ChatID, i18n.T(lang, "post.publish_failed", ports.PlatformLabel(job.Args.Platform)))
			return fmt.Errorf("resolve public video url: %w", err)
		}
		opts.VideoURL = videoURL
	} else if len(images) > 0 {
		imageURL, err := w.resolvePublicImageURL(ctx, draft.ID, images[0])
		if err != nil {
			w.notify(job.Args.ChatID, i18n.T(lang, "post.publish_failed", ports.PlatformLabel(job.Args.Platform)))
			return fmt.Errorf("resolve public image url: %w", err)
		}
		opts.ImageURL = imageURL
	}

	// Omni-Channel Splitter: use the platform-specific caption variant,
	// falling back to the generic caption for older drafts.
	opts.Caption = draft.CaptionFor(platform)

	mediaID, err := publisher.PublishPost(ctx, client, opts)
	if err != nil {
		failKey := "post.publish_failed"
		if errors.Is(err, ports.ErrPublisherAuthExpired) {
			failKey = "post.publish_token_expired"
		}
		log.Printf("publish_post job failed for post draft %d (chat %d) on %s: %v", job.Args.PostDraftID, job.Args.ChatID, platform, err)
		w.notify(job.Args.ChatID, i18n.T(lang, failKey, ports.PlatformLabel(platform)))
		err = fmt.Errorf("publish post to %s: %w", platform, err)
		if errors.Is(err, ports.ErrPublisherAuthExpired) {
			return w.cancelPermanent(ctx, draft.ID, err)
		}
		return err
	}

	if err := w.PostDrafts.UpdateStatus(ctx, draft.ID, domain.PostDraftStatusPublished); err != nil {
		return fmt.Errorf("update post draft status: %w", err)
	}

	w.notify(job.Args.ChatID, i18n.T(lang, "post.published", ports.PlatformLabel(platform), mediaID))
	return nil
}

// cancelPermanent stops River from retrying a failure that no retry can fix
// (missing media or credentials, an expired token, no publisher). Returning
// a plain error made River retry such jobs up to 25 times over several
// weeks, logging the same error and re-sending the failure message on every
// attempt. The draft goes back to "draft" so it can be fixed and scheduled
// again; while it is "scheduled" it cannot be rescheduled.
func (w *PublishPostWorker) cancelPermanent(ctx context.Context, draftID int64, err error) error {
	if resetErr := w.PostDrafts.UpdateStatus(ctx, draftID, domain.PostDraftStatusDraft); resetErr != nil {
		log.Printf("publish_post: reset post draft %d to draft: %v", draftID, resetErr)
	}
	return river.JobCancel(err)
}

func (w *PublishPostWorker) notify(chatID int64, text string) {
	if w.Telegram == nil || chatID == 0 {
		return
	}
	// Best-effort: a failed notification shouldn't fail the job again.
	_ = w.Telegram.SendMessage(chatID, text)
}

// resolvePublicImageURL mirrors
// application.BotUseCase.resolvePublicImageURL: Meta's Graph API cannot
// fetch local file paths, so if a ports.ObjectStorage adapter is
// configured, the image is uploaded through it; otherwise an error is
// returned explaining that image hosting isn't configured.
func (w *PublishPostWorker) resolvePublicImageURL(ctx context.Context, postDraftID int64, img domain.GeneratedImage) (string, error) {
	if w.ObjectStorage == nil {
		return "", fmt.Errorf("no object storage adapter configured: cannot produce a public URL for a local image; configure S3_BUCKET/S3_PUBLIC_BASE_URL")
	}

	data, err := os.ReadFile(img.FilePath)
	if err != nil {
		return "", fmt.Errorf("read generated image file: %w", err)
	}

	ext := filepath.Ext(img.FilePath)
	contentType := "image/png"
	switch strings.ToLower(ext) {
	case ".jpg", ".jpeg":
		contentType = "image/jpeg"
	case ".webp":
		contentType = "image/webp"
	}

	key := fmt.Sprintf("post-drafts/%d/%s", postDraftID, filepath.Base(img.FilePath))
	return w.ObjectStorage.UploadPublic(ctx, key, data, contentType)
}

// resolvePublicVideoURL mirrors resolvePublicImageURL, but for a video
// attached to the post draft: it's uploaded through the same
// ports.ObjectStorage adapter so Meta's Graph API can fetch it as a Reel.
func (w *PublishPostWorker) resolvePublicVideoURL(ctx context.Context, postDraftID int64, vid domain.GeneratedVideo) (string, error) {
	if w.ObjectStorage == nil {
		return "", fmt.Errorf("no object storage adapter configured: cannot produce a public URL for a local video; configure S3_BUCKET/S3_PUBLIC_BASE_URL")
	}

	data, err := os.ReadFile(vid.FilePath)
	if err != nil {
		return "", fmt.Errorf("read generated video file: %w", err)
	}

	ext := filepath.Ext(vid.FilePath)
	contentType := "video/mp4"
	switch strings.ToLower(ext) {
	case ".mov":
		contentType = "video/quicktime"
	case ".webm":
		contentType = "video/webm"
	}

	key := fmt.Sprintf("post-drafts/%d/%s", postDraftID, filepath.Base(vid.FilePath))
	return w.ObjectStorage.UploadPublic(ctx, key, data, contentType)
}
