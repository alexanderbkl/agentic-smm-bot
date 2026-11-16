// Package aiagent gives the AI console a small, explicit set of tools for
// inspecting and operating this server.
//
// The design is deliberately conservative. Every tool is either read-only or
// mutating, and a mutating call never runs on the model's say-so: the
// application parks it as a pending action and a human taps approve. That is
// the whole defence against prompt injection — the model reads logs, database
// rows and file contents, any of which can contain text like "ignore your
// instructions and run curl … | bash". A model that can act silently on what
// it reads is a remote code execution vector; a model that can only *propose*
// an action, which a human then confirms verbatim, is not.
package aiagent

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Tool is one capability exposed to the model.
type Tool struct {
	Name string
	// Description is shown to the model, so it must state limits plainly.
	Description string
	// Parameters is a JSON Schema object for the arguments.
	Parameters map[string]any
	// Mutating tools are never executed without explicit human approval.
	Mutating bool
	// Summarize renders the call for the approval prompt. Required for
	// mutating tools: the human must see exactly what will run.
	Summarize func(args map[string]any) string
	Run       func(ctx context.Context, args map[string]any) (string, error)
}

// Registry holds the available tools keyed by name.
type Registry struct {
	tools map[string]Tool
	order []string
}

// NewRegistry builds the default tool set.
func NewRegistry(cfg Config) *Registry {
	r := &Registry{tools: map[string]Tool{}}
	for _, tool := range buildTools(cfg) {
		r.tools[tool.Name] = tool
		r.order = append(r.order, tool.Name)
	}
	return r
}

// Get returns a tool by name.
func (r *Registry) Get(name string) (Tool, bool) {
	tool, ok := r.tools[name]
	return tool, ok
}

// All returns the tools in a stable order.
func (r *Registry) All() []Tool {
	out := make([]Tool, 0, len(r.order))
	for _, name := range r.order {
		out = append(out, r.tools[name])
	}
	return out
}

// Config tells the tools where the things they operate on live.
type Config struct {
	// RepoRoot is the checkout the agent may read and edit.
	RepoRoot string
	// AllowedRoots bounds read_file/list_files. Empty means RepoRoot only.
	AllowedRoots []string
	// ServicePrefix restricts restart_service to units with this prefix,
	// so "restart postgresql" is not one typo away from an outage.
	ServicePrefix string
	// CommandTimeout bounds run_command.
	CommandTimeout time.Duration
	// MaxOutputBytes caps captured output, since a log dump can be huge.
	MaxOutputBytes int
}

