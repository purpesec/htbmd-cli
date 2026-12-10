package academy

import (
	"encoding/json"
	"os"
	"path/filepath"
	"time"

	"github.com/purpesec/htbmd-cli/internal/config"
)

type catalogueCache struct {
	UpdatedAt  time.Time `json:"updatedAt"`
	UsedAuth   bool      `json:"usedAuth"`
	SessionKey string    `json:"sessionKey,omitempty"`
	Modules    []Module  `json:"modules"`
}

// CacheFilePath returns ~/.config/htbacademy2md/catalogue-cache.json.
func CacheFilePath() string {
	return filepath.Join(config.ConfigDir(), "catalogue-cache.json")
}

// LoadCatalogueCache reads previously cached modules for instant (<50ms) startup.
func LoadCatalogueCache(sessionKey string) ([]Module, bool, time.Time, error) {
	return LoadCatalogueCacheFrom(CacheFilePath(), sessionKey)
}

// LoadCatalogueCacheFrom reads a catalogue cache file from an explicit path.
func LoadCatalogueCacheFrom(path, sessionKey string) ([]Module, bool, time.Time, error) {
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
	// Older caches have no session key. Keep their catalogue for navigation,
	// but only show account-specific fields from a matching session.
	if c.UsedAuth && (sessionKey == "" || c.SessionKey != sessionKey) {
		for i, m := range c.Modules {
			c.Modules[i] = Module{ID: m.ID, Name: m.Name, Slug: m.Slug, Area: m.Area,
				Difficulty: m.Difficulty, PreviewURL: m.PreviewURL}
		}
		c.UsedAuth = false
	}
	return c.Modules, c.UsedAuth, c.UpdatedAt, nil
}

// SaveCatalogueCache persists the latest module catalogue atomically for future instant loads.
func SaveCatalogueCache(modules []Module, usedAuth bool, sessionKey string) error {
	return SaveCatalogueCacheTo(CacheFilePath(), modules, usedAuth, sessionKey)
}

// SaveCatalogueCacheTo writes a catalogue cache file to an explicit path.
func SaveCatalogueCacheTo(path string, modules []Module, usedAuth bool, sessionKey string) error {
	if len(modules) == 0 {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	payload, err := json.Marshal(catalogueCache{
		UpdatedAt:  time.Now().UTC(),
		UsedAuth:   usedAuth,
		SessionKey: sessionKey,
		Modules:    modules,
	})
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".catalogue-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(payload); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}
