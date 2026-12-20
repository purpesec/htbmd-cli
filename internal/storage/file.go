// Package storage publishes complete files without truncating the last good copy.
package storage

import (
	"os"
	"path/filepath"
)

// WriteFile uses a unique, private temporary in the destination directory.
func WriteFile(path string, data []byte) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".htbmd-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err := f.Write(data); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}
