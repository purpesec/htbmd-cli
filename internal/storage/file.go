// Package storage publishes complete files without truncating the last good copy.
package storage

import (
	"bufio"
	"os"
	"path/filepath"
)

// WriteFile uses a unique, private temporary in the destination directory.
func WriteFile(path string, data []byte) error {
	return writeAtomic(path, func(f *os.File) error {
		_, err := f.Write(data)
		return err
	})
}

// WriteText publishes text fragments without joining or converting the whole
// document to a second byte buffer. Large fragments bypass the small buffer.
func WriteText(path string, parts ...string) error {
	return writeAtomic(path, func(f *os.File) error {
		w := bufio.NewWriter(f)
		for _, part := range parts {
			if _, err := w.WriteString(part); err != nil {
				return err
			}
		}
		return w.Flush()
	})
}

func writeAtomic(path string, write func(*os.File) error) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".htbmd-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if err := write(f); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}
