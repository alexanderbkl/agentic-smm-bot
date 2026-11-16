package postgres

import (
	"strings"
	"testing"
)

// An earlier version appended the outer ORDER BY to the subquery form as well,
// producing "...) t ORDER BY id ASC ORDER BY id ASC", which Postgres rejects at
// runtime. There is no database in CI, so the query shape is asserted here.
func TestMessagesQueryShape(t *testing.T) {
	t.Run("unbounded", func(t *testing.T) {
		query, args := messagesQuery(7, 0)
		if strings.Count(query, "ORDER BY") != 1 {
			t.Fatalf("expected exactly one ORDER BY, got %d:\n%s", strings.Count(query, "ORDER BY"), query)
		}
		if !strings.HasSuffix(strings.TrimSpace(query), "ORDER BY id ASC") {
			t.Fatalf("unbounded query should end with ORDER BY id ASC:\n%s", query)
		}
		if len(args) != 1 {
			t.Fatalf("args = %v, want one", args)
		}
	})

	t.Run("bounded", func(t *testing.T) {
		query, args := messagesQuery(7, 40)
		if strings.Count(query, "ORDER BY") != 2 {
			t.Fatalf("expected an inner DESC and an outer ASC, got %d:\n%s", strings.Count(query, "ORDER BY"), query)
		}
		if !strings.Contains(query, "ORDER BY id DESC LIMIT ?") {
			t.Fatalf("inner query should select the newest rows:\n%s", query)
		}
		if !strings.HasSuffix(strings.TrimSpace(query), "ORDER BY id ASC") {
			t.Fatalf("bounded query should end with ORDER BY id ASC:\n%s", query)
		}
		if len(args) != 2 {
			t.Fatalf("args = %v, want two", args)
		}
	})
}
