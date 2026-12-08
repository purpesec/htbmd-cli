package labs

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

const APIBase = "https://labs.hackthebox.com/api/v4"
const browserUA = "Mozilla/5.0 (X11; Linux x86_64; rv:128.0) Gecko/20100101 Firefox/128.0"

type ProgressReport struct {
	Profile    ProfileSummary  `json:"profile"`
	MachinesOS []OSProgress    `json:"machinesByOS"`
	Challenges []ChallengeCat  `json:"challenges"`
	Sherlocks  []ChallengeCat  `json:"sherlocks,omitempty"`
	ProLabs    []ProLabEntry   `json:"proLabs"`
	Activity   []ActivityEntry `json:"recentActivity"`
	Warnings   []string        `json:"warnings,omitempty"`
}

type ProfileSummary struct {
	ID                  int     `json:"id"`
	Name                string  `json:"name"`
	Subscription        string  `json:"subscription,omitempty"`
	Rank                string  `json:"rank"`
	NextRank            string  `json:"nextRank,omitempty"`
	CurrentRankProgress float64 `json:"currentRankProgress"`
	Ranking             int     `json:"ranking"`
	Points              int     `json:"points"`
	Respects            int     `json:"respects"`
	UserOwns            int     `json:"userOwns"`
	SystemOwns          int     `json:"systemOwns"`
	UserBloods          int     `json:"userBloods"`
	SystemBloods        int     `json:"systemBloods"`
	TeamName            string  `json:"teamName,omitempty"`
}

type OSProgress struct {
	Name       string  `json:"name"`
	Owned      int     `json:"owned"`
	Total      int     `json:"total"`
	Percentage float64 `json:"percentage"`
}

type ChallengeCat struct {
	Category   string  `json:"category"`
	Solved     int     `json:"solved"`
	Total      int     `json:"total"`
	Percentage float64 `json:"percentage"`
	Points     int     `json:"points,omitempty"`
}

type ProLabEntry struct {
	Name       string  `json:"name"`
	OwnedFlags int     `json:"ownedFlags"`
	TotalFlags int     `json:"totalFlags"`
	Percentage float64 `json:"percentage"`
}

type ActivityEntry struct {
	Date   string `json:"date"`
	Type   string `json:"type"`
	Object string `json:"object"`
	Name   string `json:"name"`
	Points int    `json:"points,omitempty"`
}

type flexInt int

func (f *flexInt) UnmarshalJSON(data []byte) error {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		*f = 0
		return nil
	}
	if trimmed[0] == '"' {
		var s string
		if json.Unmarshal(trimmed, &s) == nil {
			if n, err := strconv.Atoi(strings.TrimSpace(s)); err == nil {
				*f = flexInt(n)
			}
		}
		return nil
	}
	var n int
	if json.Unmarshal(trimmed, &n) == nil {
		*f = flexInt(n)
	}
	return nil
}

type flexFloat float64

func (f *flexFloat) UnmarshalJSON(data []byte) error {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		*f = 0
		return nil
	}
	if trimmed[0] == '"' {
		var s string
		if json.Unmarshal(trimmed, &s) == nil {
			s = strings.TrimSuffix(strings.TrimSpace(s), "%")
			if v, err := strconv.ParseFloat(s, 64); err == nil {
				*f = flexFloat(v)
			}
		}
		return nil
	}
	var v float64
	if json.Unmarshal(trimmed, &v) == nil {
		*f = flexFloat(v)
	}
	return nil
}

type flexLabel string

func (l *flexLabel) UnmarshalJSON(data []byte) error {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		*l = ""
		return nil
	}
	if trimmed[0] == '"' {
		var s string
		if json.Unmarshal(trimmed, &s) == nil {
			*l = flexLabel(strings.TrimSpace(s))
		}
		return nil
	}
	if trimmed[0] == '{' {
		var obj struct {
			Title string `json:"title"`
			Name  string `json:"name"`
		}
		if json.Unmarshal(trimmed, &obj) == nil {
			if obj.Title != "" {
				*l = flexLabel(strings.TrimSpace(obj.Title))
			} else {
				*l = flexLabel(strings.TrimSpace(obj.Name))
			}
		}
		return nil
	}
	*l = flexLabel(string(trimmed))
	return nil
}

type authTransport struct {
	Transport http.RoundTripper
	Token     string
}

func (t *authTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	clone := req.Clone(req.Context())
	if clone.Header.Get("User-Agent") == "" {
		clone.Header.Set("User-Agent", browserUA)
	}
	clone.Header.Set("Accept", "application/json")
	clone.Header.Set("Authorization", "Bearer "+t.Token)
	return t.Transport.RoundTrip(clone)
}

