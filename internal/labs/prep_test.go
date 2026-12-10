package labs

import (
	"errors"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func kaliHost() HostEnv {
	return HostEnv{GOOS: "linux", DistroID: "kali", PrettyName: "Kali GNU/Linux Rolling", IsKali: true}
}

func TestDetectHostEnvFrom(t *testing.T) {
	kali := DetectHostEnvFrom("linux", func() (string, error) {
		return "PRETTY_NAME=\"Kali GNU/Linux Rolling\"\nID=kali\nID_LIKE=debian\n", nil
	})
	if !kali.IsKali || kali.DistroID != "kali" || kali.PrettyName != "Kali GNU/Linux Rolling" {
		t.Fatalf("expected Kali host, got %+v", kali)
	}

	kaliLike := DetectHostEnvFrom("linux", func() (string, error) {
		return "ID=custom\nID_LIKE=\"debian kali\"\nPRETTY_NAME='Custom Kali'\n", nil
	})
	if !kaliLike.IsKali || kaliLike.PrettyName != "Custom Kali" {
		t.Fatalf("expected ID_LIKE kali to be detected, got %+v", kaliLike)
	}

	ubuntu := DetectHostEnvFrom("linux", func() (string, error) {
		return "PRETTY_NAME=\"Ubuntu 24.04.1 LTS\"\nID=ubuntu\nID_LIKE=debian\n", nil
	})
	if ubuntu.IsKali || ubuntu.DistroID != "ubuntu" || ubuntu.PrettyName != "Ubuntu 24.04.1 LTS" {
		t.Fatalf("expected non-Kali Ubuntu, got %+v", ubuntu)
	}

	win := DetectHostEnvFrom("windows", func() (string, error) { return "ID=kali\n", nil })
	if win.IsKali || win.PrettyName != "Windows" {
		t.Fatalf("windows must never count as Kali, got %+v", win)
	}

	mac := DetectHostEnvFrom("darwin", nil)
	if mac.IsKali || mac.PrettyName != "macOS" {
		t.Fatalf("unexpected macOS env: %+v", mac)
	}

	plainLinux := DetectHostEnvFrom("linux", func() (string, error) { return "", errors.New("missing") })
	if plainLinux.IsKali || plainLinux.PrettyName != "Linux" {
		t.Fatalf("unexpected fallback Linux env: %+v", plainLinux)
	}
}

func TestCheckPreparationOnKali(t *testing.T) {
	wsDir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(wsDir, "vpn"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wsDir, "vpn", "labs-us.ovpn"), []byte("remote x"), 0o600); err != nil {
		t.Fatal(err)
	}

	rep := CheckPreparationOpts(wsDir, "10.129.1.1", PrepOptions{
		Host: kaliHost,
		LookPath: func(name string) (string, error) {
			switch name {
			case "nmap":
				return "/usr/bin/nmap", nil
			case "openvpn":
				return "/usr/sbin/openvpn", nil
			default:
				return "", errors.New("not found")
			}
		},
		Interfaces: func() ([]net.Interface, error) {
			return []net.Interface{{Name: "eth0"}, {Name: "tun0"}}, nil
		},
		InterfaceAddrs: func(ifc net.Interface) ([]net.Addr, error) {
			if ifc.Name == "tun0" {
				ip, ipnet, _ := net.ParseCIDR("10.10.14.23/23")
				return []net.Addr{&net.IPNet{IP: ip, Mask: ipnet.Mask}}, nil
			}
			return nil, nil
		},
	})

	find := func(label, status string) bool {
		for _, it := range rep.Items {
			if it.Label == label && it.Status == status {
				return true
			}
		}
		return false
	}
	if !find("Entorno", PrepOK) {
		t.Fatalf("Entorno Kali missing: %+v", rep.Items)
	}
	if !find("IP objetivo", PrepOK) {
		t.Fatalf("IP objetivo missing: %+v", rep.Items)
	}
	if !find("Perfil .ovpn", PrepOK) {
		t.Fatalf("Perfil .ovpn missing: %+v", rep.Items)
	}
	if !find("Túnel VPN", PrepOK) {
		t.Fatalf("Túnel VPN missing: %+v", rep.Items)
	}
	tunIPFound := false
	for _, it := range rep.Items {
		if it.Label == "Túnel VPN" && strings.Contains(it.Detail, "activo · tun0 -> 10.10.14.23") {
			tunIPFound = true
		}
	}
	if !tunIPFound {
		t.Fatalf("expected tun0 -> 10.10.14.23 detail in Túnel VPN: %+v", rep.Items)
	}
	if !find("nmap", PrepOK) || !find("openvpn", PrepOK) {
		t.Fatalf("Kali tools unexpected: %+v", rep.Items)
	}
}

func TestCheckPreparationNonKaliInstructsUser(t *testing.T) {
	for _, host := range []HostEnv{
		{GOOS: "windows", PrettyName: "Windows", IsKali: false},
		{GOOS: "linux", DistroID: "ubuntu", PrettyName: "Ubuntu 24.04 LTS", IsKali: false},
	} {
		wsDir := t.TempDir()
		rep := CheckPreparationOpts(wsDir, "", PrepOptions{
			Host:       func() HostEnv { return host },
			LookPath:   func(string) (string, error) { return "/usr/bin/nmap", nil },
			Interfaces: func() ([]net.Interface, error) { return []net.Interface{{Name: "tun0"}}, nil },
		})
		if len(rep.Items) == 0 || rep.Items[0].Label != "Entorno" || rep.Items[0].Status != PrepWarn ||
			!strings.Contains(rep.Items[0].Detail, "Kali Linux") {
			t.Fatalf("expected Kali-only warning on %s, got %+v", host.PrettyName, rep.Items)
		}
		for _, it := range rep.Items {
			if it.Label == "nmap" || it.Label == "Túnel VPN" {
				t.Fatalf("tool/tunnel checks should be skipped outside Kali (%s): %+v", host.PrettyName, it)
			}
		}
	}
}

func TestTunnelAdapterNames(t *testing.T) {
	ifaces := []net.Interface{{Name: "Ethernet"}, {Name: "OpenVPN TAP-Windows6"}, {Name: "Wintun Userspace Tunnel"}}
	names := tunnelAdapterNames(ifaces)
	if len(names) != 2 || names[0] != "OpenVPN TAP-Windows6" || names[1] != "Wintun Userspace Tunnel" {
		t.Fatalf("tunnel adapters missed: %v", names)
	}
}
