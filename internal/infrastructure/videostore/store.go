// Package videostore manages the on-disk directory that holds one uploaded
// video plus every asset the Video Studio derives from it (transcript,
// caption files, preview, subtitled full video and vertical shorts).
package videostore

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Store roots every project directory inside baseDir.
type Store struct {
	baseDir string
}

// New creates baseDir if needed and returns a Store rooted there.
func New(baseDir string) (*Store, error) {
	if strings.TrimSpace(baseDir) == "" {
		baseDir = "../videos/projects"
	}
	abs, err := filepath.Abs(baseDir)
	if err != nil {
		return nil, fmt.Errorf("resolve video projects directory: %w", err)
	}
	if err := os.MkdirAll(abs, 0o755); err != nil {
		return nil, fmt.Errorf("create video projects directory: %w", err)
	}
	return &Store{baseDir: abs}, nil
}

// NewDir creates and returns a fresh project directory.
func (s *Store) NewDir() (string, error) {
	suffix := make([]byte, 8)
	if _, err := rand.Read(suffix); err != nil {
		return "", fmt.Errorf("generate project directory id: %w", err)
	}
	dir := filepath.Join(s.baseDir, fmt.Sprintf("%d_%s", timeNowUnix(), hex.EncodeToString(suffix)))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", fmt.Errorf("create project directory: %w", err)
	}
	return dir, nil
}

// SaveSource writes r to dir/source<ext> and returns the absolute path and
// number of bytes stored. The extension is sanitized to a short alphanumeric
// suffix (defaulting to .mp4) so an upload name can never escape the
// directory.
func (s *Store) SaveSource(dir, filename string, r io.Reader) (string, int64, error) {
	ext := sanitizeExt(filename)
	path := filepath.Join(dir, "source"+ext)
	f, err := os.Create(path)
	if err != nil {
		return "", 0, fmt.Errorf("create source file: %w", err)
	}
	defer f.Close()
	n, err := io.Copy(f, r)
	if err != nil {
		return "", 0, fmt.Errorf("write source file: %w", err)
	}
	if err := f.Sync(); err != nil {
		return "", 0, fmt.Errorf("sync source file: %w", err)
	}
	return path, n, nil
}

// Path joins a project directory with a relative artifact name.
func (s *Store) Path(dir, name string) string {
	return filepath.Join(dir, name)
}

// Remove deletes a project directory and all of its assets.
func (s *Store) Remove(dir string) error {
	if strings.TrimSpace(dir) == "" {
		return nil
	}
	// Only ever remove directories inside the store root.
	abs, err := filepath.Abs(dir)
	if err != nil {
		return err
	}
	if !strings.HasPrefix(abs, s.baseDir+string(os.PathSeparator)) {
		return fmt.Errorf("refusing to remove %q outside video store", dir)
	}
	return os.RemoveAll(abs)
}

func sanitizeExt(filename string) string {
	ext := strings.ToLower(filepath.Ext(filename))
	if len(ext) < 2 || len(ext) > 6 {
		return ".mp4"
	}
	for _, r := range ext[1:] {
		if (r < 'a' || r > 'z') && (r < '0' || r > '9') {
			return ".mp4"
		}
	}
	switch ext {
	case ".mp4", ".mov", ".m4v", ".webm", ".mkv", ".avi", ".mpeg", ".mpg":
		return ext
	default:
		return ".mp4"
	}
}

func timeNowUnix() int64 {
	return time.Now().Unix()
}
