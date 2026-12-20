package labs

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/purpesec/htbmd-cli/internal/config"
	"github.com/purpesec/htbmd-cli/internal/storage"
)

// Machine represents an HTB Labs machine (Starting Point, active, or retired) from API v4.
type Machine struct {
	ID              int     `json:"id"`
	Name            string  `json:"name"`
	OS              string  `json:"os"`
	Difficulty      string  `json:"difficulty"`
	Points          int     `json:"points"`
	Star            float64 `json:"star"`
	Release         string  `json:"release"`
	Free            bool    `json:"free"`
	Retired         bool    `json:"retired"`
	IsStartingPoint bool    `json:"isStartingPoint,omitempty"`
	Tier            string  `json:"tier,omitempty"`
	TierNum         int     `json:"tierNum,omitempty"`
	UserOwned       bool    `json:"userOwned"`
	RootOwned       bool    `json:"rootOwned"`
	UserOwns        int     `json:"userOwns"`
	RootOwns        int     `json:"rootOwns"`
	IP              string  `json:"ip,omitempty"`
}

type apiMachineItem struct {
	ID                 int       `json:"id"`
	Name               string    `json:"name"`
	OS                 string    `json:"os"`
	DifficultyText     string    `json:"difficultyText"`
	Points             flexInt   `json:"points"`
	StaticPoints       flexInt   `json:"static_points"`
	Star               flexFloat `json:"star"`
	Release            string    `json:"release"`
	Free               bool      `json:"free"`
	UserOwnsCount      flexInt   `json:"user_owns_count"`
	RootOwnsCount      flexInt   `json:"root_owns_count"`
	AuthUserInUserOwns bool      `json:"authUserInUserOwns"`
	AuthUserInRootOwns bool      `json:"authUserInRootOwns"`
	IP                 string    `json:"ip"`
}

type apiMachinePage struct {
	Data []apiMachineItem `json:"data"`
	Meta struct {
		CurrentPage int `json:"current_page"`
		LastPage    int `json:"last_page"`
		Total       int `json:"total"`
	} `json:"meta"`
}

func toMachine(it apiMachineItem, retired bool) Machine {
	pts := int(it.Points)
	if pts == 0 {
		pts = int(it.StaticPoints)
	}
	rel := strings.TrimSpace(it.Release)
	if len(rel) >= 10 {
		rel = rel[:10]
	}
	return Machine{
		ID:         it.ID,
		Name:       strings.TrimSpace(it.Name),
		OS:         strings.TrimSpace(it.OS),
		Difficulty: strings.TrimSpace(it.DifficultyText),
		Points:     pts,
		Star:       float64(it.Star),
		Release:    rel,
		Free:       it.Free,
		Retired:    retired,
		UserOwned:  it.AuthUserInUserOwns,
		RootOwned:  it.AuthUserInRootOwns,
		UserOwns:   int(it.UserOwnsCount),
		RootOwns:   int(it.RootOwnsCount),
		IP:         strings.TrimSpace(it.IP),
	}
}

// FetchActiveMachines loads the active HTB Labs machines (~20 machines, <1.5s) for fast first paint.
func FetchActiveMachines(client *http.Client) ([]Machine, error) {
	return FetchActiveMachinesWithBase(client, APIBase)
}

func FetchActiveMachinesWithBase(client *http.Client, baseURL string) ([]Machine, error) {
	base := strings.TrimRight(baseURL, "/")
	var p1 apiMachinePage
	if err := getJSON(client, base+"/machine/paginated?per_page=100&page=1", "active machines", &p1); err != nil {
		return nil, err
	}
	sp := DefaultStartingPointMachines()
	out := make([]Machine, 0, len(sp)+len(p1.Data))
	seenName := make(map[string]bool, len(sp)+len(p1.Data))
	for _, m := range sp {
		seenName[strings.ToLower(m.Name)] = true
		out = append(out, m)
	}
	for _, it := range p1.Data {
		if it.ID > 0 {
			m := toMachine(it, false)
			if !seenName[strings.ToLower(m.Name)] {
				seenName[strings.ToLower(m.Name)] = true
				out = append(out, m)
			}
		}
	}
	return out, nil
}

// FetchMachines loads Starting Point, active, and retired HTB Labs machines concurrently via API v4.
func FetchMachines(client *http.Client) ([]Machine, error) {
	return FetchMachinesWithBase(client, APIBase)
}

