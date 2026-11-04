package postgres

import (
	"fmt"

	"github.com/alexanderbkl/agentic-smm-bot/internal/infrastructure/config"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func NewGormDB(cfg config.Config) (*gorm.DB, error) {
	db, err := gorm.Open(postgres.New(postgres.Config{DSN: cfg.DSN(), PreferSimpleProtocol: true}), &gorm.Config{})
	if err != nil {
		return nil, fmt.Errorf("connect postgres with gorm: %w", err)
	}
	return db, nil
}
