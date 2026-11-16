package application

import (
	"context"
	"errors"
	"fmt"
	"log"

	"github.com/alexanderbkl/agentic-smm-bot/internal/domain"
	"github.com/alexanderbkl/agentic-smm-bot/internal/ports"
)

// ErrLastAdmin is returned when demoting a user would leave no admins at all.
var ErrLastAdmin = errors.New("cannot remove the last admin")

// ErrSelfDemotion is returned when an admin tries to remove their own admin
// role. Losing your own access by accident is easy to do from a list of
// buttons and impossible to undo without shell access, so it is refused.
var ErrSelfDemotion = errors.New("cannot remove your own admin role")

// RoleChange is one role transition, recorded so the admin log can explain
// who granted what to whom.
type RoleChange struct {
	ActorUserID      int64
	ActorTelegramID  int64
	TargetUserID     int64
	TargetTelegramID int64
	From             string
	To               string
}

// changeRole applies the guards shared by the Telegram and web admin
// interfaces, then persists the new role. Keeping both call sites on this one
// function is deliberate: the rules must not drift apart.
func changeRole(ctx context.Context, accounts ports.AccountRepository, actorUserID, targetUserID int64, to string) (RoleChange, error) {
	if accounts == nil {
		return RoleChange{}, fmt.Errorf("accounts are not configured")
	}
	if to != domain.RoleUser && to != domain.RoleAdmin {
		return RoleChange{}, fmt.Errorf("%w: role must be %q or %q", ErrInvalidInput, domain.RoleUser, domain.RoleAdmin)
	}
	if actorUserID == targetUserID && to == domain.RoleUser {
		return RoleChange{}, ErrSelfDemotion
	}

	target, err := accounts.Get(ctx, targetUserID)
	if err != nil {
		return RoleChange{}, err
	}
	if target.Role == to {
		// Already in the requested state: report success without writing, so
		// a double tap does not look like a failure.
		return RoleChange{TargetUserID: targetUserID, From: target.Role, To: to}, nil
	}

	if to == domain.RoleUser {
		admins, err := accounts.CountAdmins(ctx)
		if err != nil {
			return RoleChange{}, err
		}
		if admins <= 1 {
			return RoleChange{}, ErrLastAdmin
		}
	}

	if err := accounts.SetRole(ctx, targetUserID, to); err != nil {
		return RoleChange{}, err
	}
	return RoleChange{ActorUserID: actorUserID, TargetUserID: targetUserID, From: target.Role, To: to}, nil
}

// logRoleChange records the transition in the service log. It is intentionally
// simple: there is no admin audit table yet, and stdout is shipped by systemd.
func logRoleChange(change RoleChange, actorTGID, targetTGID int64) {
	log.Printf("admin role change: actor=%d (tg %d) target=%d (tg %d) %s -> %s",
		change.ActorUserID, actorTGID, change.TargetUserID, targetTGID, change.From, change.To)
}
