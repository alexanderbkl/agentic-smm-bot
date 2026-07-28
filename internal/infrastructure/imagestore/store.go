// Package imagestore persists generated image bytes to a project-level
// directory (by default one level above the repository root, i.e.
// "../images" relative to the working directory the process is started
// from) and returns the absolute path so it can be recorded in the
// database alongside the prompt that produced it.
package imagestore

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

type Store struct {
	baseDir string
}

// NewStore creates (if necessary) and returns a Store rooted at baseDir. An
// empty baseDir defaults to "../images" so that, when running from the
// project's root directory, images land in an `images/` folder that is a
// sibling of the project directory rather than inside it.
func NewStore(baseDir string) (*Store, error) {
	if baseDir == "" {
		baseDir = "../images"
	}

	absDir, err := filepath.Abs(baseDir)
	if err != nil {
		return nil, fmt.Errorf("resolve images storage directory: %w", err)
	}

	if err := os.MkdirAll(absDir, 0o755); err != nil {
		return nil, fmt.Errorf("create images storage directory: %w", err)
	}

	return &Store{baseDir: absDir}, nil
}

// Save writes data to a new file named
// "<unix-nano-timestamp>_<random-hex-id><ext>" inside the store's base
// directory and returns the resulting absolute path.
func (s *Store) Save(data []byte, ext string) (string, error) {
	if ext == "" {
		ext = ".png"
	}

	id, err := randomHex(6)
	if err != nil {
		return "", fmt.Errorf("generate random image id: %w", err)
	}

	filename := fmt.Sprintf("%d_%s%s", time.Now().UTC().UnixNano(), id, ext)
	absPath := filepath.Join(s.baseDir, filename)

	if err := os.WriteFile(absPath, data, 0o644); err != nil {
		return "", fmt.Errorf("write image file: %w", err)
	}

	return absPath, nil
}

// Delete removes the file at path, if it exists. Missing files are not
// treated as an error since the DB row may already be inconsistent with
// disk state (e.g. after a manual cleanup).
func Delete(path string) error {
	if path == "" {
		return nil
	}
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("delete image file: %w", err)
	}
	return nil
}

func randomHex(n int) (string, error) {
	buf := make([]byte, n)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}
