package labs

import (
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/purpesec/htbmd-cli/internal/config"
)

// WorkspaceResult reports what was created/downloaded for a machine workspace.
type WorkspaceResult struct {
	Dir        string
	WriteupMD  string
	VPNFile    string
	VPNServer  string
	VPNProduct string
	VPNWarning string
}

// DefaultLabsRoot derives ~/HTB-Labs next to the user's configured Academy output directory.
func DefaultLabsRoot(academyOutputDir string) string {
	home, err := os.UserHomeDir()
	if err == nil && home != "" {
		return filepath.Join(home, "HTB-Labs")
	}
	if strings.TrimSpace(academyOutputDir) != "" {
		return filepath.Join(filepath.Dir(academyOutputDir), "HTB-Labs")
	}
	return "HTB-Labs"
}

// MachineWorkspaceDir returns the canonical workspace folder for a machine:
//   - Starting Point: <labsRoot>/Starting-Point/Tier-0/<Machine>
//   - Regular Machine: <labsRoot>/Machines/<Machine>
func MachineWorkspaceDir(labsRoot string, m Machine) string {
	safeName := sanitizeFolderName(m.Name)
	if m.IsStartingPoint {
		tierDir := fmt.Sprintf("Tier-%d", m.TierNum)
		return filepath.Join(labsRoot, "Starting-Point", tierDir, safeName)
	}
	return filepath.Join(labsRoot, "Machines", safeName)
}

// MachineRuntimeDir returns the hidden internal cache directory (~/.config/htbacademy2md/labs-runtime/<slug>)
// used to hold temporary .ovpn profiles and scan XMLs without creating folders in the user's home/workspace.
func MachineRuntimeDir(m Machine) string {
	slug := sanitizeSlug(m.Name)
	if slug == "" {
		slug = "machine"
	}
	return filepath.Join(config.ConfigDir(), "labs-runtime", slug)
}

// WorkspaceExists reports whether a local workspace folder already exists for a machine.
func WorkspaceExists(labsRoot string, m Machine) bool {
	info, err := os.Stat(MachineWorkspaceDir(labsRoot, m))
	return err == nil && info.IsDir()
}

// CreateMachineWorkspace scaffolds the machine directory (nmap/, exploits/, loot/, vpn/, writeup.md)
// and downloads the exact matching .ovpn (Starting Point vs Regular Machines) into vpn/.
func CreateMachineWorkspace(client *http.Client, labsRoot string, m Machine) (WorkspaceResult, error) {
	return CreateMachineWorkspaceWithBase(client, APIBase, labsRoot, m)
}

