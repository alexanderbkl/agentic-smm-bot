package application

import (
	"context"
	"errors"
	"testing"

	"github.com/alexanderbkl/agentic-smm-bot/internal/domain"
	"github.com/alexanderbkl/agentic-smm-bot/internal/ports"
)

type modifyingLLM struct{ scriptedCreativeLLM }

func (*modifyingLLM) ModifyPostIdea(_ context.Context, _, _, _ string) (*ports.PostVariation, error) {
	return &ports.PostVariation{Caption: "modified"}, nil
}

type memContentSessions struct {
	rows []*domain.ContentSession
}

func (m *memContentSessions) Create(_ context.Context, s *domain.ContentSession) error {
	s.ID = int64(len(m.rows) + 1)
	c := *s
	m.rows = append(m.rows, &c)
	return nil
}
func (m *memContentSessions) FindByID(_ context.Context, id int64) (*domain.ContentSession, error) {
	for _, r := range m.rows {
		if r.ID == id {
			c := *r
			return &c, nil
		}
	}
	return nil, domain.ErrContentSessionNotFound
}
func (m *memContentSessions) ListByClientID(_ context.Context, clientID int64, limit, offset int) ([]domain.ContentSession, int64, error) {
	var out []domain.ContentSession
	for i := len(m.rows) - 1; i >= 0; i-- {
		if m.rows[i].ClientID == clientID {
			out = append(out, *m.rows[i])
		}
	}
	return out, int64(len(out)), nil
}
func (m *memContentSessions) UpdateVariations(_ context.Context, id int64, instr string, v []domain.ContentSessionVariation) error {
	for _, r := range m.rows {
		if r.ID == id {
			r.Instructions, r.Variations = instr, v
			return nil
		}
	}
	return domain.ErrContentSessionNotFound
}
func (m *memContentSessions) UpdateStatus(_ context.Context, id int64, status string) error {
	for _, r := range m.rows {
		if r.ID == id {
			r.Status = status
			return nil
		}
	}
	return domain.ErrContentSessionNotFound
}

func TestWebContentSessionLifecycle(t *testing.T) {
	ctx := context.Background()
	clients := newFakeClientRepository()
	clients.clientsByID[3] = &domain.Client{ID: 3, UserID: 1, Name: "Shop", Language: "es", Material: "Shoes"}
	w := NewWebUseCase(newFakeUserRepository(), clients, &modifyingLLM{}, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil)
	repo := &memContentSessions{}
	w.SetContentSessions(repo)

	_, id, err := w.GenerateNewsjackIdeasSession(ctx, 1, 3, "AI everywhere", "en", "")
	if err != nil || id == 0 {
		t.Fatalf("generate: id=%d err=%v", id, err)
	}
	if got := repo.rows[0]; got.Topic != "AI everywhere" || len(got.Variations) != 3 || got.Kind != domain.ContentSessionKindNewsjack {
		t.Fatalf("unexpected session %+v", got)
	}

	list, total, err := w.ListContentSessions(ctx, 1, 3, 0, 0)
	if err != nil || total != 1 || len(list) != 1 {
		t.Fatalf("list: %v %d %d", err, total, len(list))
	}
	if _, _, err := w.ListContentSessions(ctx, 2, 3, 0, 0); !errors.Is(err, ErrForbidden) {
		t.Fatalf("expected forbidden, got %v", err)
	}

	if _, err := w.ModifyPostIdeaInSession(ctx, 1, 3, id, 5, "orig", "shorter", ""); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("expected invalid index, got %v", err)
	}
	if _, err := w.ModifyPostIdeaInSession(ctx, 2, 3, id, 0, "orig", "shorter", ""); !errors.Is(err, ErrForbidden) {
		t.Fatalf("expected forbidden, got %v", err)
	}
	updated, err := w.ModifyPostIdeaInSession(ctx, 1, 3, id, 1, "orig", "shorter", "")
	if err != nil {
		t.Fatalf("modify: %v", err)
	}
	if repo.rows[0].Variations[1].Caption != updated.Caption || repo.rows[0].Instructions != "shorter" {
		t.Fatalf("session not updated: %+v", repo.rows[0])
	}

	w.CompleteContentSession(ctx, 2, 3, id)
	if repo.rows[0].Status != domain.ContentSessionStatusActive {
		t.Fatal("foreign user must not complete the session")
	}
	w.CompleteContentSession(ctx, 1, 3, id)
	if repo.rows[0].Status != domain.ContentSessionStatusCompleted {
		t.Fatal("session not completed")
	}
}
