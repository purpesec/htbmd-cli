package labs

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// EnumCommandsLog is the commands log inside <workspace>/nmap/.
const EnumCommandsLog = "commands.log"

// Max targeted ports in the combined -sV -sC scan to keep a run bounded and fast.
const maxTargetedPorts = 25

// ErrKaliRequired is returned when automated enumeration is invoked outside native Kali Linux.
var ErrKaliRequired = errors.New("la automatización solo funciona en Kali Linux; ubícate en Kali Linux y ejecuta htb2md desde ahí")

// EnumRunResult describes a finished (or cancelled) enumeration run.
type EnumRunResult struct {
	IP        string
	Env       string // "Kali Linux (nmap)"
	ScansDir  string
	LogPath   string
	Commands  []string
	Cancelled bool
	Err       error
}

// EnumRunOptions configures RunEnumeration; nil fields use the real environment.
type EnumRunOptions struct {
	WorkspaceDir string
	TargetIP     string
	OnPhase      func(phase string)
	OnPartial    func()
	Host         func() HostEnv
	IsRoot       func() bool
	LookPath     func(string) (string, error)
	Exec         func(ctx context.Context, name string, args []string, env []string, dir string) (string, error)
}

func (o EnumRunOptions) withDefaults() EnumRunOptions {
	if o.Host == nil {
		o.Host = DetectHostEnv
	}
	if o.IsRoot == nil {
		o.IsRoot = func() bool { return os.Geteuid() == 0 }
	}
	if o.LookPath == nil {
		o.LookPath = exec.LookPath
	}
	if o.Exec == nil {
		o.Exec = execCombined
	}
	return o
}

// execCombined runs a command and returns its combined output.
func execCombined(ctx context.Context, name string, args []string, env []string, dir string) (string, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = dir
	if len(env) > 0 {
		cmd.Env = append(os.Environ(), env...)
	}
	out, err := cmd.CombinedOutput()
	return string(out), err
}

// ValidateTargetIP checks that ip is a usable IP address.
func ValidateTargetIP(ip string) error {
	addr, err := netip.ParseAddr(strings.TrimSpace(ip))
	if err != nil || !addr.IsValid() {
		return fmt.Errorf("dirección IP no válida (ej. 10.129.1.1): %q", strings.TrimSpace(ip))
	}
	return nil
}

// RunEnumeration automates local enumeration storing all outputs directly inside
// <workspace>/nmap/ (_quick_tcp_nmap, _full_tcp_nmap, _top_20_udp_nmap,
// per-port tcp_<port>_<service>_nmap reports and _commands.log).
// Strictly requires running natively on Kali Linux.
func RunEnumeration(ctx context.Context, opts EnumRunOptions) EnumRunResult {
	opts = opts.withDefaults()
	ip := strings.TrimSpace(opts.TargetIP)
	res := &EnumRunResult{
		IP:       ip,
		ScansDir: filepath.Join(opts.WorkspaceDir, "nmap"),
	}
	res.LogPath = filepath.Join(res.ScansDir, EnumCommandsLog)

	if ctx.Err() != nil {
		res.Cancelled = true
		return *res
	}

	host := opts.Host()
	if !host.IsKali {
		res.Err = fmt.Errorf("%w (entorno actual: %s)", ErrKaliRequired, host.PrettyName)
		return *res
	}

	if err := os.MkdirAll(res.ScansDir, 0o755); err != nil {
		res.Err = fmt.Errorf("no se pudo crear %s: %w", res.ScansDir, err)
		return *res
	}
	for _, sub := range []string{"services", "xml"} {
		if err := os.MkdirAll(filepath.Join(res.ScansDir, sub), 0o755); err != nil {
			res.Err = fmt.Errorf("no se pudo crear %s/%s: %w", res.ScansDir, sub, err)
			return *res
		}
	}
	CleanPartialXMLs(filepath.Join(res.ScansDir, "xml"))
	cleanStaleScanFiles(res.ScansDir, ip)

	phase := func(label string) {
		if opts.OnPhase != nil {
			opts.OnPhase(label)
		}
	}
	logCmd := func(cmdline string) {
		res.Commands = append(res.Commands, cmdline)
		appendCommandLog(res.LogPath, cmdline)
	}

	// Native nmap pipeline on Kali Linux.
	if nmapPath, err := opts.LookPath("nmap"); err == nil && nmapPath != "" {
		return *runKaliNmap(ctx, opts, res, nmapPath, phase, logCmd)
	}

	res.Err = errNoTools
	return *res
}

