package application

import (
	"context"
	"errors"
	"testing"

	"github.com/alexanderbkl/agentic-smm-bot/internal/domain"
)

// roleAccounts is a minimal in-memory AccountRepository for role tests.
type roleAccounts struct {
	roles map[int64]string
	// writes counts SetRole calls, so a test can prove a no-op did not write.
	writes int
}

func newFakeAccounts(roles map[int64]string) *roleAccounts {
	if roles == nil {
		roles = map[int64]string{}
	}
	return &roleAccounts{roles: roles}
}

func (f *roleAccounts) Get(_ context.Context, userID int64) (*domain.Account, error) {
	role, ok := f.roles[userID]
	if !ok {
		return nil, domain.ErrUserNotFound
	}
	return &domain.Account{UserID: userID, Role: role}, nil
}

func (f *roleAccounts) SetTimezone(context.Context, int64, string) error { return nil }

func (f *roleAccounts) ListUsers(context.Context, string, int, int) ([]domain.AdminUserRow, int64, error) {
	return nil, 0, nil
}

func (f *roleAccounts) AddStarPayment(context.Context, int64, string, int, float64) (bool, error) {
	return false, nil
}

func (f *roleAccounts) SetCreditBalance(context.Context, int64, float64) error { return nil }

func (f *roleAccounts) SetRole(_ context.Context, userID int64, role string) error {
	if _, ok := f.roles[userID]; !ok {
		return domain.ErrUserNotFound
	}
	f.roles[userID] = role
	f.writes++
	return nil
}

func (f *roleAccounts) CountAdmins(context.Context) (int, error) {
	count := 0
	for _, role := range f.roles {
		if role == domain.RoleAdmin {
			count++
		}
	}
	return count, nil
}

func TestChangeRolePromotesAndDemotes(t *testing.T) {
	ctx := context.Background()
	accounts := newFakeAccounts(map[int64]string{
		1: domain.RoleAdmin,
		2: domain.RoleUser,
	})

	change, err := changeRole(ctx, accounts, 1, 2, domain.RoleAdmin)
	if err != nil {
		t.Fatalf("promote: %v", err)
	}
	if change.From != domain.RoleUser || change.To != domain.RoleAdmin {
		t.Fatalf("change = %+v", change)
	}
	if accounts.roles[2] != domain.RoleAdmin {
		t.Fatalf("role not persisted: %q", accounts.roles[2])
	}

	change, err = changeRole(ctx, accounts, 1, 2, domain.RoleUser)
	if err != nil {
		t.Fatalf("demote: %v", err)
	}
	if change.From != domain.RoleAdmin || change.To != domain.RoleUser {
		t.Fatalf("change = %+v", change)
	}
	if accounts.roles[2] != domain.RoleUser {
		t.Fatalf("role not persisted: %q", accounts.roles[2])
	}
}

// Losing your own admin role from a list of buttons is easy and cannot be
// undone without shell access, so it is refused outright.
func TestChangeRoleRefusesSelfDemotion(t *testing.T) {
	accounts := newFakeAccounts(map[int64]string{
		1: domain.RoleAdmin,
		2: domain.RoleAdmin,
	})
	_, err := changeRole(context.Background(), accounts, 1, 1, domain.RoleUser)
	if !errors.Is(err, ErrSelfDemotion) {
		t.Fatalf("err = %v, want ErrSelfDemotion", err)
	}
	if accounts.roles[1] != domain.RoleAdmin {
		t.Fatal("self-demotion wrote a role change anyway")
	}
}

// Two admins both demoting each other in turn must not leave zero admins.
func TestChangeRoleRefusesRemovingLastAdmin(t *testing.T) {
	accounts := newFakeAccounts(map[int64]string{
		1: domain.RoleAdmin,
		2: domain.RoleUser,
	})
	// Actor 1 is the only admin; target 2 is already a user, so the real
	// case is a second admin demoting the first while being the last one.
	_, err := changeRole(context.Background(), accounts, 2, 1, domain.RoleUser)
	if !errors.Is(err, ErrLastAdmin) {
		t.Fatalf("err = %v, want ErrLastAdmin", err)
	}
	if accounts.roles[1] != domain.RoleAdmin {
		t.Fatal("last admin was demoted")
	}
}

func TestChangeRoleIsIdempotent(t *testing.T) {
	accounts := newFakeAccounts(map[int64]string{
		1: domain.RoleAdmin,
		2: domain.RoleAdmin,
	})
	change, err := changeRole(context.Background(), accounts, 1, 2, domain.RoleAdmin)
	if err != nil {
		t.Fatalf("err = %v", err)
	}
	if change.From != change.To {
		t.Fatalf("expected a no-op change, got %+v", change)
	}
	if accounts.writes != 0 {
		t.Fatalf("a no-op wrote to the database %d time(s)", accounts.writes)
	}
}

func TestChangeRoleRejectsUnknownRole(t *testing.T) {
	accounts := newFakeAccounts(map[int64]string{1: domain.RoleAdmin, 2: domain.RoleUser})
	if _, err := changeRole(context.Background(), accounts, 1, 2, "superuser"); err == nil {
		t.Fatal("expected an error for an unknown role")
	}
	if accounts.roles[2] != domain.RoleUser {
		t.Fatal("unknown role was persisted")
	}
}

func TestChangeRoleUnknownTarget(t *testing.T) {
	accounts := newFakeAccounts(map[int64]string{1: domain.RoleAdmin})
	if _, err := changeRole(context.Background(), accounts, 1, 99, domain.RoleAdmin); !errors.Is(err, domain.ErrUserNotFound) {
		t.Fatalf("err = %v, want ErrUserNotFound", err)
	}
}
