package labs

import (
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode"
)

const EnumerationFile = "enumeracion.md"
const maxReportBytes = 32 << 20
const enumerationMarker = "<!-- htb2md:enumeration -->\n"

type ObservedService struct {
	Address  netip.Addr
	Protocol string
	Port     uint16
	Name     string
	Version  string
	Sources  []string
}

type Enumeration struct {
	Services []ObservedService
	Evidence []string
	Warnings []string
}

type serviceKey struct {
	address  netip.Addr
	protocol string
	port     uint16
}

// ReadEnumeration reads existing files from the machine's workspace.
func ReadEnumeration(dir string) (Enumeration, error) {
	var result Enumeration
	root, err := os.OpenRoot(dir)
	if err != nil {
		return result, err
	}
	defer root.Close()

	dirs := []string{"nmap", "scans"}
	targets, err := fs.ReadDir(root.FS(), "results")
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		result.Warnings = append(result.Warnings, "results: "+err.Error())
	}
	for _, target := range targets {
		if target.IsDir() {
			dirs = append(dirs, "results/"+target.Name()+"/scans")
		}
	}

	services := make(map[serviceKey]ObservedService)
	for _, folder := range dirs {
		info, err := root.Lstat(filepath.FromSlash(folder))
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil || !info.IsDir() {
			result.Warnings = append(result.Warnings, folder+": no se pudo leer la carpeta")
			continue
		}
		err = fs.WalkDir(root.FS(), folder, func(path string, entry fs.DirEntry, err error) error {
			if err != nil {
				result.Warnings = append(result.Warnings, path+": "+err.Error())
				return nil
			}
			if !entry.Type().IsRegular() {
				return nil
			}
			ext := strings.ToLower(filepath.Ext(path))
			switch ext {
			case ".xml", ".nmap", ".gnmap", ".txt", ".log", ".md", ".csv", ".json":
				result.Evidence = append(result.Evidence, path)
			}
			if ext != ".xml" {
				return nil
			}
			found, err := readNmapReport(root, path)
			if err != nil {
				result.Warnings = append(result.Warnings, path+": "+err.Error())
				return nil
			}
			for _, row := range found {
				key := serviceKey{row.Address, row.Protocol, row.Port}
				old, exists := services[key]
				if !exists || row.Version != "" && old.Version == "" ||
					row.Version == old.Version && old.Name == "" {
					row.Sources = old.Sources
					old = row
				}
				if len(old.Sources) == 0 || old.Sources[len(old.Sources)-1] != path {
					old.Sources = append(old.Sources, path)
				}
				services[key] = old
			}
			return nil
		})
		if err != nil {
			return result, err
		}
	}
	for _, row := range services {
		sort.Strings(row.Sources)
		result.Services = append(result.Services, row)
	}
	sort.Slice(result.Services, func(i, j int) bool {
		a, b := result.Services[i], result.Services[j]
		if a.Address != b.Address {
			return a.Address.Less(b.Address)
		}
		if a.Protocol != b.Protocol {
			return a.Protocol < b.Protocol
		}
		return a.Port < b.Port
	})
	sort.Strings(result.Evidence)
	return result, nil
}

type nmapRun struct {
	XMLName xml.Name `xml:"nmaprun"`
	Hosts   []struct {
		Addresses []struct {
			Value string `xml:"addr,attr"`
			Kind  string `xml:"addrtype,attr"`
		} `xml:"address"`
		Ports []struct {
			Protocol string `xml:"protocol,attr"`
			ID       uint16 `xml:"portid,attr"`
			State    struct {
				Value string `xml:"state,attr"`
			} `xml:"state"`
			Service struct {
				Name    string `xml:"name,attr"`
				Product string `xml:"product,attr"`
				Version string `xml:"version,attr"`
			} `xml:"service"`
		} `xml:"ports>port"`
	} `xml:"host"`
}

