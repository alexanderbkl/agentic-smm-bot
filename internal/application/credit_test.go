package application

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/alexanderbkl/agentic-smm-bot/internal/domain"
)

type fakeAccounts struct {
	balance float64
	role    string
}

func (f fakeAccounts) Get(context.Context, int64) (*domain.Account, error) {
	return &domain.Account{Role: f.role, CreditBalanceUSD: f.balance}, nil
}
func (fakeAccounts) ListUsers(context.Context, string, int, int) ([]domain.AdminUserRow, int64, error) {
	return nil, 0, nil
}
func (fakeAccounts) SetTimezone(context.Context, int64, string) error       { return nil }
func (fakeAccounts) SetCreditBalance(context.Context, int64, float64) error { return nil }
func (fakeAccounts) AddStarPayment(context.Context, int64, string, int, float64) (bool, error) {
	return true, nil
}
func (fakeAccounts) SetRole(context.Context, int64, string) error { return nil }
func (f fakeAccounts) CountAdmins(context.Context) (int, error) {
	if f.role == domain.RoleAdmin {
		return 1, nil
	}
	return 0, nil
}

func TestUsageBounds(t *testing.T) {
	// Sunday 2026-10-11 13:55 UTC.
	b := usageBounds(time.Date(2026, 10, 11, 13, 55, 0, 0, time.UTC))
	if want := time.Date(2026, 10, 11, 0, 0, 0, 0, time.UTC); !b.Day.Equal(want) {
		t.Errorf("day = %v, want %v", b.Day, want)
	}
	if want := time.Date(2026, 10, 5, 0, 0, 0, 0, time.UTC); !b.Week.Equal(want) {
		t.Errorf("week = %v, want %v (Monday)", b.Week, want)
	}
	if want := time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC); !b.Month.Equal(want) {
		t.Errorf("month = %v, want %v", b.Month, want)
	}
}

func TestRequireCredit(t *testing.T) {
	ctx := context.Background()
	if err := requireCredit(ctx, nil, 1, 1); err != nil {
		t.Fatalf("nil accounts should skip check: %v", err)
	}
	for _, tc := range []struct {
		name     string
		balance  float64
		estimate float64
		wantErr  bool
	}{
		{"default zero credit is blocked", 0, 0.04, true},
		{"zero estimate still needs positive balance", 0, 0, true},
		{"below estimate", 0.03, 0.04, true},
		{"covers estimate", 10.5, 0.04, false},
		{"exactly estimate", 0.04, 0.04, false},
	} {
		err := requireCredit(ctx, fakeAccounts{balance: tc.balance}, 1, tc.estimate)
		if (err != nil) != tc.wantErr {
			t.Errorf("%s: err = %v, wantErr %v", tc.name, err, tc.wantErr)
		}
		if err != nil && !errors.Is(err, domain.ErrInsufficientCredit) {
			t.Errorf("%s: error should match ErrInsufficientCredit: %v", tc.name, err)
		}
	}
}

func TestIsAdminAndValidCredit(t *testing.T) {
	ids := toIDSet([]int64{42})
	if !isAdmin(ids, 42, domain.RoleUser) || !isAdmin(ids, 7, domain.RoleAdmin) || isAdmin(ids, 7, domain.RoleUser) {
		t.Error("isAdmin should accept env IDs or admin role only")
	}
	for amount, want := range map[float64]bool{0: true, 10.5: true, -1: false, maxCreditUSD + 1: false} {
		if validCredit(amount) != want {
			t.Errorf("validCredit(%v) = %v, want %v", amount, !want, want)
		}
	}
}

func TestWebUseCaseAdminRequiresAdmin(t *testing.T) {
	w := &WebUseCase{users: stubUsers{}, accounts: fakeAccounts{role: domain.RoleUser}, adminIDs: toIDSet(nil)}
	if _, _, err := w.AdminListUsers(context.Background(), 1, "", 1, 20); !errors.Is(err, ErrForbidden) {
		t.Fatalf("non-admin list err = %v, want ErrForbidden", err)
	}
	if err := w.AdminSetCredit(context.Background(), 1, 2, 10); !errors.Is(err, ErrForbidden) {
		t.Fatalf("non-admin set err = %v, want ErrForbidden", err)
	}
	w.accounts = fakeAccounts{role: domain.RoleAdmin}
	if err := w.AdminSetCredit(context.Background(), 1, 2, -5); !errors.Is(err, ErrInvalidCredit) {
		t.Fatalf("negative credit err = %v, want ErrInvalidCredit", err)
	}
	if err := w.AdminSetCredit(context.Background(), 1, 2, 10.5); err != nil {
		t.Fatalf("admin set credit: %v", err)
	}
}

type stubUsers struct{}

func (stubUsers) FindByTelegramID(context.Context, int64) (*domain.User, error) {
	return &domain.User{ID: 1, TelegramID: 1}, nil
}
func (stubUsers) FindByID(context.Context, int64) (*domain.User, error) {
	return &domain.User{ID: 1, TelegramID: 1}, nil
}
func (stubUsers) Create(context.Context, *domain.User) error                { return nil }
func (stubUsers) UpdateLastSeen(context.Context, int64) error               { return nil }
func (stubUsers) SetAcquisitionSource(context.Context, int64, string) error { return nil }
func (stubUsers) UpdateLanguage(context.Context, int64, string) error       { return nil }

func TestParseScheduleTimeUsesUserTimezone(t *testing.T) {
	madrid := domain.LoadTimezone("Europe/Madrid")
	got, err := parseScheduleTime("2026-07-01 18:00", madrid)
	if err != nil {
		t.Fatal(err)
	}
	if want := time.Date(2026, 7, 1, 16, 0, 0, 0, time.UTC); !got.Equal(want) {
		t.Errorf("summer Madrid 18:00 = %v, want %v", got, want)
	}
	got, _ = parseScheduleTime("2026-01-01 18:00", madrid)
	if want := time.Date(2026, 1, 1, 17, 0, 0, 0, time.UTC); !got.Equal(want) {
		t.Errorf("winter Madrid 18:00 = %v, want %v", got, want)
	}
	if _, err := parseScheduleTime("nope", madrid); err == nil {
		t.Error("expected error")
	}
}

func TestTimezonesAreLoadable(t *testing.T) {
	for _, tz := range domain.Timezones {
		if _, err := time.LoadLocation(tz.Name); err != nil {
			t.Errorf("%s: %v", tz.Name, err)
		}
	}
}
