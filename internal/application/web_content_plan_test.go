package application

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/alexanderbkl/agentic-smm-bot/internal/domain"
	"github.com/alexanderbkl/agentic-smm-bot/internal/ports"
)

func ptrString(v string) *string { return &v }

func ptrBool(v bool) *bool { return &v }

func newWebPlanUseCase(t *testing.T) (*WebUseCase, *fakePostDraftRepository, *fakeClientRepository, *scriptedCreativeLLM) {
	t.Helper()
	clients := newFakeClientRepository()
	clients.clientsByID[3] = &domain.Client{ID: 3, UserID: 1, Name: "Shop", Language: "en"}
	postDrafts := newFakePostDraftRepository()
	llm := &scriptedCreativeLLM{}
	w := NewWebUseCase(newFakeUserRepository(), clients, llm, postDrafts, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil)
	w.SetAccounts(fakeAccounts{balance: 100}, nil)
	return w, postDrafts, clients, llm
}

func TestContentPlanCreateValidationAndSlots(t *testing.T) {
	ctx := context.Background()
	w, _, _, _ := newWebPlanUseCase(t)

	for _, in := range []ContentPlanInput{
		{ClientID: 3, Days: 5, PostsPerDay: 1},
		{ClientID: 3, Days: 7, PostsPerDay: 4},
		{ClientID: 3, Days: 7, PostsPerDay: 1, Kind: "audio"},
	} {
		if _, err := w.CreateContentPlan(ctx, 1, in); !errors.Is(err, ErrInvalidInput) {
			t.Fatalf("%+v: expected ErrInvalidInput, got %v", in, err)
		}
	}
	if _, err := w.CreateContentPlan(ctx, 2, ContentPlanInput{ClientID: 3, Days: 7, PostsPerDay: 1}); !errors.Is(err, ErrForbidden) {
		t.Fatalf("expected forbidden for another user's client, got %v", err)
	}

	plan, err := w.CreateContentPlan(ctx, 1, ContentPlanInput{
		ClientID: 3, Days: 7, PostsPerDay: 2, Kind: "image", Theme: "  launch  ",
	})
	if err != nil {
		t.Fatal(err)
	}
	if plan.Status != ContentPlanStatusDraft || plan.Theme != "launch" || plan.Kind != domain.UsageKindImage {
		t.Fatalf("unexpected plan %+v", plan)
	}
	if len(plan.Slots) != 14 {
		t.Fatalf("expected 14 slots, got %d", len(plan.Slots))
	}
	if !plan.Slots[0].At.After(time.Now()) {
		t.Fatalf("first slot should be in the future: %v", plan.Slots[0].At)
	}
	if !plan.Slots[0].Keep {
		t.Fatal("new slots should default to keep")
	}
	for i := 1; i < len(plan.Slots); i++ {
		if !plan.Slots[i].At.After(plan.Slots[i-1].At) {
			t.Fatalf("slots are not increasing at %d", i)
		}
	}
	if got := w.ListContentPlans(1); len(got) != 1 || got[0].ID != plan.ID {
		t.Fatalf("unexpected list %+v", got)
	}
	if _, err := w.GetContentPlan(2, plan.ID); !errors.Is(err, ErrContentPlanNotFound) {
		t.Fatalf("expected not found for another user, got %v", err)
	}
	if _, err := w.GetContentPlan(1, "missing"); !errors.Is(err, ErrContentPlanNotFound) {
		t.Fatalf("expected not found, got %v", err)
	}
	if err := w.DeleteContentPlan(1, plan.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := w.GetContentPlan(1, plan.ID); !errors.Is(err, ErrContentPlanNotFound) {
		t.Fatalf("deleted plan should be gone, got %v", err)
	}
}

func TestContentPlanPatchGenerateAndSaveGuards(t *testing.T) {
	ctx := context.Background()
	w, _, _, llm := newWebPlanUseCase(t)

	plan, err := w.CreateContentPlan(ctx, 1, ContentPlanInput{ClientID: 3, Days: 7, PostsPerDay: 1})
	if err != nil {
		t.Fatal(err)
	}

	updated, err := w.UpdateContentPlanSlot(1, plan.ID, 0, ContentPlanSlotPatch{
		Caption: ptrString("  hand written  "),
		Kind:    ptrString("text"),
	})
	if err != nil {
		t.Fatal(err)
	}
	slot := updated.Slots[0]
	if slot.Variation.Caption != "hand written" || slot.Kind != domain.UsageKindText || !slot.Generated || !slot.Keep {
		t.Fatalf("unexpected slot %+v", slot)
	}
	if slot.Variation.CaptionInstagram != "" || slot.Variation.CaptionTikTok != "" || slot.Variation.CaptionLinkedIn != "" {
		t.Fatalf("hand-written captions must clear platform variants: %+v", slot.Variation)
	}
	if _, err := w.UpdateContentPlanSlot(1, plan.ID, 99, ContentPlanSlotPatch{Keep: ptrBool(false)}); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("expected invalid slot index, got %v", err)
	}

	generated, err := w.GenerateContentPlanSlots(ctx, 1, plan.ID, []int{1, 2, 3, 4})
	if err != nil {
		t.Fatal(err)
	}
	if len(llm.ideaCalls) != 2 {
		t.Fatalf("expected one LLM call per three slots, got %d", len(llm.ideaCalls))
	}
	if !generated.Slots[1].Generated || !generated.Slots[4].Generated {
		t.Fatalf("slots were not generated: %+v", generated.Slots)
	}
	if generated.Slots[1].Variation.Caption == "" || generated.Slots[1].Variation.CaptionInstagram == "" {
		t.Fatalf("generated slot is missing captions: %+v", generated.Slots[1].Variation)
	}
	if _, err := w.GenerateContentPlanSlots(ctx, 2, plan.ID, nil); !errors.Is(err, ErrContentPlanNotFound) {
		t.Fatalf("expected not found for another user, got %v", err)
	}

	if _, err := w.SaveContentPlan(ctx, 1, plan.ID, true, 0); !errors.Is(err, ErrPublishNotConfigured) {
		t.Fatalf("expected ErrPublishNotConfigured without a job queue, got %v", err)
	}
}

