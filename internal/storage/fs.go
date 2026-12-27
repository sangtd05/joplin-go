package storage

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

type FS struct {
	root string
}

func NewFS(root string) (*FS, error) {
	if err := os.MkdirAll(root, 0o750); err != nil {
		return nil, err
	}
	return &FS{root: root}, nil
}

func (f *FS) ID() int      { return ExternalStorageID }
func (f *FS) Name() string { return "filesystem" }
func (f *FS) itemPath(id string) string {
	lower := strings.ToLower(id)
	a, b := "", ""
	if len(lower) >= 2 {
		a = lower[:2]
	}
	if len(lower) >= 4 {
		b = lower[2:4]
	}
	return filepath.Join(f.root, a, b, id)
}

func (f *FS) Write(itemID string, content []byte) error {
	p := f.itemPath(itemID)
	if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
		return err
	}
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, content, 0o640); err != nil {
		return err
	}
	return os.Rename(tmp, p)
}

var ErrNotFound = errors.New("not found")

func (f *FS) Read(itemID string) ([]byte, error) {
	b, err := os.ReadFile(f.itemPath(itemID))
	if err != nil {
		if os.IsNotExist(err) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return b, nil
}

func (f *FS) Delete(itemID string) error {
	err := os.Remove(f.itemPath(itemID))
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

func (f *FS) Exists(itemID string) (bool, error) {
	_, err := os.Stat(f.itemPath(itemID))
	if err == nil {
		return true, nil
	}
	if os.IsNotExist(err) {
		return false, nil
	}
	return false, fmt.Errorf("stat %s: %w", itemID, err)
}