func CreateMachineWorkspaceWithBase(client *http.Client, baseURL, labsRoot string, m Machine) (WorkspaceResult, error) {
	dir := MachineWorkspaceDir(labsRoot, m)
	res := WorkspaceResult{
		Dir:        dir,
		VPNProduct: MachineVPNProduct(m),
	}

	for _, sub := range []string{"nmap", "exploits", "loot", "vpn"} {
		if err := os.MkdirAll(filepath.Join(dir, sub), 0o755); err != nil {
			return res, fmt.Errorf("could not create workspace directory %s: %w", dir, err)
		}
	}

	// Download the exact matching VPN profile into <machine>/vpn/
	vpnDir := filepath.Join(dir, "vpn")
	if client != nil {
		vpnRes, err := DownloadVPNWithBase(client, baseURL, res.VPNProduct, vpnDir)
		if err != nil {
			res.VPNWarning = err.Error()
		} else {
			res.VPNFile = vpnRes.FilePath
			res.VPNServer = vpnRes.ServerName
		}
	}

	// Create pre-filled writeup.md if not already present (never overwrite user notes!)
	writeupPath := filepath.Join(dir, "writeup.md")
	res.WriteupMD = writeupPath
	if _, err := os.Stat(writeupPath); os.IsNotExist(err) {
		category := "HTB Labs Machine"
		if m.IsStartingPoint {
			category = fmt.Sprintf("Starting Point (%s)", m.Tier)
		}
		vpnFileRel := "vpn/<profile>.ovpn"
		if res.VPNFile != "" {
			vpnFileRel = "vpn/" + filepath.Base(res.VPNFile)
		}
		htbURL := "https://app.hackthebox.com/machines/" + strings.ReplaceAll(m.Name, " ", "%20")

		var b strings.Builder
		b.WriteString("---\n")
		b.WriteString(fmt.Sprintf("machine: %q\n", m.Name))
		if m.ID > 0 {
			b.WriteString(fmt.Sprintf("machine_id: %d\n", m.ID))
		}
		b.WriteString(fmt.Sprintf("os: %q\n", m.OS))
		b.WriteString(fmt.Sprintf("difficulty: %q\n", m.Difficulty))
		b.WriteString(fmt.Sprintf("category: %q\n", category))
		b.WriteString(fmt.Sprintf("vpn_type: %q\n", res.VPNProduct))
		b.WriteString(fmt.Sprintf("source: %q\n", htbURL))
		b.WriteString(fmt.Sprintf("created_at: %q\n", time.Now().Format("2006-01-02")))
		b.WriteString("tags:\n  - htb-labs\n")
		if m.IsStartingPoint {
			b.WriteString("  - starting-point\n")
		}
		if osTag := sanitizeSlug(m.OS); osTag != "" {
			b.WriteString("  - " + osTag + "\n")
		}
		if diffTag := sanitizeSlug(m.Difficulty); diffTag != "" {
			b.WriteString("  - " + diffTag + "\n")
		}
		b.WriteString("---\n\n")
		b.WriteString(fmt.Sprintf("# %s — %s (%s)\n\n", m.Name, m.OS, m.Difficulty))
		b.WriteString(fmt.Sprintf("- **Categoría**: %s\n", category))
		b.WriteString(fmt.Sprintf("- **VPN requerida**: `%s` (`%s`)\n", res.VPNProduct, vpnFileRel))
		b.WriteString(fmt.Sprintf("- **HTB Link**: %s\n\n", htbURL))
		b.WriteString("## 0. Conexión VPN & Preparación\n\n```bash\n")
		b.WriteString(fmt.Sprintf("# Conectar a la VPN correcta (%s)\nsudo openvpn %s\n\n", res.VPNProduct, vpnFileRel))
		b.WriteString("# Guardar IP objetivo\nexport IP=<TARGET_IP>\n```\n\n")
		b.WriteString("## 1. Reconocimiento & Nmap\n\n```bash\n")
		b.WriteString("nmap -p- --open -sS --min-rate 5000 -n -Pn $IP -oG nmap/allports\n")
		b.WriteString("nmap -sC -sV -p<PORTS> $IP -oN nmap/targeted\n```\n\n")
		b.WriteString("## 2. Enumeración\n\n[Resumen de informes locales](" + EnumerationFile + ")\n\n- [ ] Servicios web / directorios\n- [ ] Credenciales / usuarios\n- [ ] Vectores de acceso inicial\n\n")
		b.WriteString("## 3. Foothold / User Flag\n\n> Documenta aquí cómo conseguiste acceso inicial.\n\n")
		b.WriteString("## 4. Escalada de Privilegios / Root Flag\n\n> Documenta aquí la escalada a root/Administrator.\n")

		file, err := os.OpenFile(writeupPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
		if errors.Is(err, os.ErrExist) {
			return res, nil
		}
		if err != nil {
			return res, err
		}
		_, err = file.WriteString(b.String())
		if err := errors.Join(err, file.Close()); err != nil {
			return res, err
		}
	} else if err != nil {
		return res, err
	}

	return res, nil
}

func sanitizeFolderName(name string) string {
	clean := strings.TrimSpace(name)
	for _, bad := range []string{"/", "\\", ":", "*", "?", "\"", "<", ">", "|"} {
		clean = strings.ReplaceAll(clean, bad, "-")
	}
	if clean == "" || clean == "." || clean == ".." {
		return "machine"
	}
	return clean
}