// NewClient builds a Bearer-authenticated HTB Labs API v4 HTTP client.
func NewClient(token string) (*http.Client, error) {
	clean := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(token), "Bearer "))
	if clean == "" {
		return nil, fmt.Errorf("HTB_LABS_TOKEN is empty; generate an App Token at https://app.hackthebox.com/profile/settings")
	}
	baseTransport := http.DefaultTransport.(*http.Transport).Clone()
	baseTransport.MaxIdleConns = 16
	baseTransport.MaxIdleConnsPerHost = 8
	return &http.Client{
		Timeout:   20 * time.Second,
		Transport: &authTransport{Transport: baseTransport, Token: clean},
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}, nil
}

// VerifyToken validates a Bearer token against HTB Labs /api/v4/user/info and returns the username.
func VerifyToken(token string) (string, error) {
	return VerifyTokenWithBase(token, APIBase)
}

// VerifyTokenWithBase is the base-URL-injectable variant of VerifyToken for tests.
func VerifyTokenWithBase(token, apiBase string) (string, error) {
	client, err := NewClient(token)
	if err != nil {
		return "", err
	}
	base := strings.TrimRight(apiBase, "/")
	var resp struct {
		Info struct {
			ID   int    `json:"id"`
			Name string `json:"name"`
		} `json:"info"`
	}
	if err := getJSON(client, base+"/user/info", "HTB Labs user info", &resp); err != nil {
		return "", err
	}
	if strings.TrimSpace(resp.Info.Name) == "" {
		return "", fmt.Errorf("HTB Labs token did not return a user profile")
	}
	return strings.TrimSpace(resp.Info.Name), nil
}

func getJSON(client *http.Client, endpointURL, resource string, out any) error {
	req, err := http.NewRequest(http.MethodGet, endpointURL, nil)
	if err != nil {
		return err
	}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("could not fetch HTB Labs %s: %w", resource, err)
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusOK:
		if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(out); err != nil {
			return fmt.Errorf("HTB Labs did not return valid JSON for %s: %w", resource, err)
		}
		return nil
	case http.StatusUnauthorized:
		return fmt.Errorf("HTTP 401: HTB Labs rejected HTB_LABS_TOKEN. Generate a fresh App Token at https://app.hackthebox.com/profile/settings")
	case http.StatusForbidden:
		return fmt.Errorf("HTTP 403: HTB Labs denied access to %s", resource)
	default:
		return fmt.Errorf("HTB Labs returned HTTP %d for %s", resp.StatusCode, resource)
	}
}

func FetchProgress(client *http.Client) (ProgressReport, error) {
	return FetchProgressWithBase(client, APIBase)
}