// FetchMachinesWithBase is the base-URL-injectable variant for tests.
func FetchMachinesWithBase(client *http.Client, baseURL string) ([]Machine, error) {
	base := strings.TrimRight(baseURL, "/")

	var spList []Machine
	var activeList []Machine
	var retiredList []Machine
	var activeErr, retiredErr error

	var wg sync.WaitGroup
	wg.Add(3)

	// 0. Enrich Starting Point machines (Tier 0 -> Tier 2) concurrently
	go func() {
		defer wg.Done()
		spList = FetchStartingPointMachinesWithBase(client, base)
	}()

	// 1. Fetch active machines (usually 1 page, ~20 machines)
	go func() {
		defer wg.Done()
		var p1 apiMachinePage
		if err := getJSON(client, base+"/machine/paginated?per_page=100&page=1", "active machines", &p1); err != nil {
			activeErr = err
			return
		}
		for _, it := range p1.Data {
			if it.ID > 0 {
				activeList = append(activeList, toMachine(it, false))
			}
		}
		last := p1.Meta.LastPage
		if last > 5 {
			last = 5
		}
		for p := 2; p <= last; p++ {
			var pg apiMachinePage
			if err := getJSON(client, fmt.Sprintf("%s/machine/paginated?per_page=100&page=%d", base, p), "active machines", &pg); err != nil {
				activeErr = err
				return
			}
			for _, it := range pg.Data {
				if it.ID > 0 {
					activeList = append(activeList, toMachine(it, false))
				}
			}
		}
	}()

	// 2. Fetch retired machines concurrently (typically 6 pages of 100)
	go func() {
		defer wg.Done()
		var p1 apiMachinePage
		if err := getJSON(client, base+"/machine/list/retired/paginated?per_page=100&page=1", "retired machines", &p1); err != nil {
			retiredErr = err
			return
		}
		last := p1.Meta.LastPage
		if last < 1 {
			last = 1
		}
		if last > 12 {
			last = 12
		}
		pages := make([][]apiMachineItem, last)
		pages[0] = p1.Data

		if last > 1 {
			var rwg sync.WaitGroup
			pageErrors := make([]error, last)
			sem := make(chan struct{}, 4)
			for page := 2; page <= last; page++ {
				rwg.Add(1)
				go func(pgNum int) {
					defer rwg.Done()
					sem <- struct{}{}
					defer func() { <-sem }()
					var pg apiMachinePage
					pageErrors[pgNum-1] = getJSON(client, fmt.Sprintf("%s/machine/list/retired/paginated?per_page=100&page=%d", base, pgNum), "retired machines", &pg)
					pages[pgNum-1] = pg.Data
				}(page)
			}
			rwg.Wait()
			for _, err := range pageErrors {
				if err != nil {
					retiredErr = err
					return
				}
			}
		}
		for _, list := range pages {
			for _, it := range list {
				if it.ID > 0 {
					retiredList = append(retiredList, toMachine(it, true))
				}
			}
		}
	}()

	wg.Wait()
	if activeErr != nil {
		return nil, activeErr
	}
	if retiredErr != nil {
		return nil, retiredErr
	}

	seenID := make(map[int]bool, len(spList)+len(activeList)+len(retiredList))
	seenName := make(map[string]bool, len(spList)+len(activeList)+len(retiredList))
	all := make([]Machine, 0, len(spList)+len(activeList)+len(retiredList))

	appendUnique := func(m Machine) {
		low := strings.ToLower(m.Name)
		if (m.ID > 0 && seenID[m.ID]) || seenName[low] {
			return
		}
		if m.ID > 0 {
			seenID[m.ID] = true
		}
		seenName[low] = true
		all = append(all, m)
	}
	for _, m := range spList {
		appendUnique(m)
	}
	for _, m := range activeList {
		appendUnique(m)
	}
	for _, m := range retiredList {
		appendUnique(m)
	}

	sortMachines(all)
	return all, nil
}

func sortMachines(all []Machine) {
	sort.Slice(all, func(i, j int) bool {
		a, b := all[i], all[j]
		if a.IsStartingPoint != b.IsStartingPoint {
			return a.IsStartingPoint // Starting Point (beginner path) first
		}
		if a.IsStartingPoint && b.IsStartingPoint {
			if a.TierNum != b.TierNum {
				return a.TierNum < b.TierNum
			}
			ai, bi := StartingPointIndex(a.Name), StartingPointIndex(b.Name)
			if ai >= 0 && bi >= 0 && ai != bi {
				return ai < bi
			}
			return strings.ToLower(a.Name) < strings.ToLower(b.Name)
		}
		if a.Retired != b.Retired {
			return !a.Retired // Active machines before retired
		}
		if a.Release != b.Release {
			return a.Release > b.Release // Newest first
		}
		return strings.ToLower(a.Name) < strings.ToLower(b.Name)
	})
}

type machinesCacheFile struct {
	SessionKey string    `json:"sessionKey"`
	UpdatedAt  time.Time `json:"updatedAt"`
	Machines   []Machine `json:"machines"`
}

// MachinesCachePath returns ~/.config/htbacademy2md/labs-machines-cache.json.
func MachinesCachePath() string {
	return filepath.Join(config.ConfigDir(), "labs-machines-cache.json")
}

// LoadMachinesCache loads cached HTB Labs machines for instant startup.
// If an older cache file does not include Starting Point machines yet, they are prepended automatically.
func LoadMachinesCache(token string) ([]Machine, error) {
	raw, err := os.ReadFile(MachinesCachePath())
	if err != nil {
		return nil, err
	}
	var c machinesCacheFile
	if err := json.Unmarshal(raw, &c); err != nil || len(c.Machines) == 0 ||
		token == "" || c.SessionKey != fmt.Sprintf("%x", sha256.Sum256([]byte(token))) {
		return nil, os.ErrNotExist
	}
	hasSP := false
	for _, m := range c.Machines {
		if m.IsStartingPoint {
			hasSP = true
			break
		}
	}
	if !hasSP {
		sp := DefaultStartingPointMachines()
		merged := make([]Machine, 0, len(sp)+len(c.Machines))
		seen := make(map[string]bool, len(sp)+len(c.Machines))
		for _, m := range sp {
			seen[strings.ToLower(m.Name)] = true
			merged = append(merged, m)
		}
		for _, m := range c.Machines {
			if !seen[strings.ToLower(m.Name)] {
				merged = append(merged, m)
			}
		}
		sortMachines(merged)
		return merged, nil
	}
	return c.Machines, nil
}

// SaveMachinesCache atomically writes HTB Labs machines to local cache.
func SaveMachinesCache(machines []Machine, token string) error {
	if len(machines) == 0 || token == "" {
		return nil
	}
	p := MachinesCachePath()
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return err
	}
	raw, err := json.Marshal(machinesCacheFile{
		SessionKey: fmt.Sprintf("%x", sha256.Sum256([]byte(token))),
		UpdatedAt:  time.Now().UTC(), Machines: machines,
	})
	if err != nil {
		return err
	}
	return storage.WriteFile(p, raw)
}
