package imagestore

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSaveWritesFileUnderBaseDir(t *testing.T) {
	dir := t.TempDir()
	store, err := NewStore(dir)
	if err != nil {
		t.Fatalf("unexpected error creating store: %v", err)
	}

	data := []byte("fake-image-bytes")
	path, err := store.Save(data, ".png")
	if err != nil {
		t.Fatalf("unexpected error saving image: %v", err)
	}

	if filepath.Dir(path) != dir {
		absDir, _ := filepath.Abs(dir)
		if filepath.Dir(path) != absDir {
			t.Fatalf("expected saved file to live under %q, got %q", dir, path)
		}
	}
	if filepath.Ext(path) != ".png" {
		t.Fatalf("expected .png extension, got %q", path)
	}

	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("expected to read back saved file: %v", err)
	}
	if string(got) != string(data) {
		t.Fatalf("expected saved content to match, got %q", got)
	}
}

func TestSaveDefaultsExtensionWhenEmpty(t *testing.T) {
	store, err := NewStore(t.TempDir())
	if err != nil {
		t.Fatalf("unexpected error creating store: %v", err)
	}

	path, err := store.Save([]byte("data"), "")
	if err != nil {
		t.Fatalf("unexpected error saving image: %v", err)
	}
	if filepath.Ext(path) != ".png" {
		t.Fatalf("expected default .png extension, got %q", path)
	}
}

func TestDeleteIsNoopForMissingFile(t *testing.T) {
	if err := Delete(""); err != nil {
		t.Fatalf("expected no error for empty path, got %v", err)
	}
	if err := Delete(filepath.Join(t.TempDir(), "does-not-exist.png")); err != nil {
		t.Fatalf("expected no error for missing file, got %v", err)
	}
}
