package videostore

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"time"
)

// Resumable uploads live in baseDir/uploads/<id>/ (upload.json + data)
// until they are complete, at which point FinalizeUpload moves the data
// into a regular project directory. Keeping them apart means a half
// uploaded file can never be mistaken for a project source.
const (
	uploadsDirName  = "uploads"
	uploadMetaName  = "upload.json"
	uploadDataName  = "data"
	uploadIDByteLen = 16
)

var (
	// ErrUploadNotFound is returned for unknown, malformed or removed upload IDs.
	ErrUploadNotFound = errors.New("upload not found")
	// ErrChunkTooLarge is returned when a chunk carries more than the
	// caller's per-chunk allowance.
	ErrChunkTooLarge = errors.New("chunk too large")
)

var uploadIDPattern = regexp.MustCompile(`^[0-9a-f]{32}$`)

// Upload is a resumable source upload that has not become a project yet.
type Upload struct {
	ID        string    `json:"id"`
	UserID    int64     `json:"user_id"`
	ClientID  *int64    `json:"client_id,omitempty"`
	Filename  string    `json:"filename"`
	SizeBytes int64     `json:"size_bytes"`
	CreatedAt time.Time `json:"created_at"`
	// ShortsLength/ShortsCount carry the user's shorts options until the
	// upload becomes a project.
	ShortsLength string `json:"shorts_length,omitempty"`
	ShortsCount  int    `json:"shorts_count,omitempty"`

	// Derived from the data file every time the upload is loaded.
	ReceivedBytes int64     `json:"-"`
	UpdatedAt     time.Time `json:"-"`
}

func (s *Store) uploadDir(id string) (string, error) {
	if !uploadIDPattern.MatchString(id) {
		return "", ErrUploadNotFound
	}
	return filepath.Join(s.baseDir, uploadsDirName, id), nil
}

// CreateUpload allocates a new upload directory with an empty data file
// and fills in u.ID, u.CreatedAt and u.UpdatedAt.
func (s *Store) CreateUpload(u *Upload) error {
	raw := make([]byte, uploadIDByteLen)
	if _, err := rand.Read(raw); err != nil {
		return fmt.Errorf("generate upload id: %w", err)
	}
	id := hex.EncodeToString(raw)
	dir, err := s.uploadDir(id)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("create upload directory: %w", err)
	}
	u.ID = id
	u.CreatedAt = time.Now().UTC()
	u.UpdatedAt = u.CreatedAt
	u.ReceivedBytes = 0
	meta, err := json.Marshal(u)
	if err != nil {
		_ = os.RemoveAll(dir)
		return fmt.Errorf("encode upload metadata: %w", err)
	}
	if err := os.WriteFile(filepath.Join(dir, uploadMetaName), meta, 0o644); err != nil {
		_ = os.RemoveAll(dir)
		return fmt.Errorf("write upload metadata: %w", err)
	}
	f, err := os.OpenFile(filepath.Join(dir, uploadDataName), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		_ = os.RemoveAll(dir)
		return fmt.Errorf("create upload data file: %w", err)
	}
	return f.Close()
}

// LoadUpload reads an upload's metadata and current size.
func (s *Store) LoadUpload(id string) (*Upload, error) {
	dir, err := s.uploadDir(id)
	if err != nil {
		return nil, err
	}
	meta, err := os.ReadFile(filepath.Join(dir, uploadMetaName))
	if errors.Is(err, os.ErrNotExist) {
		return nil, ErrUploadNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("read upload metadata: %w", err)
	}
	var u Upload
	if err := json.Unmarshal(meta, &u); err != nil {
		return nil, fmt.Errorf("decode upload metadata: %w", err)
	}
	info, err := os.Stat(filepath.Join(dir, uploadDataName))
	if errors.Is(err, os.ErrNotExist) {
		return nil, ErrUploadNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("stat upload data: %w", err)
	}
	u.ID = id
	u.ReceivedBytes = info.Size()
	u.UpdatedAt = info.ModTime().UTC()
	return &u, nil
}

// ListUploads returns every upload that can still be loaded.
func (s *Store) ListUploads() ([]Upload, error) {
	entries, err := os.ReadDir(filepath.Join(s.baseDir, uploadsDirName))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("list uploads: %w", err)
	}
	out := make([]Upload, 0, len(entries))
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		u, err := s.LoadUpload(entry.Name())
		if err != nil {
			continue
		}
		out = append(out, *u)
	}
	return out, nil
}

// WriteUploadChunk replaces everything from offset onwards with at most
// limit bytes read from r and returns the new data size. Retrying a chunk at
// the same offset is therefore idempotent. If r fails part way, or holds
// more than limit bytes, the partial chunk is discarded so the next attempt
// starts from a clean offset.
func (s *Store) WriteUploadChunk(id string, offset, limit int64, r io.Reader) (int64, error) {
	dir, err := s.uploadDir(id)
	if err != nil {
		return 0, err
	}
	f, err := os.OpenFile(filepath.Join(dir, uploadDataName), os.O_WRONLY, 0)
	if errors.Is(err, os.ErrNotExist) {
		return 0, ErrUploadNotFound
	}
	if err != nil {
		return 0, fmt.Errorf("open upload data: %w", err)
	}
	defer f.Close()
	if err := f.Truncate(offset); err != nil {
		return 0, fmt.Errorf("truncate upload data: %w", err)
	}
	if _, err := f.Seek(offset, io.SeekStart); err != nil {
		return 0, fmt.Errorf("seek upload data: %w", err)
	}
	n, err := io.Copy(f, io.LimitReader(r, limit+1))
	if err == nil && n > limit {
		err = ErrChunkTooLarge
	}
	if err != nil {
		_ = f.Truncate(offset)
		return offset, err
	}
	if err := f.Sync(); err != nil {
		_ = f.Truncate(offset)
		return offset, fmt.Errorf("sync upload data: %w", err)
	}
	return offset + n, nil
}

// FinalizeUpload turns a finished upload into a fresh project directory
// holding source<ext>, removes the upload, and returns the project
// directory and source path.
func (s *Store) FinalizeUpload(id string) (string, string, error) {
	u, err := s.LoadUpload(id)
	if err != nil {
		return "", "", err
	}
	uploadDir, _ := s.uploadDir(id)
	dir, err := s.NewDir()
	if err != nil {
		return "", "", err
	}
	sourcePath := filepath.Join(dir, "source"+sanitizeExt(u.Filename))
	if err := os.Rename(filepath.Join(uploadDir, uploadDataName), sourcePath); err != nil {
		_ = s.Remove(dir)
		return "", "", fmt.Errorf("move upload into project: %w", err)
	}
	_ = os.RemoveAll(uploadDir)
	return dir, sourcePath, nil
}

// RemoveUpload deletes an upload and its partial data.
func (s *Store) RemoveUpload(id string) error {
	dir, err := s.uploadDir(id)
	if err != nil {
		return err
	}
	return os.RemoveAll(dir)
}
