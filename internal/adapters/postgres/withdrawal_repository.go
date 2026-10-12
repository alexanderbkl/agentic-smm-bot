package postgres

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/alexanderbkl/agentic-smm-bot/internal/domain"
	"gorm.io/gorm"
)

// WithdrawalRepository implements ports.WithdrawalRepository with plain SQL.
type WithdrawalRepository struct {
	db *gorm.DB
}

func NewWithdrawalRepository(db *gorm.DB) *WithdrawalRepository {
	return &WithdrawalRepository{db: db}
}

const withdrawalSelect = `SELECT w.id, w.user_id, u.telegram_id, COALESCE(u.username, '') AS username,
	COALESCE(u.first_name, '') AS first_name, w.method, w.amount_usd::float8 AS amount_usd,
	w.details::text AS details_json, w.status, w.created_at, w.updated_at
	FROM withdrawal_requests w JOIN users u ON u.id = w.user_id`

type withdrawalRow struct {
	domain.WithdrawalRequest
	DetailsJSON string
}

func (row withdrawalRow) toDomain() domain.WithdrawalRequest {
	r := row.WithdrawalRequest
	r.Details = map[string]string{}
	_ = json.Unmarshal([]byte(row.DetailsJSON), &r.Details)
	return r
}

// openStatuses reserve balance.
var openStatuses = []string{domain.WithdrawalStatusPending, domain.WithdrawalStatusInfoRequested}

// lockedBalance locks the user row and returns their referral balance.
func lockedBalance(tx *gorm.DB, userID int64) (*domain.ReferralBalance, error) {
	var bal []float64
	if err := tx.Raw(
		`SELECT referral_balance_usd::float8 FROM users WHERE id = ? AND deleted_at IS NULL FOR UPDATE`, userID,
	).Scan(&bal).Error; err != nil {
		return nil, fmt.Errorf("lock user: %w", err)
	}
	if len(bal) == 0 {
		return nil, domain.ErrUserNotFound
	}
	var reserved float64
	if err := tx.Raw(
		`SELECT COALESCE(SUM(amount_usd), 0)::float8 FROM withdrawal_requests WHERE user_id = ? AND status IN ?`,
		userID, openStatuses,
	).Scan(&reserved).Error; err != nil {
		return nil, fmt.Errorf("sum reserved: %w", err)
	}
	return &domain.ReferralBalance{BalanceUSD: bal[0], ReservedUSD: reserved}, nil
}

func (r *WithdrawalRepository) Balance(ctx context.Context, userID int64) (*domain.ReferralBalance, error) {
	var out *domain.ReferralBalance
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		b, err := lockedBalance(tx, userID)
		out = b
		return err
	})
	return out, err
}

func (r *WithdrawalRepository) Create(ctx context.Context, userID int64, method string, amountUSD float64, details map[string]string) (*domain.WithdrawalRequest, error) {
	if !domain.ValidWithdrawalMethod(method) {
		return nil, fmt.Errorf("invalid withdrawal method %q", method)
	}
	amountUSD = domain.RoundCents(amountUSD)
	raw, err := json.Marshal(details)
	if err != nil {
		return nil, err
	}
	var id int64
	err = r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		bal, err := lockedBalance(tx, userID)
		if err != nil {
			return err
		}
		if err := domain.CheckWithdrawalAmount(amountUSD, *bal); err != nil {
			return err
		}
		return tx.Raw(
			`INSERT INTO withdrawal_requests (user_id, method, amount_usd, details) VALUES (?, ?, ?, ?::jsonb) RETURNING id`,
			userID, method, amountUSD, string(raw),
		).Scan(&id).Error
	})
	if err != nil {
		return nil, err
	}
	return r.Get(ctx, id)
}

func (r *WithdrawalRepository) Redeem(ctx context.Context, userID int64, amountUSD float64) error {
	amountUSD = domain.RoundCents(amountUSD)
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		bal, err := lockedBalance(tx, userID)
		if err != nil {
			return err
		}
		if err := domain.CheckWithdrawalAmount(amountUSD, *bal); err != nil {
			return err
		}
		return tx.Exec(
			`UPDATE users SET referral_balance_usd = referral_balance_usd - ?, credit_balance_usd = credit_balance_usd + ? WHERE id = ?`,
			amountUSD, amountUSD, userID,
		).Error
	})
}

func (r *WithdrawalRepository) Get(ctx context.Context, id int64) (*domain.WithdrawalRequest, error) {
	var rows []withdrawalRow
	if err := r.db.WithContext(ctx).Raw(withdrawalSelect+` WHERE w.id = ?`, id).Scan(&rows).Error; err != nil {
		return nil, fmt.Errorf("get withdrawal: %w", err)
	}
	if len(rows) == 0 {
		return nil, domain.ErrWithdrawalNotFound
	}
	d := rows[0].toDomain()
	return &d, nil
}

