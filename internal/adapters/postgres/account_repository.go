package postgres

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/alexanderbkl/agentic-smm-bot/internal/domain"
	"gorm.io/gorm"
)

// AccountRepository reads/writes users.role and users.credit_balance_usd
// with plain SQL (these columns are outside the gorm/gen user model).
type AccountRepository struct {
	db *gorm.DB
}

func NewAccountRepository(db *gorm.DB) *AccountRepository {
	return &AccountRepository{db: db}
}

func (r *AccountRepository) Get(ctx context.Context, userID int64) (*domain.Account, error) {
	var rows []struct {
		Role             string
		CreditBalanceUSD float64
		Timezone         string
	}
	err := r.db.WithContext(ctx).Raw(
		`SELECT role, credit_balance_usd::float8 AS credit_balance_usd, timezone FROM users WHERE id = ? AND deleted_at IS NULL`, userID,
	).Scan(&rows).Error
	if err != nil {
		return nil, fmt.Errorf("get account: %w", err)
	}
	if len(rows) == 0 {
		return nil, domain.ErrUserNotFound
	}
	return &domain.Account{UserID: userID, Role: rows[0].Role, CreditBalanceUSD: rows[0].CreditBalanceUSD, Timezone: rows[0].Timezone}, nil
}

// escapeLike escapes LIKE wildcards in user-supplied search text.
func escapeLike(s string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(s)
}

// likePattern turns a search term into a LIKE pattern: '*' is a wildcard;
// without one the term is a prefix match.
func likePattern(term string) string {
	escaped := escapeLike(strings.ToLower(term))
	if strings.Contains(escaped, "*") {
		return strings.ReplaceAll(escaped, "*", "%")
	}
	return escaped + "%"
}

func (r *AccountRepository) ListUsers(ctx context.Context, query string, limit, offset int) ([]domain.AdminUserRow, int64, error) {
	where := "u.deleted_at IS NULL"
	var args []any
	if q := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(query), "@")); q != "" {
		pattern := likePattern(q)
		where += " AND (lower(u.username) LIKE ? OR lower(u.first_name) LIKE ?"
		args = append(args, pattern, pattern)
		if id, err := strconv.ParseInt(q, 10, 64); err == nil {
			where += " OR u.id = ? OR u.telegram_id = ?"
			args = append(args, id, id)
		}
		where += ")"
	}

	var total int64
	if err := r.db.WithContext(ctx).Raw("SELECT COUNT(*) FROM users u WHERE "+where, args...).Scan(&total).Error; err != nil {
		return nil, 0, fmt.Errorf("count users: %w", err)
	}

	var rows []struct {
		ID               int64
		TelegramID       int64
		Username         *string
		FirstName        *string
		Role             string
		CreditBalanceUSD float64
		SpentUSD         float64
	}
	// Spend is aggregated only for the page's users, via the
	// (user_id, created_at) index, so listing stays cheap on large tables.
	pageArgs := append(append([]any{}, args...), limit, offset)
	err := r.db.WithContext(ctx).Raw(`
		SELECT p.id, p.telegram_id, p.username, p.first_name, p.role,
		       p.credit_balance_usd::float8 AS credit_balance_usd,
		       COALESCE((SELECT SUM(e.cost_usd) FROM usage_events e WHERE e.user_id = p.id), 0)::float8 AS spent_usd
		FROM (
			SELECT u.id, u.telegram_id, u.username, u.first_name, u.role, u.credit_balance_usd
			FROM users u WHERE `+where+` ORDER BY u.id LIMIT ? OFFSET ?
		) p ORDER BY p.id`, pageArgs...).Scan(&rows).Error
	if err != nil {
		return nil, 0, fmt.Errorf("list users: %w", err)
	}

	out := make([]domain.AdminUserRow, 0, len(rows))
	for _, row := range rows {
		item := domain.AdminUserRow{
			UserID: row.ID, TelegramID: row.TelegramID, Role: row.Role,
			CreditBalanceUSD: row.CreditBalanceUSD, SpentUSD: row.SpentUSD,
		}
		if row.Username != nil {
			item.Username = *row.Username
		}
		if row.FirstName != nil {
			item.FirstName = *row.FirstName
		}
		out = append(out, item)
	}
	return out, total, nil
}

// SetRole stores the user's role. Only domain.RoleUser and domain.RoleAdmin
// are accepted so a stray value can never widen access.
func (r *AccountRepository) SetRole(ctx context.Context, userID int64, role string) error {
	if role != domain.RoleUser && role != domain.RoleAdmin {
		return fmt.Errorf("invalid role %q", role)
	}
	result := r.db.WithContext(ctx).Exec(
		`UPDATE users SET role = ?, updated_at = now() WHERE id = ? AND deleted_at IS NULL`, role, userID)
	if result.Error != nil {
		return fmt.Errorf("set role: %w", result.Error)
	}
	if result.RowsAffected == 0 {
		return domain.ErrUserNotFound
	}
	return nil
}

// CountAdmins counts active admins, used to refuse demoting the last one.
func (r *AccountRepository) CountAdmins(ctx context.Context) (int, error) {
	var count int64
	err := r.db.WithContext(ctx).Raw(
		`SELECT count(*) FROM users WHERE role = ? AND deleted_at IS NULL`, domain.RoleAdmin,
	).Scan(&count).Error
	if err != nil {
		return 0, fmt.Errorf("count admins: %w", err)
	}
	return int(count), nil
}

func (r *AccountRepository) SetCreditBalance(ctx context.Context, userID int64, balanceUSD float64) error {
	res := r.db.WithContext(ctx).Exec(
		`UPDATE users SET credit_balance_usd = ?, updated_at = NOW() WHERE id = ? AND deleted_at IS NULL`, balanceUSD, userID)
	if res.Error != nil {
		return fmt.Errorf("set credit balance: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		return domain.ErrUserNotFound
	}
	return nil
}

func (r *AccountRepository) AddStarPayment(ctx context.Context, userID int64, chargeID string, stars int, creditUSD float64) (bool, error) {
	credited := false
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		res := tx.Exec(
			`INSERT INTO star_payments (user_id, telegram_charge_id, stars, credit_usd) VALUES (?, ?, ?, ?) ON CONFLICT (telegram_charge_id) DO NOTHING`,
			userID, chargeID, stars, creditUSD)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return nil
		}
		up := tx.Exec(
			`UPDATE users SET credit_balance_usd = credit_balance_usd + ?, updated_at = NOW() WHERE id = ? AND deleted_at IS NULL`, creditUSD, userID)
		if up.Error != nil {
			return up.Error
		}
		if up.RowsAffected == 0 {
			return domain.ErrUserNotFound
		}
		credited = true
		return nil
	})
	if err != nil {
		return false, fmt.Errorf("add star payment: %w", err)
	}
	return credited, nil
}

func (r *AccountRepository) SetTimezone(ctx context.Context, userID int64, timezone string) error {
	res := r.db.WithContext(ctx).Exec(
		`UPDATE users SET timezone = ?, updated_at = NOW() WHERE id = ? AND deleted_at IS NULL`, timezone, userID)
	if res.Error != nil {
		return fmt.Errorf("set timezone: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		return domain.ErrUserNotFound
	}
	return nil
}
