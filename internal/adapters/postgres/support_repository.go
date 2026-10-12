package postgres

import (
	"context"
	"fmt"

	"github.com/alexanderbkl/agentic-smm-bot/internal/domain"
	"gorm.io/gorm"
)

// SupportRepository reads/writes support_requests with plain SQL.
type SupportRepository struct {
	db *gorm.DB
}

func NewSupportRepository(db *gorm.DB) *SupportRepository {
	return &SupportRepository{db: db}
}

const supportSelect = `SELECT r.id, r.user_id, u.telegram_id, COALESCE(u.username, '') AS username,
	COALESCE(u.first_name, '') AS first_name, r.message, r.status, r.admin_reply, r.created_at
	FROM support_requests r JOIN users u ON u.id = r.user_id`

func (r *SupportRepository) Create(ctx context.Context, userID int64, message string) (*domain.SupportRequest, error) {
	var id int64
	if err := r.db.WithContext(ctx).Raw(
		`INSERT INTO support_requests (user_id, message) VALUES (?, ?) RETURNING id`, userID, message,
	).Scan(&id).Error; err != nil {
		return nil, fmt.Errorf("create support request: %w", err)
	}
	return r.Get(ctx, id)
}

func (r *SupportRepository) List(ctx context.Context, status string, limit, offset int) ([]domain.SupportRequest, int64, error) {
	var total int64
	if err := r.db.WithContext(ctx).Raw(`SELECT COUNT(*) FROM support_requests WHERE status = ?`, status).Scan(&total).Error; err != nil {
		return nil, 0, fmt.Errorf("count support requests: %w", err)
	}
	var rows []domain.SupportRequest
	if err := r.db.WithContext(ctx).Raw(
		supportSelect+` WHERE r.status = ? ORDER BY r.id LIMIT ? OFFSET ?`, status, limit, offset,
	).Scan(&rows).Error; err != nil {
		return nil, 0, fmt.Errorf("list support requests: %w", err)
	}
	return rows, total, nil
}

func (r *SupportRepository) Get(ctx context.Context, id int64) (*domain.SupportRequest, error) {
	var rows []domain.SupportRequest
	if err := r.db.WithContext(ctx).Raw(supportSelect+` WHERE r.id = ?`, id).Scan(&rows).Error; err != nil {
		return nil, fmt.Errorf("get support request: %w", err)
	}
	if len(rows) == 0 {
		return nil, domain.ErrSupportRequestNotFound
	}
	return &rows[0], nil
}

func (r *SupportRepository) SetStatus(ctx context.Context, id int64, status, reply string) error {
	if !domain.ValidSupportStatus(status) {
		return fmt.Errorf("invalid support status %q", status)
	}
	res := r.db.WithContext(ctx).Exec(
		`UPDATE support_requests SET status = ?, admin_reply = CASE WHEN ? <> '' THEN ? ELSE admin_reply END, updated_at = NOW() WHERE id = ?`,
		status, reply, reply, id)
	if res.Error != nil {
		return fmt.Errorf("set support status: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		return domain.ErrSupportRequestNotFound
	}
	return nil
}
