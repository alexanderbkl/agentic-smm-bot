package domain

import "time"

type Campaign struct {
	ID        int64
	Name      string
	State     string
	CreatedAt time.Time
	UpdatedAt time.Time
}
