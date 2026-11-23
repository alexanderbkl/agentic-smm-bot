package jobs

import (
	"context"
	"errors"
	"testing"

	"github.com/alexanderbkl/agentic-smm-bot/internal/domain"
	"github.com/alexanderbkl/agentic-smm-bot/internal/ports"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"
)

type fakePostDrafts struct {
	ports.PostDraftRepository
	draft    *domain.PostDraft
	statuses []string
}

func (f *fakePostDrafts) FindByID(context.Context, int64) (*domain.PostDraft, error) {
	if f.draft == nil {
		return nil, domain.ErrPostDraftNotFound
	}
	return f.draft, nil
}

func (f *fakePostDrafts) UpdateStatus(_ context.Context, _ int64, status string) error {
	f.statuses = append(f.statuses, status)
	return nil
}

type fakeClients struct {
	ports.ClientRepository
	client *domain.Client
}

func (f *fakeClients) FindByID(context.Context, int64) (*domain.Client, error) { return f.client, nil }

type noImages struct{ ports.GeneratedImageRepository }

func (noImages) ListByPostDraftID(context.Context, int64) ([]domain.GeneratedImage, error) {
	return nil, nil
}

type noVideos struct{ ports.GeneratedVideoRepository }

func (noVideos) ListByPostDraftID(context.Context, int64) ([]domain.GeneratedVideo, error) {
	return nil, nil
}

type countingPublisher struct {
	ports.SocialPublisher
	calls int
}

func (p *countingPublisher) PublishPost(context.Context, *domain.Client, ports.PublishOptions) (string, error) {
	p.calls++
	return "media-1", nil
}

type countingTelegram struct {
	ports.TelegramSender
	sent int
}

func (t *countingTelegram) SendMessage(int64, string) error {
	t.sent++
	return nil
}

// A draft without media can never be published to Instagram. It used to be
// retried 25 times, logging the error and messaging the user every time.
func TestPublishPostCancelsDraftWithoutMedia(t *testing.T) {
	account, token := "acct", "token"
	drafts := &fakePostDrafts{draft: &domain.PostDraft{ID: 113, ClientID: 8, Status: domain.PostDraftStatusScheduled}}
	publisher := &countingPublisher{}
	tg := &countingTelegram{}
	worker := &PublishPostWorker{
		Publishers:      map[string]ports.SocialPublisher{ports.PublisherInstagram: publisher},
		PostDrafts:      drafts,
		GeneratedImages: noImages{},
		GeneratedVideos: noVideos{},
		Clients:         &fakeClients{client: &domain.Client{ID: 8, InstagramAccountID: &account, InstagramAccessToken: &token}},
		Telegram:        tg,
	}

	err := worker.Work(context.Background(), &river.Job[PublishPostArgs]{
		JobRow: &rivertype.JobRow{},
		Args:   PublishPostArgs{PostDraftID: 113, ChatID: 42, Platform: ports.PublisherInstagram},
	})

	var cancel *rivertype.JobCancelError
	if !errors.As(err, &cancel) {
		t.Fatalf("error = %v, want a river.JobCancel error", err)
	}
	if publisher.calls != 0 {
		t.Fatal("publisher must not be called without media")
	}
	if tg.sent != 1 {
		t.Fatalf("sent %d messages, want 1", tg.sent)
	}
	if len(drafts.statuses) != 1 || drafts.statuses[0] != domain.PostDraftStatusDraft {
		t.Fatalf("draft statuses = %v, want reset to draft so it can be rescheduled", drafts.statuses)
	}
}

func TestPublishPostCancelsDeletedDraft(t *testing.T) {
	worker := &PublishPostWorker{PostDrafts: &fakePostDrafts{}}
	err := worker.Work(context.Background(), &river.Job[PublishPostArgs]{
		JobRow: &rivertype.JobRow{},
		Args:   PublishPostArgs{PostDraftID: 5},
	})
	var cancel *rivertype.JobCancelError
	if !errors.As(err, &cancel) {
		t.Fatalf("error = %v, want a river.JobCancel error", err)
	}
}
