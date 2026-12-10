package labs

import (
	"fmt"
	"net/http"
	"strings"
	"sync"
)

type startingPointSeed struct {
	Name       string
	Tier       string
	TierNum    int
	OS         string
	Difficulty string
}

// officialStartingPoint lists Hack The Box's canonical Starting Point progression (Tier 0 -> Tier 2).
var officialStartingPoint = []startingPointSeed{
	// Tier 0
	{"Meow", "Tier 0", 0, "Linux", "Very Easy"},
	{"Fawn", "Tier 0", 0, "Linux", "Very Easy"},
	{"Dancing", "Tier 0", 0, "Windows", "Very Easy"},
	{"Redeemer", "Tier 0", 0, "Linux", "Very Easy"},
	{"Explosion", "Tier 0", 0, "Windows", "Very Easy"},
	{"Preignition", "Tier 0", 0, "Linux", "Very Easy"},
	{"Mongod", "Tier 0", 0, "Linux", "Very Easy"},
	{"Synced", "Tier 0", 0, "Linux", "Very Easy"},
	// Tier 1
	{"Appointment", "Tier 1", 1, "Linux", "Very Easy"},
	{"Sequel", "Tier 1", 1, "Linux", "Very Easy"},
	{"Crocodile", "Tier 1", 1, "Linux", "Very Easy"},
	{"Responder", "Tier 1", 1, "Windows", "Very Easy"},
	{"Three", "Tier 1", 1, "Linux", "Very Easy"},
	{"Ignition", "Tier 1", 1, "Linux", "Very Easy"},
	{"Bike", "Tier 1", 1, "Linux", "Very Easy"},
	{"Funnel", "Tier 1", 1, "Linux", "Very Easy"},
	{"Pennyworth", "Tier 1", 1, "Linux", "Very Easy"},
	{"Tactics", "Tier 1", 1, "Windows", "Very Easy"},
	// Tier 2
	{"Archetype", "Tier 2", 2, "Windows", "Very Easy"},
	{"Oopsie", "Tier 2", 2, "Linux", "Very Easy"},
	{"Vaccine", "Tier 2", 2, "Linux", "Very Easy"},
	{"Unified", "Tier 2", 2, "Linux", "Very Easy"},
	{"Included", "Tier 2", 2, "Linux", "Very Easy"},
}

// StartingPointIndex returns the canonical beginner order index for a Starting Point machine, or -1.
func StartingPointIndex(name string) int {
	low := strings.ToLower(strings.TrimSpace(name))
	for i, s := range officialStartingPoint {
		if strings.ToLower(s.Name) == low {
			return i
		}
	}
	return -1
}

// DefaultStartingPointMachines returns the curated Starting Point catalog immediately (0ms).
func DefaultStartingPointMachines() []Machine {
	out := make([]Machine, 0, len(officialStartingPoint))
	for i, s := range officialStartingPoint {
		out = append(out, Machine{
			ID:              -(i + 1), // Replaced with live HTB ID once enriched
			Name:            s.Name,
			OS:              s.OS,
			Difficulty:      s.Difficulty,
			Free:            s.TierNum <= 1,
			IsStartingPoint: true,
			Tier:            s.Tier,
			TierNum:         s.TierNum,
		})
	}
	return out
}

// FetchStartingPointMachines enriches all 23 Starting Point machines concurrently with live ID,
// OS, rating, and Root/Flag completion state from /api/v4/machine/profile/{name}.
func FetchStartingPointMachines(client *http.Client) []Machine {
	return FetchStartingPointMachinesWithBase(client, APIBase)
}

func FetchStartingPointMachinesWithBase(client *http.Client, baseURL string) []Machine {
	base := strings.TrimRight(baseURL, "/")
	results := DefaultStartingPointMachines()

	var wg sync.WaitGroup
	sem := make(chan struct{}, 6)
	for idx, seed := range officialStartingPoint {
		wg.Add(1)
		go func(i int, s startingPointSeed) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()

			var resp struct {
				Info struct {
					ID                 int       `json:"id"`
					Name               string    `json:"name"`
					OS                 string    `json:"os"`
					DifficultyText     string    `json:"difficultyText"`
					Star               flexFloat `json:"star"`
					Release            string    `json:"release"`
					AuthUserInUserOwns bool      `json:"authUserInUserOwns"`
					AuthUserInRootOwns bool      `json:"authUserInRootOwns"`
					RootOwnsCount      flexInt   `json:"root_owns_count"`
				} `json:"info"`
			}
			if err := getJSON(client, fmt.Sprintf("%s/machine/profile/%s", base, s.Name), "starting point "+s.Name, &resp); err != nil {
				return
			}
			if resp.Info.ID <= 0 {
				return
			}
			rel := strings.TrimSpace(resp.Info.Release)
			if len(rel) >= 10 {
				rel = rel[:10]
			}
			diff := strings.TrimSpace(resp.Info.DifficultyText)
			if diff == "" {
				diff = s.Difficulty
			}
			osName := strings.TrimSpace(resp.Info.OS)
			if osName == "" {
				osName = s.OS
			}
			results[i] = Machine{
				ID:              resp.Info.ID,
				Name:            strings.TrimSpace(resp.Info.Name),
				OS:              osName,
				Difficulty:      diff,
				Star:            float64(resp.Info.Star),
				Release:         rel,
				Free:            s.TierNum <= 1,
				IsStartingPoint: true,
				Tier:            s.Tier,
				TierNum:         s.TierNum,
				UserOwned:       resp.Info.AuthUserInUserOwns,
				RootOwned:       resp.Info.AuthUserInRootOwns,
				RootOwns:        int(resp.Info.RootOwnsCount),
			}
		}(idx, seed)
	}
	wg.Wait()
	return results
}
