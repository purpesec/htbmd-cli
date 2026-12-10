package labs

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/purpesec/htbmd-cli/internal/config"
)

// VPNStatus describes the current local OpenVPN tunnel state.
type VPNStatus struct {
	Connected bool
	Interface string
	IPv4      string
	Profile   string
	Managed   bool
}

func vpnStateDir() string {
	return filepath.Join(config.ConfigDir(), "vpn")
}

func vpnPIDPath() string {
	return filepath.Join(vpnStateDir(), "openvpn.pid")
}

func vpnMetaPath() string {
	return filepath.Join(vpnStateDir(), "openvpn.meta")
}

func isManagedOpenVPNRunning() (pid int, alive bool) {
	raw, err := os.ReadFile(vpnPIDPath())
	if err != nil {
		return 0, false
	}
	p, err := strconv.Atoi(strings.TrimSpace(string(raw)))
	if err != nil || p <= 1 {
		return 0, false
	}
	comm, err := os.ReadFile(fmt.Sprintf("/proc/%d/comm", p))
	if err != nil {
		return 0, false
	}
	if !strings.Contains(strings.ToLower(string(comm)), "openvpn") {
		return 0, false
	}
	return p, true
}

func readVPNMeta() (product, ovpnPath string) {
	raw, err := os.ReadFile(vpnMetaPath())
	if err != nil {
		return "", ""
	}
	p, path, ok := strings.Cut(strings.TrimSpace(string(raw)), "|")
	if !ok {
		return "", ""
	}
	return strings.TrimSpace(p), strings.TrimSpace(path)
}

func writeVPNMeta(product, ovpnPath string) {
	if err := os.MkdirAll(vpnStateDir(), 0o700); err != nil {
		return
	}
	_ = os.WriteFile(vpnMetaPath(), []byte(product+"|"+ovpnPath+"\n"), 0o600)
}

// ActiveTunnelStatus inspects local network interfaces and the managed openvpn PID.
func ActiveTunnelStatus() VPNStatus {
	ifaces, err := net.Interfaces()
	if err != nil {
		return VPNStatus{}
	}
	tun, ip := TunnelInterfaceIPv4(ifaces, nil)
	if tun == "" || ip == "" {
		return VPNStatus{}
	}
	_, managed := isManagedOpenVPNRunning()
	_, profilePath := readVPNMeta()
	profile := ""
	if profilePath != "" {
		profile = filepath.Base(profilePath)
	}
	return VPNStatus{
		Connected: true,
		Interface: tun,
		IPv4:      ip,
		Profile:   profile,
		Managed:   managed,
	}
}

// HasMatchingActiveTunnel reports whether a live tunnel IPv4 is already up for the machine's VPN product.
func HasMatchingActiveTunnel(mc Machine) bool {
	cur := ActiveTunnelStatus()
	if !cur.Connected || cur.IPv4 == "" {
		return false
	}
	curProduct, _ := readVPNMeta()
	return shouldReuseTunnel(curProduct, MachineVPNProduct(mc))
}

// NeedsSudoPrompt reports whether Kali Linux requires an interactive sudo authentication
// before launching OpenVPN in the background.
func NeedsSudoPrompt() bool {
	if !DetectHostEnv().IsKali {
		return false
	}
	if os.Geteuid() == 0 {
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	return exec.CommandContext(ctx, "sudo", "-n", "true").Run() != nil
}

// StopBackgroundVPN terminates the htb2md-managed background OpenVPN process cleanly.
func StopBackgroundVPN() error {
	pid, alive := isManagedOpenVPNRunning()
	if !alive {
		_ = os.Remove(vpnPIDPath())
		_ = os.Remove(vpnMetaPath())
		return nil
	}
	pidStr := strconv.Itoa(pid)
	var cmd *exec.Cmd
	if os.Geteuid() == 0 {
		cmd = exec.Command("kill", "-TERM", pidStr)
	} else {
		cmd = exec.Command("sudo", "-n", "kill", "-TERM", pidStr)
	}
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("no se pudo detener OpenVPN (PID %d): %w (%s)", pid, err, strings.TrimSpace(string(out)))
	}
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if _, err := os.Stat(fmt.Sprintf("/proc/%d", pid)); os.IsNotExist(err) {
			break
		}
		time.Sleep(150 * time.Millisecond)
	}
	_ = os.Remove(vpnPIDPath())
	_ = os.Remove(vpnMetaPath())
	return nil
}