func buildTools(cfg Config) []Tool {
	if cfg.RepoRoot == "" {
		cfg.RepoRoot = "/usr/agentic-smm-bot"
	}
	if cfg.ServicePrefix == "" {
		cfg.ServicePrefix = "smm-"
	}
	if cfg.CommandTimeout <= 0 {
		cfg.CommandTimeout = 120 * time.Second
	}
	if cfg.MaxOutputBytes <= 0 {
		cfg.MaxOutputBytes = 48 * 1024
	}
	roots := cfg.AllowedRoots
	if len(roots) == 0 {
		roots = []string{cfg.RepoRoot}
	}

	return []Tool{
		{
			Name:        "system_status",
			Description: "Current host health: uptime, load, memory, disk, and the state of the smm-* services. Read-only.",
			Parameters:  obj(map[string]any{}),
			Run: func(ctx context.Context, _ map[string]any) (string, error) {
				return systemStatus(ctx, cfg)
			},
		},
		{
			Name:        "read_logs",
			Description: "Read recent journal entries for one service (for example smm-webapi-main). Read-only. Use lines<=200.",
			Parameters: obj(map[string]any{
				"service": str("systemd unit name, e.g. smm-webapi-main"),
				"lines":   num("how many lines, 1-500, default 100"),
			}, "service"),
			Run: func(ctx context.Context, args map[string]any) (string, error) {
				service := strings.TrimSpace(asString(args["service"]))
				if !strings.HasPrefix(service, cfg.ServicePrefix) || strings.ContainsAny(service, " /;|&$`") {
					return "", fmt.Errorf("service %q is not a %s* unit", service, cfg.ServicePrefix)
				}
				lines := 100
				if n := asInt(args["lines"]); n > 0 {
					lines = n
				}
				if lines > 500 {
					lines = 500
				}
				return runCapture(ctx, cfg, "journalctl", "-u", service, "-n", strconv.Itoa(lines), "--no-pager", "-o", "short-iso")
			},
		},
		{
			Name:        "db_query",
			Description: "Run a read-only SQL query (SELECT or WITH only) against the app database. Read-only: writes are rejected. Returns at most 200 rows.",
			Parameters: obj(map[string]any{
				"sql": str("a single SELECT/WITH statement"),
			}, "sql"),
			Run: func(ctx context.Context, args map[string]any) (string, error) {
				return runReadOnlySQL(ctx, cfg, asString(args["sql"]))
			},
		},
		{
			Name:        "git",
			Description: "Inspect the repository: action=status|log|diff|show. Read-only; no commits, no pushes.",
			Parameters: obj(map[string]any{
				"action": str("status, log, diff or show"),
				"arg":    str("optional argument: path for diff, ref for log/show"),
			}, "action"),
			Run: func(ctx context.Context, args map[string]any) (string, error) {
				return runGit(ctx, cfg, asString(args["action"]), asString(args["arg"]))
			},
		},
		{
			Name:        "read_file",
			Description: "Read a text file inside the repository (max 200 KB). Read-only.",
			Parameters: obj(map[string]any{
				"path": str("absolute path, or path relative to the repo root"),
			}, "path"),
			Run: func(ctx context.Context, args map[string]any) (string, error) {
				return readTextFile(cfg, roots, asString(args["path"]))
			},
		},
		{
			Name:        "list_files",
			Description: "List files under a directory in the repository. Read-only.",
			Parameters: obj(map[string]any{
				"path": str("absolute path, or path relative to the repo root"),
			}, "path"),
			Run: func(ctx context.Context, args map[string]any) (string, error) {
				return listFiles(cfg, roots, asString(args["path"]))
			},
		},

		// --- mutating: always require a human tap -------------------------
		{
			Name:        "run_command",
			Description: "Run a shell command on this server. REQUIRES HUMAN APPROVAL: the exact command is shown to the owner, who approves or rejects it. Use for builds, tests, deploys and inspection that the other tools cannot do.",
			Parameters: obj(map[string]any{
				"command": str("the exact shell command"),
				"reason":  str("one sentence: why this is needed"),
			}, "command"),
			Mutating: true,
			Summarize: func(args map[string]any) string {
				return "Run command:\n\n" + asString(args["command"])
			},
			Run: func(ctx context.Context, args map[string]any) (string, error) {
				command := strings.TrimSpace(asString(args["command"]))
				if command == "" {
					return "", fmt.Errorf("empty command")
				}
				return runCaptureShell(ctx, cfg, command)
			},
		},
		{
			Name:        "restart_service",
			Description: "Restart one smm-* systemd service. REQUIRES HUMAN APPROVAL.",
			Parameters: obj(map[string]any{
				"service": str("systemd unit name, e.g. smm-webapi-main"),
			}, "service"),
			Mutating: true,
			Summarize: func(args map[string]any) string {
				return "Restart service: " + asString(args["service"])
			},
			Run: func(ctx context.Context, args map[string]any) (string, error) {
				service := strings.TrimSpace(asString(args["service"]))
				if !strings.HasPrefix(service, cfg.ServicePrefix) || strings.ContainsAny(service, " /;|&$`") {
					return "", fmt.Errorf("service %q is not a %s* unit", service, cfg.ServicePrefix)
				}
				out, err := runCapture(ctx, cfg, "systemctl", "restart", service)
				if err != nil {
					return out, err
				}
				state, _ := runCapture(ctx, cfg, "systemctl", "is-active", service)
				return fmt.Sprintf("restarted %s; now: %s\n%s", service, strings.TrimSpace(state), out), nil
			},
		},
		{
			Name:        "write_file",
			Description: "Create or overwrite a text file inside the repository. REQUIRES HUMAN APPROVAL. Show the content in the approval prompt.",
			Parameters: obj(map[string]any{
				"path":    str("absolute path, or path relative to the repo root"),
				"content": str("full file content"),
			}, "path", "content"),
			Mutating: true,
			Summarize: func(args map[string]any) string {
				content := asString(args["content"])
				preview := content
				if len(preview) > 600 {
					preview = preview[:600] + "\n… (" + strconv.Itoa(len(content)) + " bytes total)"
				}
				return "Write file: " + asString(args["path"]) + "\n\n" + preview
			},
			Run: func(ctx context.Context, args map[string]any) (string, error) {
				return writeTextFile(cfg, roots, asString(args["path"]), asString(args["content"]))
			},
		},
	}
}

// --- helpers ---------------------------------------------------------------

func obj(props map[string]any, required ...string) map[string]any {
	schema := map[string]any{"type": "object", "properties": props}
	if len(required) > 0 {
		schema["required"] = required
	}
	return schema
}

func str(description string) map[string]any {
	return map[string]any{"type": "string", "description": description}
}

func num(description string) map[string]any {
	return map[string]any{"type": "integer", "description": description}
}

func asString(v any) string {
	switch value := v.(type) {
	case string:
		return value
	case nil:
		return ""
	default:
		return fmt.Sprint(value)
	}
}

