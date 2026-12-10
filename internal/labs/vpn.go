package labs

import (
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

// VPNProduct constants matching HTB Labs API v4 /connections/servers?product=...
const (
	VPNProductLabs          = "labs"
	VPNProductStartingPoint = "starting_point"
	VPNProductCompetitive   = "competitive"
)

// VPNDownloadResult describes a downloaded .ovpn configuration file.
type VPNDownloadResult struct {
	Product    string
	ServerID   int
	ServerName string
	FilePath   string
}

// MachineVPNProduct returns the exact HTB VPN product required by a machine.
func MachineVPNProduct(m Machine) string {
	if m.IsStartingPoint {
		return VPNProductStartingPoint
	}
	return VPNProductLabs
}

// DownloadVPN fetches the user's assigned VPN server for the given HTB product
// ("starting_point", "labs", or "competitive") and downloads its .ovpn file into destDir.
func DownloadVPN(client *http.Client, product, destDir string) (VPNDownloadResult, error) {
	return DownloadVPNWithBase(client, APIBase, product, destDir)
}

func DownloadVPNWithBase(client *http.Client, baseURL, product, destDir string) (VPNDownloadResult, error) {
	base := strings.TrimRight(baseURL, "/")
	if product == "" {
		product = VPNProductLabs
	}

	var srvResp struct {
		Status bool `json:"status"`
		Data   struct {
			Disabled bool `json:"disabled"`
			Assigned *struct {
				ID           int    `json:"id"`
				FriendlyName string `json:"friendly_name"`
				Location     string `json:"location"`
			} `json:"assigned"`
		} `json:"data"`
	}
	if err := getJSON(client, fmt.Sprintf("%s/connections/servers?product=%s", base, product), "VPN servers ("+product+")", &srvResp); err != nil {
		return VPNDownloadResult{}, err
	}
	if srvResp.Data.Assigned == nil || srvResp.Data.Assigned.ID <= 0 {
		return VPNDownloadResult{}, fmt.Errorf("no assigned VPN server for product %q; pick a server once in app.hackthebox.com", product)
	}

	srvID := srvResp.Data.Assigned.ID
	srvName := strings.TrimSpace(srvResp.Data.Assigned.FriendlyName)
	if srvName == "" {
		srvName = fmt.Sprintf("server-%d", srvID)
	}

	// Download UDP .ovpn (tcp=0)
	req, err := http.NewRequest(http.MethodGet, fmt.Sprintf("%s/access/ovpnfile/%d/0", base, srvID), nil)
	if err != nil {
		return VPNDownloadResult{}, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return VPNDownloadResult{}, fmt.Errorf("could not download .ovpn for %s: %w", srvName, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return VPNDownloadResult{}, fmt.Errorf("HTB returned HTTP %d downloading .ovpn for %s (ID %d)", resp.StatusCode, srvName, srvID)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return VPNDownloadResult{}, err
	}
	if !strings.Contains(string(body), "remote ") && !strings.Contains(string(body), "dev tun") {
		return VPNDownloadResult{}, fmt.Errorf("downloaded file does not look like a valid OpenVPN profile")
	}

	if err := os.MkdirAll(destDir, 0o755); err != nil {
		return VPNDownloadResult{}, err
	}

	prefix := "labs"
	if product == VPNProductStartingPoint {
		prefix = "starting-point"
	} else if product == VPNProductCompetitive {
		prefix = "competitive"
	}
	fileName := fmt.Sprintf("%s-%s.ovpn", prefix, sanitizeSlug(srvName))
	outPath := filepath.Join(destDir, fileName)
	if err := os.WriteFile(outPath, body, 0o600); err != nil {
		return VPNDownloadResult{}, err
	}

	return VPNDownloadResult{
		Product:    product,
		ServerID:   srvID,
		ServerName: srvName,
		FilePath:   outPath,
	}, nil
}

func sanitizeSlug(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	var b strings.Builder
	prevDash := false
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
			prevDash = false
		} else if !prevDash && b.Len() > 0 {
			b.WriteByte('-')
			prevDash = true
		}
	}
	return strings.Trim(b.String(), "-")
}