// EnsureBackgroundVPN ensures the matching .ovpn is downloaded into <wsDir>/vpn/
// and OpenVPN is connected in the background on Kali Linux with a live tunnel IPv4.
func EnsureBackgroundVPN(ctx context.Context, wsDir string, mc Machine, labsToken string, onPhase func(string)) (VPNStatus, error) {
	if !DetectHostEnv().IsKali {
		return VPNStatus{}, ErrKaliRequired
	}
	emit := func(msg string) {
		if onPhase != nil && msg != "" {
			onPhase(msg)
		}
	}

	wantProduct := MachineVPNProduct(mc)
	vpnDir := filepath.Join(wsDir, "vpn")
	if err := os.MkdirAll(vpnDir, 0o755); err != nil {
		return VPNStatus{}, fmt.Errorf("no se pudo crear %s: %w", vpnDir, err)
	}

	ovpnPath := FirstVPNProfilePath(wsDir)
	if ovpnPath == "" {
		if strings.TrimSpace(labsToken) == "" {
			return VPNStatus{}, errors.New("configura tu sesión de HTB Labs ([1] Login SSO) para descargar la VPN")
		}
		emit("Descargando perfil VPN (" + wantProduct + ")...")
		client, err := NewClient(labsToken)
		if err != nil {
			return VPNStatus{}, err
		}
		dl, err := DownloadVPN(client, wantProduct, vpnDir)
		if err != nil {
			return VPNStatus{}, err
		}
		ovpnPath = dl.FilePath
	}

	cur := ActiveTunnelStatus()
	curProduct, _ := readVPNMeta()
	if cur.Connected && cur.IPv4 != "" {
		if shouldReuseTunnel(curProduct, wantProduct) {
			return VPNStatus{
				Connected: true,
				Interface: cur.Interface,
				IPv4:      cur.IPv4,
				Profile:   filepath.Base(ovpnPath),
				Managed:   cur.Managed,
			}, nil
		}
		emit("Cambiando túnel VPN de " + curProduct + " a " + wantProduct + "...")
		_ = StopBackgroundVPN()
	}

	if ctx.Err() != nil {
		return VPNStatus{}, ctx.Err()
	}

	if err := os.MkdirAll(vpnStateDir(), 0o700); err != nil {
		return VPNStatus{}, fmt.Errorf("no se pudo crear %s: %w", vpnStateDir(), err)
	}
	pidPath := vpnPIDPath()
	logPath := filepath.Join(vpnDir, "openvpn.log")
	_ = os.Remove(logPath)

	ovpnArgs := []string{
		"--config", ovpnPath,
		"--cd", filepath.Dir(ovpnPath),
		"--daemon", "htb2md-vpn",
		"--writepid", pidPath,
		"--log", logPath,
	}

	emit("Iniciando OpenVPN en segundo plano (" + filepath.Base(ovpnPath) + ")...")
	var cmd *exec.Cmd
	if os.Geteuid() == 0 {
		cmd = exec.CommandContext(ctx, "openvpn", ovpnArgs...)
	} else {
		sudoArgs := append([]string{"-n", "openvpn"}, ovpnArgs...)
		cmd = exec.CommandContext(ctx, "sudo", sudoArgs...)
	}
	if out, err := cmd.CombinedOutput(); err != nil {
		if ctx.Err() != nil {
			return VPNStatus{}, ctx.Err()
		}
		msg := strings.TrimSpace(string(out))
		if msg == "" {
			msg = err.Error()
		}
		return VPNStatus{}, fmt.Errorf("OpenVPN no pudo iniciar en segundo plano (%s). Revisa permisos sudo / %s", msg, logPath)
	}

	emit("Esperando asignación de IP en interfaz tun0...")
	deadline := time.Now().Add(25 * time.Second)
	for time.Now().Before(deadline) {
		if ctx.Err() != nil {
			_ = StopBackgroundVPN()
			return VPNStatus{}, ctx.Err()
		}
		st := ActiveTunnelStatus()
		if st.Connected && st.IPv4 != "" {
			writeVPNMeta(wantProduct, ovpnPath)
			return VPNStatus{
				Connected: true,
				Interface: st.Interface,
				IPv4:      st.IPv4,
				Profile:   filepath.Base(ovpnPath),
				Managed:   true,
			}, nil
		}
		if rawLog, err := os.ReadFile(logPath); err == nil {
			if fatal := detectOpenVPNFatalLog(string(rawLog)); fatal != "" {
				_ = StopBackgroundVPN()
				return VPNStatus{}, fmt.Errorf("error en OpenVPN: %s (ver %s)", fatal, logPath)
			}
		}
		select {
		case <-ctx.Done():
			_ = StopBackgroundVPN()
			return VPNStatus{}, ctx.Err()
		case <-time.After(500 * time.Millisecond):
		}
	}

	_ = StopBackgroundVPN()
	return VPNStatus{}, fmt.Errorf("OpenVPN no obtuvo IP en 25s; revisa %s", logPath)
}

func shouldReuseTunnel(currentMetaProduct, wantProduct string) bool {
	if currentMetaProduct == "" {
		// Tunnel was started outside htb2md; reuse it rather than tearing down user's VPN.
		return true
	}
	return currentMetaProduct == wantProduct
}

func detectOpenVPNFatalLog(logContent string) string {
	for _, line := range strings.Split(logContent, "\n") {
		low := strings.ToLower(line)
		switch {
		case strings.Contains(low, "auth_failed"):
			return "AUTH_FAILED (descarga un .ovpn nuevo con [r])"
		case strings.Contains(low, "cannot open tun/tap"):
			return "no se pudo abrir /dev/net/tun (revisa privilegios o WSL)"
		case strings.Contains(low, "exiting due to fatal error"):
			return strings.TrimSpace(line)
		}
	}
	return ""
}
