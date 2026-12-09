package academy

import (
	"encoding/json"
	"os"
	"path/filepath"
	"time"

	"github.com/purpesec/htbmd-cli/internal/config"
)

type catalogueCache struct {
	UpdatedAt time.Time `json:"updatedAt"`
	UsedAuth  bool      `json:"usedAuth"`
	Modules   []Module  `json:"modules"`
}

// CacheFilePath returns ~/.config/htbacademy2md/catalogue-cache.json.
func CacheFilePath() string {
	return filepath.Join(config.ConfigDir(), "catalogue-cache.json")
}

// LoadCatalogueCache reads previously cached modules for instant (<50ms) startup.
func LoadCatalogueCache() ([]Module, bool, time.Time, error) {
	return LoadCatalogueCacheFrom(CacheFilePath())
}

// LoadCatalogueCacheFrom reads a catalogue cache file from an explicit path.
func LoadCatalogueCacheFrom(path string) ([]Module, bool, time.Time, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, false, time.Time{}, err
	}
	var c catalogueCache
	if err := json.Unmarshal(raw, &c); err != nil {
		return nil, false, time.Time{}, err
	}
	if len(c.Modules) == 0 {
		return nil, false, time.Time{}, os.ErrNotExist
	}
	return c.Modules, c.UsedAuth, c.UpdatedAt, nil
}

// SaveCatalogueCache persists the latest module catalogue atomically for future instant loads.
func SaveCatalogueCache(modules []Module, usedAuth bool) error {
	return SaveCatalogueCacheTo(CacheFilePath(), modules, usedAuth)
}

// SaveCatalogueCacheTo writes a catalogue cache file to an explicit path.
func SaveCatalogueCacheTo(path string, modules []Module, usedAuth bool) error {
	if len(modules) == 0 {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	payload, err := json.Marshal(catalogueCache{
		UpdatedAt: time.Now().UTC(),
		UsedAuth:  usedAuth,
		Modules:   modules,
	})
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, payload, 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.WriteFile(path, payload, 0o600)
		_ = os.Remove(tmp)
	}
	return nil
}