func readNmapReport(root *os.Root, path string) ([]ObservedService, error) {
	f, err := root.Open(filepath.FromSlash(path))
	if err != nil {
		return nil, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > maxReportBytes {
		return nil, errors.New("se esperaba un archivo XML de hasta 32 MiB")
	}
	var report nmapRun
	d := xml.NewDecoder(io.LimitReader(f, maxReportBytes+1))
	if err := d.Decode(&report); err != nil {
		return nil, fmt.Errorf("XML de Nmap: %w", err)
	}
	var rows []ObservedService
	for _, host := range report.Hosts {
		for _, address := range host.Addresses {
			if address.Kind != "ipv4" && address.Kind != "ipv6" {
				continue
			}
			ip, err := netip.ParseAddr(address.Value)
			if err != nil {
				continue
			}
			for _, port := range host.Ports {
				if port.State.Value != "open" || port.ID == 0 {
					continue
				}
				version := strings.TrimSpace(port.Service.Product + " " + port.Service.Version)
				rows = append(rows, ObservedService{Address: ip, Port: port.ID,
					Protocol: plainText(port.Protocol), Name: plainText(port.Service.Name), Version: plainText(version)})
			}
		}
	}
	return rows, nil
}

func plainText(s string) string {
	return strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, s))
}

func markdownCell(s string) string {
	return strings.NewReplacer("\\", "\\\\", "|", "\\|", "[", "\\[", "]", "\\]", "*", "\\*", "_", "\\_", "`", "\\`",
		"&", "&amp;", "<", "&lt;", ">", "&gt;", "!", "\\!").Replace(plainText(s))
}

func evidenceLink(path string) string {
	target := url.URL{Path: path}
	return "[" + markdownCell(path) + "](<" + target.String() + ">)"
}

// WriteEnumeration replaces only reports generated by htb2md.
func WriteEnumeration(dir, machine string, report Enumeration) error {
	path := filepath.Join(dir, EnumerationFile)
	info, err := os.Lstat(path)
	if err == nil {
		if !info.Mode().IsRegular() {
			return errors.New("enumeracion.md no es un archivo regular")
		}
		current, err := os.Open(path)
		if err != nil {
			return err
		}
		prefix := make([]byte, len(enumerationMarker))
		_, err = io.ReadFull(current, prefix)
		current.Close()
		if err != nil || string(prefix) != enumerationMarker {
			return errors.New("enumeracion.md ya existe y contiene notas propias")
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}

	var b strings.Builder
	b.WriteString(enumerationMarker)
	fmt.Fprintf(&b, "# Enumeración · %s\n\n", markdownCell(machine))
	if len(report.Services) == 0 {
		b.WriteString("No hay servicios abiertos en los informes XML disponibles.\n\n")
	} else {
		b.WriteString("| Dirección | Puerto | Servicio | Versión |\n| --- | --- | --- | --- |\n")
		for _, row := range report.Services {
			fmt.Fprintf(&b, "| %s | %d/%s | %s | %s |\n", row.Address, row.Port, markdownCell(row.Protocol),
				markdownCell(row.Name), markdownCell(row.Version))
		}
		b.WriteByte('\n')
	}
	var readable []string
	for _, path := range report.Evidence {
		if strings.ToLower(filepath.Ext(path)) != ".xml" {
			readable = append(readable, path)
		}
	}
	if len(readable) > 0 {
		b.WriteString("## Escaneos guardados\n\n")
		for _, path := range readable {
			fmt.Fprintln(&b, "- "+evidenceLink(path))
		}
		b.WriteByte('\n')
	}
	if len(report.Warnings) > 0 {
		b.WriteString("## Avisos de lectura\n\n")
		for _, warning := range report.Warnings {
			fmt.Fprintln(&b, "- "+markdownCell(warning))
		}
	}
	tmp, err := os.CreateTemp(dir, ".enumeracion-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, writeErr := tmp.WriteString(b.String())
	if err := errors.Join(writeErr, tmp.Close()); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}
