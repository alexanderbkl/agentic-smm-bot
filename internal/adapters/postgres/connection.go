package postgres

import (
	"fmt"
	"log"
	"os"
	"time"

	"github.com/alexanderbkl/agentic-smm-bot/internal/infrastructure/config"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// gormLogger replaces GORM's default logger, which reports every
// gorm.ErrRecordNotFound as an error (a normal miss here, e.g. the first
// lookup of a new Telegram user, already mapped to a domain error) and
// prints ANSI colours plus a "\r\n" prefix that journald shows as
// ^[[31;1m and ^M. Real errors and slow queries are still logged.
var gormLogger = logger.New(log.New(os.Stdout, "", log.LstdFlags), logger.Config{
	SlowThreshold:             200 * time.Millisecond,
	LogLevel:                  logger.Warn,
	IgnoreRecordNotFoundError: true,
	Colorful:                  false,
})

func gormConfig() *gorm.Config {
	return &gorm.Config{Logger: gormLogger}
}

func NewGormDB(cfg config.Config) (*gorm.DB, error) {
	db, err := gorm.Open(postgres.New(postgres.Config{DSN: cfg.DSN(), PreferSimpleProtocol: true}), gormConfig())
	if err != nil {
		return nil, fmt.Errorf("connect postgres with gorm: %w", err)
	}
	return db, nil
}
