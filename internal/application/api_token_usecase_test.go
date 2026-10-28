package application

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/alexanderbkl/agentic-smm-bot/internal/domain"
	"github.com/alexanderbkl/agentic-smm-bot/internal/ports"
)

type memAPITokens struct {
	rows    map[int64]*domain.APIToken
	nextID  int64
	touches int
}

func newMemAPITokens() *memAPITokens { return &memAPITokens{rows: map[int64]*domain.APIToken{}} }

func (m *memAPITokens) Create(_ context.Context, t *domain.APIToken) error {
	m.nextID++
	t.ID = m.nextID
	t.CreatedAt = time.Now()
	cp := *t
	m.rows[t.ID] = &cp
	return nil
}
func (m *memAPITokens) ListByUserID(_ context.Context, userID int64) ([]domain.APIToken, error) {
	var out []domain.APIToken
	for _, t := range m.rows {
		if t.UserID == userID {
			out = append(out, *t)
		}
	}
	return out, nil
}
func (m *memAPITokens) Delete(_ context.Context, userID, id int64) error {
	t, ok := m.rows[id]
	if !ok || t.UserID != userID {
		return domain.ErrAPITokenNotFound
	}
	delete(m.rows, id)
	return nil
}
func (m *memAPITokens) GetByHash(_ context.Context, h string) (*domain.APIToken, error) {
	for _, t := range m.rows {
		if t.TokenHash == h {
			cp := *t
			return &cp, nil
		}
	}
	return nil, domain.ErrAPITokenNotFound
}
func (m *memAPITokens) UpdateLastUsed(_ context.Context, id int64, at time.Time) error {
	m.touches++
	m.rows[id].LastUsedAt = &at
	return nil
}

type memUsers struct{ ports.UserRepository }

func (memUsers) FindByID(_ context.Context, id int64) (*domain.User, error) {
	if id == 404 {
		return nil, domain.ErrUserNotFound
	}
	return &domain.User{ID: id, TelegramID: id * 100}, nil
}

func TestAPITokenLifecycle(t *testing.T) {
	repo := newMemAPITokens()
	uc := NewAPITokenUseCase(repo, memUsers{})
	ctx := context.Background()

	created, err := uc.GenerateToken(ctx, 1, "  Zapier  ", nil)
	if err != nil {
		t.Fatalf("generate: %v", err)
	}
	raw := created.RawToken
	if !strings.HasPrefix(raw, domain.APITokenPrefix) || len(raw) != len(domain.APITokenPrefix)+64 {
		t.Fatalf("unexpected raw token %q", raw)
	}
	if created.Token.Name != "Zapier" || !strings.HasPrefix(raw, created.Token.Prefix) || len(created.Token.Prefix) != len(domain.APITokenPrefix)+8 {
		t.Fatalf("unexpected token %+v", created.Token)
	}
	stored := repo.rows[created.Token.ID]
	if stored.TokenHash == raw || stored.TokenHash != HashAPIToken(raw) {
		t.Fatalf("raw token must not be stored; got hash %q", stored.TokenHash)
	}

	got, err := uc.ValidateToken(ctx, raw)
	if err != nil || got.UserID != 1 || got.TelegramID != 100 || got.Token.TokenHash != "" {
		t.Fatalf("validate: %+v %v", got, err)
	}
	last := "0"
	if raw[len(raw)-1] == '0' {
		last = "1"
	}
	if _, err := uc.ValidateToken(ctx, raw[:len(raw)-1]+last); !errors.Is(err, domain.ErrAPITokenNotFound) {
		t.Fatalf("tampered token should fail, got %v", err)
	}
	if _, err := uc.ValidateToken(ctx, "eyJhbGciOi"); !errors.Is(err, domain.ErrAPITokenNotFound) {
		t.Fatalf("non-api token should fail, got %v", err)
	}

	list, _ := uc.ListTokens(ctx, 1)
	if len(list) != 1 || list[0].TokenHash != "" {
		t.Fatalf("list must hide hash: %+v", list)
	}

	if err := uc.TouchLastUsed(ctx, &got.Token); err != nil || repo.touches != 1 {
		t.Fatalf("touch: %v (%d)", err, repo.touches)
	}
	got, _ = uc.ValidateToken(ctx, raw)
	_ = uc.TouchLastUsed(ctx, &got.Token)
	if repo.touches != 1 {
		t.Fatalf("touch should be throttled, got %d writes", repo.touches)
	}

	if err := uc.RevokeToken(ctx, 2, created.Token.ID); !errors.Is(err, domain.ErrAPITokenNotFound) {
		t.Fatalf("other user must not revoke: %v", err)
	}
	if err := uc.RevokeToken(ctx, 1, created.Token.ID); err != nil {
		t.Fatalf("revoke: %v", err)
	}
	if _, err := uc.ValidateToken(ctx, raw); !errors.Is(err, domain.ErrAPITokenNotFound) {
		t.Fatalf("revoked token must fail, got %v", err)
	}
}

func TestAPITokenDeletedUserRejected(t *testing.T) {
	uc := NewAPITokenUseCase(newMemAPITokens(), memUsers{})
	created, err := uc.GenerateToken(context.Background(), 404, "orphan", nil)
	if err != nil {
		t.Fatalf("generate: %v", err)
	}
	if _, err := uc.ValidateToken(context.Background(), created.RawToken); !errors.Is(err, domain.ErrAPITokenNotFound) {
		t.Fatalf("token of missing user must be rejected, got %v", err)
	}
}

func TestAPITokenExpiryAndValidation(t *testing.T) {
	repo := newMemAPITokens()
	uc := NewAPITokenUseCase(repo, memUsers{})
	ctx := context.Background()
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	uc.now = func() time.Time { return now }

	past := now.Add(-time.Hour)
	if _, err := uc.GenerateToken(ctx, 1, "x", &past); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("past expiry should be rejected, got %v", err)
	}
	if _, err := uc.GenerateToken(ctx, 1, " ", nil); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("blank name should be rejected, got %v", err)
	}
	if _, err := uc.GenerateToken(ctx, 1, strings.Repeat("a", 101), nil); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("long name should be rejected, got %v", err)
	}

	future := now.Add(time.Hour)
	created, err := uc.GenerateToken(ctx, 1, "ci", &future)
	if err != nil {
		t.Fatalf("generate: %v", err)
	}
	if _, err := uc.ValidateToken(ctx, created.RawToken); err != nil {
		t.Fatalf("should be valid before expiry: %v", err)
	}
	now = future
	if _, err := uc.ValidateToken(ctx, created.RawToken); !errors.Is(err, domain.ErrAPITokenExpired) {
		t.Fatalf("should be expired, got %v", err)
	}

	for i := 1; i < MaxAPITokensPerUser; i++ {
		if _, err := uc.GenerateToken(ctx, 1, "t", nil); err != nil {
			t.Fatalf("generate %d: %v", i, err)
		}
	}
	if _, err := uc.GenerateToken(ctx, 1, "over", nil); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("cap should be enforced, got %v", err)
	}
}
