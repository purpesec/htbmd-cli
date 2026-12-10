package labs

import (
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
)

// Prep statuses used by the Preparación section of the Automation screen.
const (
	PrepOK      = "ok"
	PrepMissing = "missing"
	PrepWarn    = "warn"
	PrepInfo    = "info"
)

// HostEnv describes the OS/distro where htb2md is currently running.
type HostEnv struct {
	GOOS       string
	DistroID   string
	PrettyName string
	IsKali     bool
}

// PrepItem is one row of the local preparation diagnostics.
type PrepItem struct {
	Label  string
	Status string // ok | missing | warn | info
	Env    string // environment label ("Kali Linux", "Windows", "Ubuntu...", ...)
	Detail string
}

// PrepReport lists what is ready (or missing) to prepare or enumerate a machine locally.
type PrepReport struct {
	Items []PrepItem
}

// PrepOptions lets tests inject the command environment.
type PrepOptions struct {
	Host           func() HostEnv
	LookPath       func(string) (string, error)
	Interfaces     func() ([]net.Interface, error)
	InterfaceAddrs func(net.Interface) ([]net.Addr, error)
}

func (o PrepOptions) withDefaults() PrepOptions {
	if o.Host == nil {
		o.Host = DetectHostEnv
	}
	if o.LookPath == nil {
		o.LookPath = exec.LookPath
	}
	if o.Interfaces == nil {
		o.Interfaces = net.Interfaces
	}
	if o.InterfaceAddrs == nil {
		o.InterfaceAddrs = func(ifc net.Interface) ([]net.Addr, error) { return ifc.Addrs() }
	}
	return o
}

// DetectHostEnv inspects the local OS and /etc/os-release to determine if htb2md runs on Kali Linux.
func DetectHostEnv() HostEnv {
	return DetectHostEnvFrom(runtime.GOOS, readEtcOSRelease)
}

func readEtcOSRelease() (string, error) {
	raw, err := os.ReadFile("/etc/os-release")
	if err != nil {
		return "", err
	}
	return string(raw), nil
}

// DetectHostEnvFrom evaluates HostEnv from the given GOOS and /etc/os-release reader.
func DetectHostEnvFrom(goos string, readOSRelease func() (string, error)) HostEnv {
	env := HostEnv{
		GOOS:       goos,
		PrettyName: envLabelForGOOS(goos),
	}
	if goos != "linux" {
		return env
	}
	if readOSRelease != nil {
		if raw, err := readOSRelease(); err == nil {
			id, idLike, pretty := parseOSRelease(raw)
			env.DistroID = strings.ToLower(id)
			if pretty != "" {
				env.PrettyName = pretty
			} else if id != "" {
				env.PrettyName = id
			}
			env.IsKali = env.DistroID == "kali" || containsWord(strings.ToLower(idLike), "kali")
		}
	}
	return env
}

func parseOSRelease(content string) (id, idLike, pretty string) {
	for _, line := range strings.Split(content, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		v = strings.TrimSpace(v)
		v = strings.Trim(v, `"'`)
		switch strings.TrimSpace(k) {
		case "ID":
			id = v
		case "ID_LIKE":
			idLike = v
		case "PRETTY_NAME":
			pretty = v
		}
	}
	return id, idLike, pretty
}

func containsWord(s, target string) bool {
	for _, f := range strings.Fields(s) {
		if f == target {
			return true
		}
	}
	return false
}

func envLabelForGOOS(goos string) string {
	switch goos {
	case "windows":
		return "Windows"
	case "darwin":
		return "macOS"
	case "android":
		return "Android (Termux)"
	default:
		return "Linux"
	}
}

// CheckPreparation inspects the local environment without any network activity
// to HTB: Kali Linux host requirement, target IP, saved .ovpn profile,
// active tunnel interface, and tool availability (nmap, openvpn).
func CheckPreparation(wsDir, targetIP string) PrepReport {
	return CheckPreparationOpts(wsDir, targetIP, PrepOptions{})
}

