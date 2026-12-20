package storage

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestReplacePublishesPrivateFileWithoutChangingOpenReaders(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("open-handle replacement and Unix permissions")
	}
	path := filepath.Join(t.TempDir(), "settings")
	if err := os.WriteFile(path, []byte("old"), 0644); err != nil {
		t.Fatal(err)
	}
	reader, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	if err := WriteFile(path, []byte("new")); err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 3)
	if _, err := reader.Read(buf); err != nil || string(buf) != "old" {
		t.Fatalf("overwrote the open file in place: %q, %v", buf, err)
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != "new" {
		t.Fatalf("replacement failed: %q, %v", data, err)
	}
	if info, err := os.Stat(path); err != nil || info.Mode().Perm()&0077 != 0 {
		t.Fatalf("replacement must be private: %v, %v", info, err)
	}
}

func TestFailedPublishRemovesTemporaryFile(t *testing.T) {
	root := t.TempDir()
	dst := filepath.Join(root, "existing")
	if err := os.Mkdir(dst, 0700); err != nil {
		t.Fatal(err)
	}
	if err := WriteFile(dst, []byte("private")); err == nil {
		t.Fatal("expected publish to fail on a directory")
	}
	if files, err := os.ReadDir(root); err != nil || len(files) != 1 || !files[0].IsDir() || files[0].Name() != "existing" {
		t.Fatalf("destination lost or temporary data left behind: %v, %v", files, err)
	}
}