func TestContentPlanGenerateAndSaveResetBusy(t *testing.T) {
	ctx := context.Background()
	w, postDrafts, _, _ := newWebPlanUseCase(t)
	w.jobs = &fakeJobEnqueuer{}

	plan, err := w.CreateContentPlan(ctx, 1, ContentPlanInput{ClientID: 3, Days: 7, PostsPerDay: 1})
	if err != nil {
		t.Fatal(err)
	}
	generated, err := w.GenerateContentPlanSlots(ctx, 1, plan.ID, []int{0})
	if err != nil {
		t.Fatal(err)
	}
	if generated.Busy {
		t.Fatal("generate response should not report the plan as busy")
	}

	// Saving a plan with nothing kept must return to draft and release busy.
	if _, err := w.UpdateContentPlanSlot(1, plan.ID, 0, ContentPlanSlotPatch{Keep: ptrBool(false)}); err != nil {
		t.Fatal(err)
	}
	empty, err := w.SaveContentPlan(ctx, 1, plan.ID, false, 0)
	if err != nil {
		t.Fatal(err)
	}
	if empty.Saved != 0 || empty.Plan.Status != ContentPlanStatusDraft || empty.Plan.Busy {
		t.Fatalf("unexpected empty save result %+v", empty)
	}
	if len(postDrafts.draftsByID) != 0 {
		t.Fatalf("empty save should not create drafts, got %d", len(postDrafts.draftsByID))
	}

	// Re-keeping the generated slot saves it and marks the plan saved.
	if _, err := w.UpdateContentPlanSlot(1, plan.ID, 0, ContentPlanSlotPatch{Keep: ptrBool(true)}); err != nil {
		t.Fatal(err)
	}
	saved, err := w.SaveContentPlan(ctx, 1, plan.ID, false, 0)
	if err != nil {
		t.Fatal(err)
	}
	if saved.Saved != 1 || saved.Plan.Status != ContentPlanStatusSaved || saved.Plan.Busy {
		t.Fatalf("unexpected save result %+v", saved)
	}
	if len(postDrafts.draftsByID) != 1 {
		t.Fatalf("expected one scheduled draft, got %d", len(postDrafts.draftsByID))
	}
}

func TestKeepStandaloneMediaCreatesDraft(t *testing.T) {
	ctx := context.Background()
	clients := newFakeClientRepository()
	clients.clientsByID[3] = &domain.Client{ID: 3, UserID: 1, Name: "Shop", Language: "en"}
	postDrafts := newFakePostDraftRepository()
	images := newFakeGeneratedImageRepository()
	videos := newFakeGeneratedVideoRepository()
	w := NewWebUseCase(newFakeUserRepository(), clients, nil, postDrafts, nil, images, nil, nil, videos, nil, nil, nil, nil, nil)

	image := &domain.GeneratedImage{ClientID: 3, UserID: 1, Provider: "test", Prompt: "a cat on a sofa", Status: domain.ImageStatusSaved, VariationIndex: -1}
	if err := images.Create(ctx, image); err != nil {
		t.Fatal(err)
	}
	if err := w.KeepImage(ctx, 1, image.ID, 0); err != nil {
		t.Fatal(err)
	}
	storedImage, _ := images.FindByID(ctx, image.ID)
	if storedImage.PostDraftID == nil || storedImage.Status != domain.ImageStatusSaved {
		t.Fatalf("image was not attached: %+v", storedImage)
	}
	draft, err := postDrafts.FindByID(ctx, *storedImage.PostDraftID)
	if err != nil || draft.Caption != "a cat on a sofa" || draft.ImagePrompt != "a cat on a sofa" {
		t.Fatalf("unexpected draft %+v err=%v", draft, err)
	}

	video := &domain.GeneratedVideo{ClientID: 3, UserID: 1, Provider: "test", Prompt: "a dog running", Status: domain.VideoStatusCached, VariationIndex: -1}
	if err := videos.Create(ctx, video); err != nil {
		t.Fatal(err)
	}
	if err := w.KeepVideo(ctx, 1, video.ID, 0); err != nil {
		t.Fatal(err)
	}
	storedVideo, _ := videos.FindByID(ctx, video.ID)
	if storedVideo.PostDraftID == nil {
		t.Fatalf("video was not attached: %+v", storedVideo)
	}
	videoDraft, err := postDrafts.FindByID(ctx, *storedVideo.PostDraftID)
	if err != nil || videoDraft.Caption != "a dog running" {
		t.Fatalf("unexpected video draft %+v err=%v", videoDraft, err)
	}

	if err := w.KeepImage(ctx, 2, image.ID, 0); !errors.Is(err, ErrForbidden) {
		t.Fatalf("expected forbidden for another user's image, got %v", err)
	}

	// Deleting a draft mirrors the bot: its attached media is removed too.
	if err := w.DeleteDraft(ctx, 1, *storedImage.PostDraftID); err != nil {
		t.Fatal(err)
	}
	if _, err := images.FindByID(ctx, image.ID); !errors.Is(err, domain.ErrGeneratedImageNotFound) {
		t.Fatalf("expected attached image to be deleted with the draft, got %v", err)
	}
	if _, err := postDrafts.FindByID(ctx, *storedImage.PostDraftID); !errors.Is(err, domain.ErrPostDraftNotFound) {
		t.Fatalf("expected draft to be deleted, got %v", err)
	}
}