func CheckPreparationOpts(wsDir, targetIP string, opts PrepOptions) PrepReport {
	opts = opts.withDefaults()
	host := opts.Host()
	envLabel := host.PrettyName
	if envLabel == "" {
		envLabel = envLabelForGOOS(host.GOOS)
	}

	var rep PrepReport
	add := func(label, status, env, detail string) {
		rep.Items = append(rep.Items, PrepItem{Label: label, Status: status, Env: env, Detail: detail})
	}

	// 0. Host environment check (automation strictly requires native Kali Linux).
	if host.IsKali {
		add("Entorno", PrepOK, "Kali Linux", envLabel+" (automatización habilitada)")
	} else {
		add("Entorno", PrepWarn, envLabel, "Automatización solo disponible en Kali Linux · ubícate en Kali Linux y ejecuta htb2md allí")
	}

	// 1. Target IP availability.
	if ip := strings.TrimSpace(targetIP); ip != "" {
		add("IP objetivo", PrepOK, envLabel, ip+" (activa / lista)")
	} else if host.IsKali {
		add("IP objetivo", PrepInfo, "Kali Linux", "pendiente · pulsa [a] para encender/obtener IP o [e] para escribirla")
	} else {
		add("IP objetivo", PrepInfo, envLabel, "no disponible en caché")
	}

	// 2. Saved VPN profile inside the internal runtime directory.
	profile := FirstVPNProfilePath(wsDir)
	envShort := envLabel
	if host.IsKali {
		envShort = "Kali Linux"
	}
	if profile != "" {
		add("Perfil .ovpn", PrepOK, envShort, filepath.Base(profile)+" (listo)")
	} else {
		add("Perfil .ovpn", PrepWarn, envShort, "sin perfil descargado; pulsa [r] o [a] con sesión HTB")
	}

	// 3. Tunnel adapter & pentest tools check ONLY when running inside Kali Linux.
	if !host.IsKali {
		return rep
	}

	tun, tunIP := "", ""
	if ifaces, err := opts.Interfaces(); err == nil {
		tun, tunIP = TunnelInterfaceIPv4(ifaces, opts.InterfaceAddrs)
	}
	switch {
	case tun != "" && tunIP != "":
		add("Túnel VPN", PrepOK, "Kali Linux", fmt.Sprintf("activo · %s -> %s", tun, tunIP))
	case tun != "":
		add("Túnel VPN", PrepOK, "Kali Linux", "interfaz activa: "+tun)
	default:
		add("Túnel VPN", PrepWarn, "Kali Linux", "sin interfaz tun activa (pulsa [a] o [v] para conectar VPN)")
	}

	for _, tool := range []string{"nmap", "openvpn"} {
		p, err := opts.LookPath(tool)
		if err == nil && p != "" {
			add(tool, PrepOK, "Kali Linux", p)
		} else {
			add(tool, PrepMissing, "Kali Linux", "no encontrado; instálalo: sudo apt install "+tool)
		}
	}

	return rep
}

// FirstVPNProfilePath returns the absolute/full path to the first .ovpn file inside <wsDir>/vpn/.
func FirstVPNProfilePath(wsDir string) string {
	matches, err := filepath.Glob(filepath.Join(wsDir, "vpn", "*.ovpn"))
	if err != nil || len(matches) == 0 {
		return ""
	}
	sort.Strings(matches)
	return matches[0]
}

// HasVPNProfile reports whether at least one .ovpn profile exists inside <wsDir>/vpn/.
func HasVPNProfile(wsDir string) bool {
	return FirstVPNProfilePath(wsDir) != ""
}

// findVPNProfile returns the workspace-relative path of the first .ovpn file in vpn/.
func findVPNProfile(wsDir string) string {
	full := FirstVPNProfilePath(wsDir)
	if full == "" {
		return ""
	}
	rel, err := filepath.Rel(wsDir, full)
	if err != nil {
		return ""
	}
	return rel
}

// TunnelInterfaceIPv4 finds the first VPN tunnel adapter and returns its interface name and IPv4 (if assigned).
func TunnelInterfaceIPv4(ifaces []net.Interface, addrsFn func(net.Interface) ([]net.Addr, error)) (name string, ipv4 string) {
	if addrsFn == nil {
		addrsFn = func(ifc net.Interface) ([]net.Addr, error) { return ifc.Addrs() }
	}
	var matching []net.Interface
	for _, ifc := range ifaces {
		n := strings.ToLower(ifc.Name)
		if strings.Contains(n, "tun") || strings.Contains(n, "tap") || strings.Contains(n, "wintun") ||
			strings.Contains(n, "openvpn") {
			matching = append(matching, ifc)
		}
	}
	sort.Slice(matching, func(i, j int) bool { return matching[i].Name < matching[j].Name })
	if len(matching) == 0 {
		return "", ""
	}
	for _, ifc := range matching {
		addrs, err := addrsFn(ifc)
		if err != nil {
			continue
		}
		for _, a := range addrs {
			var ip net.IP
			switch v := a.(type) {
			case *net.IPNet:
				ip = v.IP
			case *net.IPAddr:
				ip = v.IP
			}
			if ip == nil {
				continue
			}
			if ip4 := ip.To4(); ip4 != nil && !ip4.IsLoopback() {
				return ifc.Name, ip4.String()
			}
		}
	}
	return matching[0].Name, ""
}

// tunnelAdapterNames filters interface names that look like VPN tunnels.
func tunnelAdapterNames(ifaces []net.Interface) []string {
	var names []string
	for _, ifc := range ifaces {
		n := strings.ToLower(ifc.Name)
		if strings.Contains(n, "tun") || strings.Contains(n, "tap") || strings.Contains(n, "wintun") ||
			strings.Contains(n, "openvpn") {
			names = append(names, ifc.Name)
		}
	}
	sort.Strings(names)
	return names
}

var errNoTools = errors.New("no se encontró nmap en Kali Linux; instálalo con: sudo apt install nmap")