func (r *WithdrawalRepository) ListByUser(ctx context.Context, userID int64, limit int) ([]domain.WithdrawalRequest, error) {
	var rows []withdrawalRow
	if err := r.db.WithContext(ctx).Raw(
		withdrawalSelect+` WHERE w.user_id = ? ORDER BY w.id DESC LIMIT ?`, userID, limit,
	).Scan(&rows).Error; err != nil {
		return nil, fmt.Errorf("list user withdrawals: %w", err)
	}
	return toDomainRows(rows), nil
}

func (r *WithdrawalRepository) List(ctx context.Context, status string, limit, offset int) ([]domain.WithdrawalRequest, int64, error) {
	var total int64
	if err := r.db.WithContext(ctx).Raw(`SELECT COUNT(*) FROM withdrawal_requests WHERE status = ?`, status).Scan(&total).Error; err != nil {
		return nil, 0, fmt.Errorf("count withdrawals: %w", err)
	}
	var rows []withdrawalRow
	if err := r.db.WithContext(ctx).Raw(
		withdrawalSelect+` WHERE w.status = ? ORDER BY w.id LIMIT ? OFFSET ?`, status, limit, offset,
	).Scan(&rows).Error; err != nil {
		return nil, 0, fmt.Errorf("list withdrawals: %w", err)
	}
	return toDomainRows(rows), total, nil
}

func toDomainRows(rows []withdrawalRow) []domain.WithdrawalRequest {
	out := make([]domain.WithdrawalRequest, 0, len(rows))
	for _, row := range rows {
		out = append(out, row.toDomain())
	}
	return out
}

func (r *WithdrawalRepository) Messages(ctx context.Context, id int64) ([]domain.WithdrawalMessage, error) {
	var msgs []domain.WithdrawalMessage
	if err := r.db.WithContext(ctx).Raw(
		`SELECT author, body, created_at FROM withdrawal_messages WHERE request_id = ? ORDER BY id`, id,
	).Scan(&msgs).Error; err != nil {
		return nil, fmt.Errorf("list withdrawal messages: %w", err)
	}
	return msgs, nil
}

// transition moves a request from one of the from statuses to status (and,
// when userID > 0, only if owned by that user), recording an optional
// message. extra runs in the same transaction after the update.
func (r *WithdrawalRepository) transition(ctx context.Context, id, userID int64, from []string, status, author, message string, extra func(tx *gorm.DB, req *withdrawalRow) error) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var rows []withdrawalRow
		if err := tx.Raw(withdrawalSelect+` WHERE w.id = ? FOR UPDATE OF w`, id).Scan(&rows).Error; err != nil {
			return fmt.Errorf("lock withdrawal: %w", err)
		}
		if len(rows) == 0 || (userID > 0 && rows[0].UserID != userID) {
			return domain.ErrWithdrawalNotFound
		}
		ok := false
		for _, s := range from {
			ok = ok || rows[0].Status == s
		}
		if !ok {
			return domain.ErrWithdrawalInvalidState
		}
		if extra != nil {
			if err := extra(tx, &rows[0]); err != nil {
				return err
			}
		}
		if err := tx.Exec(`UPDATE withdrawal_requests SET status = ?, updated_at = NOW() WHERE id = ?`, status, id).Error; err != nil {
			return fmt.Errorf("update withdrawal: %w", err)
		}
		if message != "" {
			if err := tx.Exec(
				`INSERT INTO withdrawal_messages (request_id, author, body) VALUES (?, ?, ?)`, id, author, message,
			).Error; err != nil {
				return fmt.Errorf("insert withdrawal message: %w", err)
			}
		}
		return nil
	})
}

func (r *WithdrawalRepository) RequestInfo(ctx context.Context, id int64, message string) error {
	return r.transition(ctx, id, 0, openStatuses, domain.WithdrawalStatusInfoRequested, domain.WithdrawalAuthorAdmin, message, nil)
}

func (r *WithdrawalRepository) UserReply(ctx context.Context, id, userID int64, message string) error {
	return r.transition(ctx, id, userID, []string{domain.WithdrawalStatusInfoRequested}, domain.WithdrawalStatusPending, domain.WithdrawalAuthorUser, message, nil)
}

func (r *WithdrawalRepository) Reject(ctx context.Context, id int64, reason string) error {
	return r.transition(ctx, id, 0, openStatuses, domain.WithdrawalStatusRejected, domain.WithdrawalAuthorAdmin, reason, nil)
}

func (r *WithdrawalRepository) Cancel(ctx context.Context, id, userID int64) error {
	return r.transition(ctx, id, userID, openStatuses, domain.WithdrawalStatusCancelled, "", "", nil)
}

func (r *WithdrawalRepository) Complete(ctx context.Context, id int64) error {
	return r.transition(ctx, id, 0, openStatuses, domain.WithdrawalStatusCompleted, "", "", func(tx *gorm.DB, req *withdrawalRow) error {
		res := tx.Exec(
			`UPDATE users SET referral_balance_usd = referral_balance_usd - ? WHERE id = ? AND referral_balance_usd >= ?`,
			req.AmountUSD, req.UserID, req.AmountUSD)
		if res.Error != nil {
			return fmt.Errorf("deduct referral balance: %w", res.Error)
		}
		if res.RowsAffected == 0 {
			return domain.ErrInsufficientReferralBal
		}
		return nil
	})
}
