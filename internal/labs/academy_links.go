package labs

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
)

// AcademyModuleRef links an HTB Labs machine to a specific HTB Academy module.
type AcademyModuleRef struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
}

// MachineStudyIntel aggregates official HTB Academy modules and skill tags for a machine.
type MachineStudyIntel struct {
	MachineName string             `json:"machineName"`
	Modules     []AcademyModuleRef `json:"modules,omitempty"`
	Tags        []string           `json:"tags,omitempty"`
	Source      string             `json:"source"` // "htb-api", "starting-point", "active-hidden", "none"
}

type spStudySeed struct {
	Modules []AcademyModuleRef
	Tags    []string
}

// startingPointStudyMap maps HTB's 23 canonical Starting Point machines to verified HTB Academy module IDs.
var startingPointStudyMap = map[string]spStudySeed{
	// Tier 0
	"meow": {
		Modules: []AcademyModuleRef{{19, "Network Enumeration with Nmap"}, {112, "Footprinting"}, {18, "Linux Fundamentals"}},
		Tags:    []string{"Telnet", "Misconfiguration", "Linux"},
	},
	"fawn": {
		Modules: []AcademyModuleRef{{19, "Network Enumeration with Nmap"}, {112, "Footprinting"}},
		Tags:    []string{"FTP", "Anonymous Login", "Linux"},
	},
	"dancing": {
		Modules: []AcademyModuleRef{{19, "Network Enumeration with Nmap"}, {112, "Footprinting"}, {49, "Windows Fundamentals"}},
		Tags:    []string{"SMB", "Anonymous Share", "Windows"},
	},
	"redeemer": {
		Modules: []AcademyModuleRef{{19, "Network Enumeration with Nmap"}, {112, "Footprinting"}, {116, "Attacking Common Services"}},
		Tags:    []string{"Redis", "No Auth", "Enumeration"},
	},
	"explosion": {
		Modules: []AcademyModuleRef{{19, "Network Enumeration with Nmap"}, {112, "Footprinting"}, {49, "Windows Fundamentals"}},
		Tags:    []string{"RDP", "Weak Credentials", "Windows"},
	},
	"preignition": {
		Modules: []AcademyModuleRef{{35, "Web Requests"}, {54, "Attacking Web Applications with Ffuf"}},
		Tags:    []string{"HTTP", "Directory Fuzzing", "Default Creds"},
	},
	"mongod": {
		Modules: []AcademyModuleRef{{19, "Network Enumeration with Nmap"}, {112, "Footprinting"}, {116, "Attacking Common Services"}},
		Tags:    []string{"MongoDB", "NoSQL", "Misconfiguration"},
	},
	"synced": {
		Modules: []AcademyModuleRef{{19, "Network Enumeration with Nmap"}, {112, "Footprinting"}},
		Tags:    []string{"Rsync", "Anonymous Access", "Linux"},
	},
	// Tier 1
	"appointment": {
		Modules: []AcademyModuleRef{{33, "SQL Injection Fundamentals"}, {35, "Web Requests"}},
		Tags:    []string{"SQLi", "Auth Bypass", "Web"},
	},
	"sequel": {
		Modules: []AcademyModuleRef{{19, "Network Enumeration with Nmap"}, {112, "Footprinting"}, {116, "Attacking Common Services"}},
		Tags:    []string{"MySQL", "Database", "Weak Creds"},
	},
	"crocodile": {
		Modules: []AcademyModuleRef{{112, "Footprinting"}, {54, "Attacking Web Applications with Ffuf"}},
		Tags:    []string{"FTP", "HTTP", "Directory Fuzzing"},
	},
	"responder": {
		Modules: []AcademyModuleRef{{23, "File Inclusion"}, {147, "Password Attacks"}, {49, "Windows Fundamentals"}},
		Tags:    []string{"LFI/RFI", "NTLMv2", "WinRM"},
	},
	"three": {
		Modules: []AcademyModuleRef{{54, "Attacking Web Applications with Ffuf"}, {115, "Shells & Payloads"}},
		Tags:    []string{"AWS S3", "Subdomains", "PHP Shell"},
	},
	"ignition": {
		Modules: []AcademyModuleRef{{54, "Attacking Web Applications with Ffuf"}, {35, "Web Requests"}},
		Tags:    []string{"VHost", "Magento", "Web"},
	},
	"bike": {
		Modules: []AcademyModuleRef{{110, "Using Web Proxies"}, {35, "Web Requests"}},
		Tags:    []string{"Node.js", "SSTI", "RCE"},
	},
	"funnel": {
		Modules: []AcademyModuleRef{{112, "Footprinting"}, {116, "Attacking Common Services"}},
		Tags:    []string{"FTP", "SSH Tunneling", "PostgreSQL"},
	},
	"pennyworth": {
		Modules: []AcademyModuleRef{{113, "Attacking Common Applications"}, {115, "Shells & Payloads"}},
		Tags:    []string{"Jenkins", "Groovy RCE", "Default Creds"},
	},
	"tactics": {
		Modules: []AcademyModuleRef{{112, "Footprinting"}, {49, "Windows Fundamentals"}, {116, "Attacking Common Services"}},
		Tags:    []string{"SMB", "Impacket", "Windows"},
	},
	// Tier 2
	"archetype": {
		Modules: []AcademyModuleRef{{116, "Attacking Common Services"}, {67, "Windows Privilege Escalation"}},
		Tags:    []string{"SMB", "MSSQL", "xp_cmdshell", "WinPE"},
	},
	"oopsie": {
		Modules: []AcademyModuleRef{{110, "Using Web Proxies"}, {51, "Linux Privilege Escalation"}},
		Tags:    []string{"IDOR", "File Upload", "SUID PrivEsc"},
	},
	"vaccine": {
		Modules: []AcademyModuleRef{{33, "SQL Injection Fundamentals"}, {51, "Linux Privilege Escalation"}},
		Tags:    []string{"FTP", "SQLi", "PostgreSQL", "Linux PrivEsc"},
	},
	"unified": {
		Modules: []AcademyModuleRef{{110, "Using Web Proxies"}, {115, "Shells & Payloads"}, {51, "Linux Privilege Escalation"}},
		Tags:    []string{"Log4j", "MongoDB", "UniFi", "RCE"},
	},
	"included": {
		Modules: []AcademyModuleRef{{23, "File Inclusion"}, {51, "Linux Privilege Escalation"}},
		Tags:    []string{"LFI", "TFTP", "LXD PrivEsc"},
	},
}