type recordingModifyLLM struct {
	fakeLLMProvider
	instructions string
	cost         *float64
}

func (m *recordingModifyLLM) ModifyPostIdea(_ context.Context, _, original, instructions string) (*ports.PostVariation, error) {
	m.instructions = instructions
	if original == "" {
		return nil, errors.New("missing original text")
	}
	return &ports.PostVariation{
		Caption:          "rewritten caption",
		CaptionInstagram: "rewritten ig",
		CaptionTikTok:    "rewritten tt",
		Hashtags:         []string{"#new"},
		CostUSD:          m.cost,
	}, nil
}

func TestDraftTextEditing(t *testing.T) {
	ctx := context.Background()
	clients := newFakeClientRepository()
	clients.clientsByID[3] = &domain.Client{ID: 3, UserID: 1, Name: "Shop", Language: "en"}
	postDrafts := newFakePostDraftRepository()
	cost := 0.01
	llm := &recordingModifyLLM{cost: &cost}
	w := NewWebUseCase(newFakeUserRepository(), clients, llm, postDrafts, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil)
	w.SetAccounts(fakeAccounts{balance: 100}, nil)

	draft := &domain.PostDraft{
		ClientID: 3, UserID: 1, Caption: "old", CaptionInstagram: "old ig", Hashtags: "#a #b",
		Status: domain.PostDraftStatusDraft,
	}
	if err := postDrafts.Create(ctx, draft); err != nil {
		t.Fatal(err)
	}

	updated, err := w.UpdateDraftText(ctx, 1, draft.ID, DraftTextInput{
		Caption: "  new  ", CaptionInstagram: "new ig", Hashtags: []string{"#x", "#y"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if updated.Caption != "new" || updated.CaptionInstagram != "new ig" || updated.Hashtags != "#x #y" {
		t.Fatalf("unexpected update %+v", updated)
	}
	if _, err := w.UpdateDraftText(ctx, 1, draft.ID, DraftTextInput{}); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput for empty text, got %v", err)
	}

	rewritten, err := w.RewriteDraftText(ctx, 1, draft.ID, "  make it shorter ", "")
	if err != nil {
		t.Fatal(err)
	}
	if rewritten.Caption != "rewritten caption" || rewritten.CaptionTikTok != "rewritten tt" || rewritten.Hashtags != "#new" {
		t.Fatalf("unexpected rewrite %+v", rewritten)
	}
	if llm.instructions != "make it shorter" {
		t.Fatalf("instructions were not trimmed: %q", llm.instructions)
	}
	if _, err := w.RewriteDraftText(ctx, 1, draft.ID, "  ", ""); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput for blank instructions, got %v", err)
	}

	stored, _ := postDrafts.FindByID(ctx, draft.ID)
	stored.Status = domain.PostDraftStatusPublished
	if _, err := w.UpdateDraftText(ctx, 1, draft.ID, DraftTextInput{Caption: "x"}); !errors.Is(err, ErrPostAlreadyPublished) {
		t.Fatalf("expected ErrPostAlreadyPublished, got %v", err)
	}
	if _, err := w.RewriteDraftText(ctx, 1, draft.ID, "x", ""); !errors.Is(err, ErrPostAlreadyPublished) {
		t.Fatalf("expected ErrPostAlreadyPublished, got %v", err)
	}
	if _, err := w.RegenerateDraftMedia(ctx, 1, draft.ID, ""); !errors.Is(err, ErrPostAlreadyPublished) {
		t.Fatalf("expected ErrPostAlreadyPublished, got %v", err)
	}
}