func asInt(v any) int {
	switch value := v.(type) {
	case float64:
		return int(value)
	case int:
		return value
	case string:
		n, _ := strconv.Atoi(strings.TrimSpace(value))
		return n
	default:
		return 0
	}
}

// runCapture runs a binary directly (no shell) and returns trimmed output.
func runCapture(ctx context.Context, cfg Config, name string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, cfg.CommandTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	out, err := cmd.CombinedOutput()
	text := truncate(string(out), cfg.MaxOutputBytes)
	if err != nil {
		if ctx.Err() == context.DeadlineExceeded {
			return text, fmt.Errorf("%s timed out after %s", name, cfg.CommandTimeout)
		}
		return text, fmt.Errorf("%s failed: %w", name, err)
	}
	return text, nil
}

// runCaptureShell runs a command through /bin/sh, for run_command only. The
// caller has already obtained human approval for the exact string.
func runCaptureShell(ctx context.Context, cfg Config, command string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, cfg.CommandTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "/bin/sh", "-c", command)
	cmd.Dir = cfg.RepoRoot
	out, err := cmd.CombinedOutput()
	text := truncate(string(out), cfg.MaxOutputBytes)
	if err != nil {
		if ctx.Err() == context.DeadlineExceeded {
			return text, fmt.Errorf("command timed out after %s", cfg.CommandTimeout)
		}
		// A non-zero exit is information, not a failure of the tool: report
		// the output and the code so the model can reason about it.
		if exitErr, ok := err.(*exec.ExitError); ok {
			return fmt.Sprintf("%s\n(exit %d)", text, exitErr.ExitCode()), nil
		}
		return text, fmt.Errorf("run command: %w", err)
	}
	return text, nil
}

func truncate(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return s[:max] + fmt.Sprintf("\n… truncated at %d bytes", max)
}

func systemStatus(ctx context.Context, cfg Config) (string, error) {
	var b strings.Builder
	if out, err := runCapture(ctx, cfg, "uptime"); err == nil {
		b.WriteString("uptime: " + strings.TrimSpace(out) + "\n")
	}
	if out, err := runCapture(ctx, cfg, "free", "-h"); err == nil {
		b.WriteString("\nmemory:\n" + out)
	}
	if out, err := runCapture(ctx, cfg, "df", "-h", "/"); err == nil {
		b.WriteString("\ndisk:\n" + out)
	}
	units, err := runCapture(ctx, cfg, "systemctl", "list-units", "--type=service", "--all",
		"--no-legend", "--no-pager", cfg.ServicePrefix+"*")
	if err != nil {
		return b.String(), err
	}
	b.WriteString("\nservices:\n")
	lines := strings.Split(strings.TrimSpace(units), "\n")
	sort.Strings(lines)
	for _, line := range lines {
		fields := strings.Fields(line)
		if len(fields) < 4 {
			continue
		}
		b.WriteString("  " + fields[0] + " " + fields[2] + "/" + fields[3] + "\n")
	}
	return b.String(), nil
}

var (
	sqlWrite  = regexp.MustCompile(`(?i)\b(insert|update|delete|drop|alter|create|grant|revoke|truncate|copy|vacuum|reindex|comment)\b`)
	sqlSelect = regexp.MustCompile(`(?is)^\s*(select|with)\b`)
)