func FetchProgressWithBase(client *http.Client, baseURL string) (ProgressReport, error) {
	base := strings.TrimRight(baseURL, "/")
	var report ProgressReport

	var infoResp struct {
		Info struct {
			ID               int       `json:"id"`
			Name             string    `json:"name"`
			IsVip            bool      `json:"isVip"`
			IsDedicatedVip   bool      `json:"isDedicatedVip"`
			SubscriptionPlan flexLabel `json:"subscription_plan"`
			Rank             flexLabel `json:"rank"`
			Points           flexInt   `json:"points"`
			Ranking          flexInt   `json:"ranking"`
		} `json:"info"`
	}
	if err := getJSON(client, base+"/user/info", "user info", &infoResp); err != nil {
		return report, err
	}
	if infoResp.Info.ID <= 0 {
		return report, fmt.Errorf("HTB Labs /user/info did not return a valid user ID")
	}

	userID := infoResp.Info.ID
	sub := string(infoResp.Info.SubscriptionPlan)
	if sub == "" {
		if infoResp.Info.IsDedicatedVip {
			sub = "VIP+"
		} else if infoResp.Info.IsVip {
			sub = "VIP"
		} else {
			sub = "Free"
		}
	}
	report.Profile = ProfileSummary{
		ID:           userID,
		Name:         infoResp.Info.Name,
		Subscription: sub,
		Rank:         string(infoResp.Info.Rank),
		Points:       int(infoResp.Info.Points),
		Ranking:      int(infoResp.Info.Ranking),
	}

	var wg sync.WaitGroup
	var mu sync.Mutex
	addWarn := func(msg string) {
		mu.Lock()
		report.Warnings = append(report.Warnings, msg)
		mu.Unlock()
	}

	wg.Add(1)
	go func() {
		defer wg.Done()
		var resp struct {
			Profile struct {
				Name                string    `json:"name"`
				Points              flexInt   `json:"points"`
				Ranking             flexInt   `json:"ranking"`
				Rank                flexLabel `json:"rank"`
				NextRank            flexLabel `json:"next_rank"`
				CurrentRankProgress flexFloat `json:"current_rank_progress"`
				Respects            flexInt   `json:"respects"`
				UserOwns            flexInt   `json:"user_owns"`
				SystemOwns          flexInt   `json:"system_owns"`
				UserBloods          flexInt   `json:"user_bloods"`
				SystemBloods        flexInt   `json:"system_bloods"`
				Team                *struct {
					Name string `json:"name"`
				} `json:"team"`
			} `json:"profile"`
		}
		if err := getJSON(client, fmt.Sprintf("%s/user/profile/basic/%d", base, userID), "profile basic", &resp); err != nil {
			addWarn(err.Error())
			return
		}
		p := resp.Profile
		mu.Lock()
		if p.Name != "" {
			report.Profile.Name = p.Name
		}
		if r := string(p.Rank); r != "" {
			report.Profile.Rank = r
		}
		report.Profile.NextRank = string(p.NextRank)
		report.Profile.CurrentRankProgress = float64(p.CurrentRankProgress)
		if int(p.Points) > 0 || report.Profile.Points == 0 {
			report.Profile.Points = int(p.Points)
		}
		if int(p.Ranking) > 0 || report.Profile.Ranking == 0 {
			report.Profile.Ranking = int(p.Ranking)
		}
		report.Profile.Respects = int(p.Respects)
		report.Profile.UserOwns = int(p.UserOwns)
		report.Profile.SystemOwns = int(p.SystemOwns)
		report.Profile.UserBloods = int(p.UserBloods)
		report.Profile.SystemBloods = int(p.SystemBloods)
		if p.Team != nil {
			report.Profile.TeamName = p.Team.Name
		}
		mu.Unlock()
	}()

	wg.Add(1)
	go func() {
		defer wg.Done()
		type osEntry struct {
			Name                 string    `json:"name"`
			OwnedMachines        flexInt   `json:"owned_machines"`
			TotalMachines        flexInt   `json:"total_machines"`
			Owned                flexInt   `json:"owned"`
			Total                flexInt   `json:"total"`
			CompletionPercentage flexFloat `json:"completion_percentage"`
			Percentage           flexFloat `json:"percentage"`
		}
		var resp struct {
			Profile struct {
				MachineOS        []osEntry `json:"machine_os"`
				OperatingSystems []osEntry `json:"operating_systems"`
			} `json:"profile"`
			OS []struct {
				Name       string    `json:"name"`
				Owned      flexInt   `json:"owned"`
				Total      flexInt   `json:"total"`
				Percentage flexFloat `json:"percentage"`
			} `json:"os"`
		}
		err := getJSON(client, fmt.Sprintf("%s/user/profile/progress/machines/%d", base, userID), "machines by OS", &resp)
		if err != nil && strings.Contains(err.Error(), "HTTP 404") {
			err = getJSON(client, fmt.Sprintf("%s/user/profile/progress/machines/os/%d", base, userID), "machines by OS", &resp)
		}
		if err != nil {
			if !strings.Contains(err.Error(), "HTTP 404") {
				addWarn(err.Error())
			}
			return
		}
		rawList := resp.Profile.MachineOS
		if len(rawList) == 0 {
			rawList = resp.Profile.OperatingSystems
		}
		var out []OSProgress
		for _, item := range rawList {
			owned := int(item.OwnedMachines)
			if owned == 0 {
				owned = int(item.Owned)
			}
			total := int(item.TotalMachines)
			if total == 0 {
				total = int(item.Total)
			}
			pct := float64(item.CompletionPercentage)
			if pct == 0 {
				pct = float64(item.Percentage)
			}
			if pct == 0 && total > 0 {
				pct = float64(owned) * 100 / float64(total)
			}
			if item.Name != "" {
				out = append(out, OSProgress{Name: item.Name, Owned: owned, Total: total, Percentage: pct})
			}
		}
		if len(out) == 0 {
			for _, item := range resp.OS {
				pct := float64(item.Percentage)
				if pct == 0 && int(item.Total) > 0 {
					pct = float64(item.Owned) * 100 / float64(item.Total)
				}
				if item.Name != "" {
					out = append(out, OSProgress{Name: item.Name, Owned: int(item.Owned), Total: int(item.Total), Percentage: pct})
				}
			}
		}
		mu.Lock()
		report.MachinesOS = out
		mu.Unlock()
	}()

	wg.Add(1)
	go func() {
		defer wg.Done()
		var resp struct {
			Profile struct {
				ChallengeCategories []struct {
					Name                 string    `json:"name"`
					OwnedFlags           flexInt   `json:"owned_flags"`
					TotalFlags           flexInt   `json:"total_flags"`
					CompletionPercentage flexFloat `json:"completion_percentage"`
					Points               flexInt   `json:"points"`
				} `json:"challenge_categories"`
			} `json:"profile"`
		}
		if err := getJSON(client, fmt.Sprintf("%s/user/profile/progress/sherlocks/%d", base, userID), "Sherlocks", &resp); err != nil {
			if !strings.Contains(err.Error(), "HTTP 404") {
				addWarn(err.Error())
			}
			return
		}
		var out []ChallengeCat
		for _, c := range resp.Profile.ChallengeCategories {
			solved := int(c.OwnedFlags)
			total := int(c.TotalFlags)
			pct := float64(c.CompletionPercentage)
			if pct == 0 && total > 0 {
				pct = float64(solved) * 100 / float64(total)
			}
			if c.Name != "" {
				out = append(out, ChallengeCat{Category: c.Name, Solved: solved, Total: total, Percentage: pct, Points: int(c.Points)})
			}
		}
		mu.Lock()
		report.Sherlocks = out
		mu.Unlock()
	}()

	wg.Add(1)
	go func() {
		defer wg.Done()
		var resp struct {
			Profile struct {
				ChallengeCategories []struct {
					Name                 string    `json:"name"`
					OwnedFlags           flexInt   `json:"owned_flags"`
					TotalFlags           flexInt   `json:"total_flags"`
					Solved               flexInt   `json:"solved"`
					Total                flexInt   `json:"total"`
					CompletionPercentage flexFloat `json:"completion_percentage"`
					Points               flexInt   `json:"points"`
				} `json:"challenge_categories"`
			} `json:"profile"`
		}
		if err := getJSON(client, fmt.Sprintf("%s/user/profile/progress/challenges/%d", base, userID), "challenges", &resp); err != nil {
			addWarn(err.Error())
			return
		}
		var out []ChallengeCat
		for _, c := range resp.Profile.ChallengeCategories {
			solved := int(c.OwnedFlags)
			if solved == 0 {
				solved = int(c.Solved)
			}
			total := int(c.TotalFlags)
			if total == 0 {
				total = int(c.Total)
			}
			pct := float64(c.CompletionPercentage)
			if pct == 0 && total > 0 {
				pct = float64(solved) * 100 / float64(total)
			}
			if c.Name != "" {
				out = append(out, ChallengeCat{Category: c.Name, Solved: solved, Total: total, Percentage: pct, Points: int(c.Points)})
			}
		}
		mu.Lock()
		report.Challenges = out
		mu.Unlock()
	}()

	wg.Add(1)
	go func() {
		defer wg.Done()
		var resp struct {
			Profile struct {
				Prolabs []struct {
					Name                 string    `json:"name"`
					OwnedFlags           flexInt   `json:"owned_flags"`
					TotalFlags           flexInt   `json:"total_flags"`
					CompletionPercentage flexFloat `json:"completion_percentage"`
				} `json:"prolabs"`
			} `json:"profile"`
		}
		if err := getJSON(client, fmt.Sprintf("%s/user/profile/progress/prolab/%d", base, userID), "Pro Labs", &resp); err != nil {
			addWarn(err.Error())
			return
		}
		var out []ProLabEntry
		for _, pl := range resp.Profile.Prolabs {
			pct := float64(pl.CompletionPercentage)
			if pct == 0 && int(pl.TotalFlags) > 0 {
				pct = float64(pl.OwnedFlags) * 100 / float64(pl.TotalFlags)
			}
			if pl.Name != "" {
				out = append(out, ProLabEntry{Name: pl.Name, OwnedFlags: int(pl.OwnedFlags), TotalFlags: int(pl.TotalFlags), Percentage: pct})
			}
		}
		mu.Lock()
		report.ProLabs = out
		mu.Unlock()
	}()

	wg.Add(1)
	go func() {
		defer wg.Done()
		var resp struct {
			Profile struct {
				Activity []struct {
					Date       string  `json:"date"`
					DateDiff   string  `json:"date_diff"`
					ObjectType string  `json:"object_type"`
					Type       string  `json:"type"`
					Name       string  `json:"name"`
					Points     flexInt `json:"points"`
				} `json:"activity"`
			} `json:"profile"`
		}
		if err := getJSON(client, fmt.Sprintf("%s/user/profile/activity/%d", base, userID), "recent activity", &resp); err != nil {
			if !strings.Contains(err.Error(), "HTTP 404") {
				addWarn(err.Error())
			}
			return
		}
		var out []ActivityEntry
		for _, a := range resp.Profile.Activity {
			d := a.Date
			if len(d) >= 10 {
				d = d[:10]
			} else if d == "" {
				d = a.DateDiff
			}
			out = append(out, ActivityEntry{
				Date:   d,
				Type:   strings.ToUpper(strings.TrimSpace(a.Type)),
				Object: strings.TrimSpace(a.ObjectType),
				Name:   strings.TrimSpace(a.Name),
				Points: int(a.Points),
			})
			if len(out) >= 12 {
				break
			}
		}
		mu.Lock()
		report.Activity = out
		mu.Unlock()
	}()

	wg.Wait()
	return report, nil
}