// DefaultMachineStudyIntel returns immediate (0ms) study recommendations when available locally
// (e.g., for Starting Point machines) without needing a network round-trip.
func DefaultMachineStudyIntel(mc Machine) (MachineStudyIntel, bool) {
	if !mc.IsStartingPoint {
		return MachineStudyIntel{}, false
	}
	if seed, ok := startingPointStudyMap[strings.ToLower(strings.TrimSpace(mc.Name))]; ok {
		return MachineStudyIntel{
			MachineName: mc.Name,
			Modules:     append([]AcademyModuleRef(nil), seed.Modules...),
			Tags:        append([]string(nil), seed.Tags...),
			Source:      "starting-point",
		}, true
	}
	return MachineStudyIntel{
		MachineName: mc.Name,
		Modules:     []AcademyModuleRef{{19, "Network Enumeration with Nmap"}, {112, "Footprinting"}},
		Source:      "starting-point",
	}, true
}

// FetchMachineStudyIntel fetches official recommended HTB Academy modules and machine tags via HTB Labs API v4.
func FetchMachineStudyIntel(client *http.Client, mc Machine) (MachineStudyIntel, error) {
	return FetchMachineStudyIntelWithBase(client, APIBase, mc)
}

func FetchMachineStudyIntelWithBase(client *http.Client, baseURL string, mc Machine) (MachineStudyIntel, error) {
	if mc.IsStartingPoint {
		if intel, ok := DefaultMachineStudyIntel(mc); ok {
			return intel, nil
		}
	}
	intel := MachineStudyIntel{
		MachineName: mc.Name,
		Source:      "none",
	}
	if client == nil {
		return intel, nil
	}
	base := strings.TrimRight(baseURL, "/")

	// 1. Official academy_modules from /api/v4/machine/profile/{name}
	if name := strings.TrimSpace(mc.Name); name != "" {
		var prof struct {
			Info struct {
				ID             int `json:"id"`
				Retired        any `json:"retired"`
				AcademyModules []struct {
					ID   int    `json:"id"`
					Name string `json:"name"`
				} `json:"academy_modules"`
			} `json:"info"`
		}
		if err := getJSON(client, base+"/machine/profile/"+url.PathEscape(name), "machine study "+name, &prof); err == nil {
			if prof.Info.ID > 0 && mc.ID <= 0 {
				mc.ID = prof.Info.ID
			}
			for _, am := range prof.Info.AcademyModules {
				if am.ID > 0 && strings.TrimSpace(am.Name) != "" {
					intel.Modules = append(intel.Modules, AcademyModuleRef{
						ID:   am.ID,
						Name: strings.TrimSpace(am.Name),
					})
				}
			}
			if len(intel.Modules) > 0 {
				intel.Source = "htb-api"
			}
		}
	}

	// 2. Official machine tags from /api/v4/machine/tags/{id} (populated on retired machines)
	if mc.ID > 0 && mc.Retired {
		var tagResp struct {
			Info []struct {
				Name     string `json:"name"`
				Category string `json:"category"`
			} `json:"info"`
		}
		if err := getJSON(client, fmt.Sprintf("%s/machine/tags/%d", base, mc.ID), "machine tags", &tagResp); err == nil {
			seen := make(map[string]bool)
			// Prioritize Vulnerability & Technology tags over generic Area of Interest
			for _, pass := range []bool{true, false} {
				for _, t := range tagResp.Info {
					n := strings.TrimSpace(t.Name)
					if n == "" || seen[strings.ToLower(n)] {
						continue
					}
					isPriority := strings.EqualFold(t.Category, "Vulnerability") ||
						strings.EqualFold(t.Category, "Technology") ||
						strings.EqualFold(t.Category, "Language")
					if isPriority != pass {
						continue
					}
					seen[strings.ToLower(n)] = true
					intel.Tags = append(intel.Tags, n)
					if len(intel.Tags) >= 6 {
						break
					}
				}
				if len(intel.Tags) >= 6 {
					break
				}
			}
		}
	}

	if len(intel.Modules) == 0 && !mc.Retired && !mc.IsStartingPoint {
		intel.Source = "active-hidden"
	}
	return intel, nil
}