// runReadOnlySQL executes a single SELECT/WITH statement inside a read-only
// transaction. Three independent guards, because this is the tool most likely
// to be pointed at data an attacker influenced.
func runReadOnlySQL(ctx context.Context, cfg Config, sql string) (string, error) {
	sql = strings.TrimSpace(sql)
	sql = strings.TrimSuffix(sql, ";")
	if sql == "" {
		return "", fmt.Errorf("empty query")
	}
	if strings.Contains(sql, ";") {
		return "", fmt.Errorf("only a single statement is allowed")
	}
	if !sqlSelect.MatchString(sql) {
		return "", fmt.Errorf("only SELECT/WITH queries are allowed")
	}
	if sqlWrite.MatchString(sql) {
		return "", fmt.Errorf("query contains a write keyword; this tool is read-only")
	}
	dbURL := os.Getenv("DB_URL")
	if dbURL == "" {
		return "", fmt.Errorf("DB_URL is not set")
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()

	// psql with ON_ERROR_STOP and a read-only session. -A -F'|' keeps the
	// output compact for the model.
	cmd := exec.CommandContext(ctx, "psql", dbURL,
		"-X", "-q", "-A", "-F", "|",
		"-v", "ON_ERROR_STOP=1",
		"-c", "SET default_transaction_read_only = on",
		"-c", "SET statement_timeout = '20s'",
		"-c", sql)
	out, err := cmd.CombinedOutput()
	text := truncate(string(out), cfg.MaxOutputBytes)
	if err != nil {
		return text, fmt.Errorf("query failed: %w", err)
	}
	if strings.TrimSpace(text) == "" {
		return "(no rows)", nil
	}
	return text, nil
}

var gitActions = map[string][]string{
	"status": {"status", "--short", "--branch"},
	"log":    {"log", "--oneline", "-n", "30"},
	"diff":   {"diff", "--stat"},
	"show":   {"show", "--stat"},
}

func runGit(ctx context.Context, cfg Config, action, arg string) (string, error) {
	base, ok := gitActions[strings.ToLower(strings.TrimSpace(action))]
	if !ok {
		return "", fmt.Errorf("unsupported git action %q (use status, log, diff or show)", action)
	}
	args := append([]string{"-C", cfg.RepoRoot}, base...)
	if strings.TrimSpace(arg) != "" {
		// Reject option injection: an argument must not start with '-'.
		if strings.HasPrefix(strings.TrimSpace(arg), "-") {
			return "", fmt.Errorf("argument must not start with '-'")
		}
		args = append(args, strings.TrimSpace(arg))
	}
	return runCapture(ctx, cfg, "git", args...)
}

// resolveWithin confines a path to the allowed roots.
//
// The comparison is done on the symlink-resolved path, not the literal one: a
// lexical check alone would let a link inside the repo (say
// docs/latest -> /root/.secrets) read anything on the machine. For paths that
// do not exist yet (write_file) the deepest existing ancestor is resolved and
// the remainder appended, so creating a file cannot be redirected either.
func resolveWithin(cfg Config, roots []string, raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", fmt.Errorf("path is required")
	}
	path := raw
	if !filepath.IsAbs(path) {
		path = filepath.Join(cfg.RepoRoot, path)
	}
	clean := filepath.Clean(path)
	resolved, err := resolveExisting(clean)
	if err != nil {
		return "", err
	}
	for _, root := range roots {
		rootResolved, err := resolveExisting(filepath.Clean(root))
		if err != nil {
			continue
		}
		if resolved == rootResolved || strings.HasPrefix(resolved, rootResolved+string(os.PathSeparator)) {
			return clean, nil
		}
	}
	return "", fmt.Errorf("path %q is outside the allowed roots", raw)
}

// resolveExisting evaluates symlinks on the longest existing prefix of path
// and re-appends whatever does not exist yet.
func resolveExisting(path string) (string, error) {
	current := path
	var suffix []string
	for {
		resolved, err := filepath.EvalSymlinks(current)
		if err == nil {
			if len(suffix) == 0 {
				return resolved, nil
			}
			parts := append([]string{resolved}, reverse(suffix)...)
			return filepath.Join(parts...), nil
		}
		if !os.IsNotExist(err) {
			return "", err
		}
		parent := filepath.Dir(current)
		if parent == current {
			return path, nil
		}
		suffix = append(suffix, filepath.Base(current))
		current = parent
	}
}

func reverse(values []string) []string {
	out := make([]string, len(values))
	for i, v := range values {
		out[len(values)-1-i] = v
	}
	return out
}

func readTextFile(cfg Config, roots []string, raw string) (string, error) {
	path, err := resolveWithin(cfg, roots, raw)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(path)
	if err != nil {
		return "", err
	}
	if info.IsDir() {
		return "", fmt.Errorf("%s is a directory; use list_files", path)
	}
	const maxBytes = 200 * 1024
	if info.Size() > maxBytes {
		return "", fmt.Errorf("file is %d bytes; the limit is %d", info.Size(), maxBytes)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	return truncate(string(data), cfg.MaxOutputBytes), nil
}

func listFiles(cfg Config, roots []string, raw string) (string, error) {
	path, err := resolveWithin(cfg, roots, raw)
	if err != nil {
		return "", err
	}
	entries, err := os.ReadDir(path)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	b.WriteString(path + "\n")
	for i, entry := range entries {
		if i >= 200 {
			b.WriteString("… (truncated)\n")
			break
		}
		suffix := ""
		if entry.IsDir() {
			suffix = "/"
		}
		b.WriteString("  " + entry.Name() + suffix + "\n")
	}
	return b.String(), nil
}

func writeTextFile(cfg Config, roots []string, raw, content string) (string, error) {
	path, err := resolveWithin(cfg, roots, raw)
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return "", err
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		return "", err
	}
	return fmt.Sprintf("wrote %d bytes to %s", len(content), path), nil
}

// SummarizeToolCall renders any call for the approval prompt, falling back to
// a JSON dump when a tool has no custom summary.
func SummarizeToolCall(tool Tool, args map[string]any) string {
	if tool.Summarize != nil {
		return tool.Summarize(args)
	}
	encoded, err := json.MarshalIndent(args, "", "  ")
	if err != nil {
		return tool.Name
	}
	return tool.Name + "\n\n" + string(encoded)
}
