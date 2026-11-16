package aiagent

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func testRegistry(t *testing.T) *Registry {
	t.Helper()
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "notes.txt"), []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}
	return NewRegistry(Config{RepoRoot: root, ServicePrefix: "smm-", CommandTimeout: 0})
}

// read_file must not be able to leave the repository, including via "..".
func TestReadFileStaysInsideRoot(t *testing.T) {
	reg := testRegistry(t)
	tool, ok := reg.Get("read_file")
	if !ok {
		t.Fatal("read_file missing")
	}
	if _, err := tool.Run(context.Background(), map[string]any{"path": "notes.txt"}); err != nil {
		t.Fatalf("reading inside the root failed: %v", err)
	}
	for _, escape := range []string{"../../etc/passwd", "/etc/passwd", "/root/.secrets/x"} {
		if _, err := tool.Run(context.Background(), map[string]any{"path": escape}); err == nil {
			t.Fatalf("read_file allowed %q outside the root", escape)
		}
	}
}

// A symlink pointing outside the sandbox must be rejected after resolution.
func TestReadFileRejectsEscapingSymlink(t *testing.T) {
	reg := testRegistry(t)
	root := reg.All()[0].Parameters // keep the compiler honest about use
	_ = root

	// Create a symlink inside the root that points at /etc/passwd.
	dir := t.TempDir()
	link := filepath.Join(dir, "escape")
	if err := os.Symlink("/etc/passwd", link); err != nil {
		t.Skip("symlinks unavailable:", err)
	}
	r := NewRegistry(Config{RepoRoot: dir, ServicePrefix: "smm-"})
	tool, _ := r.Get("read_file")
	if _, err := tool.Run(context.Background(), map[string]any{"path": "escape"}); err == nil {
		t.Fatal("read_file followed a symlink out of the sandbox")
	}
}

// Creating a file must not be redirectable either: a symlinked parent
// directory would otherwise write outside the repo.
func TestWriteFileRejectsSymlinkedParent(t *testing.T) {
	outside := t.TempDir()
	root := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(root, "link")); err != nil {
		t.Skip("symlinks unavailable:", err)
	}
	reg := NewRegistry(Config{RepoRoot: root, ServicePrefix: "smm-"})
	tool, _ := reg.Get("write_file")
	if _, err := tool.Run(context.Background(), map[string]any{"path": "link/escaped.txt", "content": "x"}); err == nil {
		t.Fatal("write_file wrote through a symlinked parent outside the root")
	}
	if _, err := os.Stat(filepath.Join(outside, "escaped.txt")); err == nil {
		t.Fatal("file was created outside the sandbox")
	}
}

// The database tool is the one most exposed to attacker-influenced input, so
// every write shape must be refused before psql is even started.
func TestDBQueryRefusesWrites(t *testing.T) {
	reg := testRegistry(t)
	tool, _ := reg.Get("db_query")
	ctx := context.Background()

	bad := []string{
		"DELETE FROM users",
		"UPDATE users SET role='admin'",
		"DROP TABLE users",
		"INSERT INTO users (id) VALUES (1)",
		"select 1; drop table users",
		"WITH x AS (DELETE FROM users RETURNING *) SELECT * FROM x",
		"TRUNCATE users",
		"GRANT ALL ON users TO public",
	}
	for _, sql := range bad {
		if _, err := tool.Run(ctx, map[string]any{"sql": sql}); err == nil {
			t.Errorf("db_query accepted a write: %q", sql)
		}
	}
}

// restart_service must be limited to the configured unit prefix, so a typo or
// a hostile argument cannot take down postgres or sshd.
func TestRestartServiceIsPrefixRestricted(t *testing.T) {
	reg := testRegistry(t)
	tool, _ := reg.Get("restart_service")
	for _, unit := range []string{"postgresql", "sshd", "nginx", "smm-x; rm -rf /"} {
		if _, err := tool.Run(context.Background(), map[string]any{"service": unit}); err == nil {
			t.Errorf("restart_service accepted %q", unit)
		}
	}
}

// Log reading is likewise limited to app units.
func TestReadLogsIsPrefixRestricted(t *testing.T) {
	reg := testRegistry(t)
	tool, _ := reg.Get("read_logs")
	for _, unit := range []string{"ssh", "postgresql", "smm-; cat /etc/shadow"} {
		if _, err := tool.Run(context.Background(), map[string]any{"service": unit, "lines": 5}); err == nil {
			t.Errorf("read_logs accepted %q", unit)
		}
	}
}

// Every mutating tool must be able to describe itself for the approval prompt:
// the human has to see exactly what will run.
func TestMutatingToolsHaveSummaries(t *testing.T) {
	reg := testRegistry(t)
	found := 0
	for _, tool := range reg.All() {
		if !tool.Mutating {
			continue
		}
		found++
		if tool.Summarize == nil {
			t.Errorf("%s is mutating but has no Summarize", tool.Name)
			continue
		}
		summary := SummarizeToolCall(tool, map[string]any{"command": "echo hi", "service": "smm-web-main", "path": "a.txt", "content": "x"})
		if strings.TrimSpace(summary) == "" {
			t.Errorf("%s produced an empty approval summary", tool.Name)
		}
	}
	if found == 0 {
		t.Fatal("no mutating tools found; the approval gate would be untested")
	}
}

// git must not accept option injection.
func TestGitRejectsOptionInjection(t *testing.T) {
	reg := testRegistry(t)
	tool, _ := reg.Get("git")
	if _, err := tool.Run(context.Background(), map[string]any{"action": "diff", "arg": "--output=/tmp/x"}); err == nil {
		t.Fatal("git accepted an argument starting with '-'")
	}
	if _, err := tool.Run(context.Background(), map[string]any{"action": "push"}); err == nil {
		t.Fatal("git accepted a write action")
	}
}