func runKaliNmap(ctx context.Context, opts EnumRunOptions, res *EnumRunResult, nmapPath string,
	phase func(string), logCmd func(string)) *EnumRunResult {
	res.Env = "Kali Linux (nmap)"
	sFlag := "-sT"
	if opts.IsRoot() {
		sFlag = "-sS"
	}
	run := func(cmdline string, tolerateErr bool) error {
		full := "nmap " + cmdline
		phase(full)
		logCmd(full)
		args := strings.Fields(cmdline)
		out, err := opts.Exec(ctx, nmapPath, args, nil, res.ScansDir)
		if err != nil && !tolerateErr {
			if ctx.Err() != nil {
				res.Cancelled = true
				return err
			}
			return fmt.Errorf("%s: %w (%s)", full, err, strings.TrimSpace(out))
		}
		return nil
	}

	// Phase 1: fast all-TCP open port discovery (~8-12s).
	if err := run(fmt.Sprintf("-p- --open --min-rate 5000 --max-retries 1 -T4 -Pn -n %s %s -oN 01-ports-tcp.nmap -oX xml/02-full-tcp.xml", sFlag, res.IP), false); err != nil {
		res.Err = err
		return res
	}
	if ctx.Err() != nil {
		res.Cancelled = true
		return res
	}
	if opts.OnPartial != nil {
		opts.OnPartial()
	}

	// Phase 2: single combined concurrent -sV -sC scan across discovered open TCP ports (~8-18s).
	ports := openPortsFromScans(res.ScansDir)
	if len(ports) > 0 {
		portNums := make([]string, 0, len(ports))
		for _, p := range ports {
			portNums = append(portNums, fmt.Sprintf("%d", p.port))
		}
		portList := strings.Join(portNums, ",")
		if err := run(fmt.Sprintf("-Pn -n -T4 %s -sV --version-intensity 3 -sC --script-timeout 8s --host-timeout 45s -p %s %s -oN 02-services-tcp.nmap -oX xml/02-services-tcp.xml",
			sFlag, portList, res.IP), true); err != nil {
			res.Err = err
			return res
		}
	}
	if ctx.Err() != nil {
		res.Cancelled = true
		return res
	}
	phase("Enumeración terminada: " + res.ScansDir)
	return res
}

type portInfo struct {
	port    uint16
	service string
}

// openPortsFromScans reads the full TCP XML and returns unique open TCP ports.
func openPortsFromScans(scansDir string) []portInfo {
	root, err := os.OpenRoot(scansDir)
	if err != nil {
		return nil
	}
	defer root.Close()
	rows, err := readNmapReport(root, "xml/02-full-tcp.xml")
	if err != nil {
		rows, err = readNmapReport(root, "_full_tcp_nmap.xml")
		if err != nil {
			return nil
		}
	}
	seen := map[uint16]bool{}
	var ports []portInfo
	for _, row := range rows {
		if row.Protocol != "tcp" || seen[row.Port] {
			continue
		}
		seen[row.Port] = true
		service := sanitizeSlug(row.Name)
		if service == "" {
			service = "tcp"
		}
		ports = append(ports, portInfo{port: row.Port, service: service})
	}
	sort.Slice(ports, func(i, j int) bool { return ports[i].port < ports[j].port })
	if len(ports) > maxTargetedPorts {
		ports = ports[:maxTargetedPorts]
	}
	return ports
}

// HasEnumerationResults reports whether a complete full TCP scan XML already exists for the exact target ip.
func HasEnumerationResults(wsDir, ip string) bool {
	ip = strings.TrimSpace(ip)
	if ip == "" {
		return false
	}
	candidates := []string{
		filepath.Join(wsDir, "nmap", "xml", "02-full-tcp.xml"),
		filepath.Join(wsDir, "nmap", "_full_tcp_nmap.xml"),
		filepath.Join(wsDir, "results", ip, "scans", "_full_tcp_nmap.xml"),
	}
	for _, p := range candidates {
		if raw, err := os.ReadFile(p); err == nil {
			s := string(raw)
			if (strings.Contains(s, "</nmaprun>") || strings.Contains(s, "<nmaprun/>")) && strings.Contains(s, ip) {
				return true
			}
		}
	}
	return false
}

// cleanStaleScanFiles removes old scan files belonging to a different IP (or legacy per-port scans)
// so re-enumerating a machine with a new IP never mixes stale ports/services from earlier runs.
func cleanStaleScanFiles(scansDir, targetIP string) {
	targetIP = strings.TrimSpace(targetIP)
	if entries, err := os.ReadDir(filepath.Join(scansDir, "services")); err == nil {
		for _, e := range entries {
			if !e.IsDir() {
				_ = os.Remove(filepath.Join(scansDir, "services", e.Name()))
			}
		}
	}
	for _, legacy := range []string{"01-quick-tcp.nmap", "03-udp-top20.nmap"} {
		_ = os.Remove(filepath.Join(scansDir, legacy))
	}
	xmlDir := filepath.Join(scansDir, "xml")
	if entries, err := os.ReadDir(xmlDir); err == nil {
		for _, e := range entries {
			if e.IsDir() {
				continue
			}
			p := filepath.Join(xmlDir, e.Name())
			raw, rerr := os.ReadFile(p)
			if rerr != nil {
				_ = os.Remove(p)
				continue
			}
			s := string(raw)
			isComplete := strings.Contains(s, "</nmaprun>") || strings.Contains(s, "<nmaprun/>")
			matchesIP := targetIP != "" && strings.Contains(s, targetIP)
			if !isComplete || !matchesIP {
				_ = os.Remove(p)
			}
		}
	}
}

// CleanPartialXMLs removes truncated XML files left by interrupted nmap scans.
func CleanPartialXMLs(xmlDir string) {
	entries, err := os.ReadDir(xmlDir)
	if err != nil {
		return
	}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(strings.ToLower(e.Name()), ".xml") {
			continue
		}
		p := filepath.Join(xmlDir, e.Name())
		if raw, err := os.ReadFile(p); err == nil {
			s := string(raw)
			if !strings.Contains(s, "</nmaprun>") && !strings.Contains(s, "<nmaprun/>") {
				_ = os.Remove(p)
			}
		}
	}
}

// appendCommandLog appends an AutoRecon-style timestamped command line.
func appendCommandLog(path, cmdline string) {
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	defer f.Close()
	fmt.Fprintf(f, "[%s] %s\n", time.Now().UTC().Format("2006-01-02 15:04:05"), cmdline)
}
