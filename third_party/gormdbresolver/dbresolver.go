package dbresolver

import "gorm.io/gorm/clause"

type Operation string

const (
	Read  Operation = "read"
	Write Operation = "write"
)

func Use(name string) Operation {
	return Operation(name)
}

func (op Operation) Build(clause.Builder) {}
