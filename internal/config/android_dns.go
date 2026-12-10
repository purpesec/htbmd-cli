package config

import (
	"bufio"
	"context"
	"net"
	"os"
	"path/filepath"
	"strings"
	"time"
)

func init() {
	configureAndroidDNS()
}

// configureAndroidDNS ensures CGO_ENABLED=0 static linux/arm64 binaries resolve DNS
// cleanly on Android / Termux, where /etc/resolv.conf does not exist.
func configureAndroidDNS() {
	if os.Getenv("TERMUX_VERSION") == "" && os.Getenv("ANDROID_ROOT") == "" {
		return
	}
	if _, err := os.Stat("/etc/resolv.conf"); err == nil {
		return
	}

	var servers []string
	if prefix := strings.TrimSpace(os.Getenv("PREFIX")); prefix != "" {
		servers = readResolvConfNameservers(filepath.Join(prefix, "etc", "resolv.conf"))
	}
	if len(servers) == 0 {
		servers = []string{"1.1.1.1:53", "8.8.8.8:53"}
	}

	net.DefaultResolver = &net.Resolver{
		PreferGo: true,
		Dial: func(ctx context.Context, network, _ string) (net.Conn, error) {
			d := &net.Dialer{Timeout: 4 * time.Second}
			var lastErr error
			for _, addr := range servers {
				conn, err := d.DialContext(ctx, network, addr)
				if err == nil {
					return conn, nil
				}
				lastErr = err
			}
			return nil, lastErr
		},
	}
}

func readResolvConfNameservers(path string) []string {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	var out []string
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		fields := strings.Fields(sc.Text())
		if len(fields) >= 2 && fields[0] == "nameserver" {
			host := strings.TrimSpace(fields[1])
			if host != "" {
				if !strings.Contains(host, ":") {
					out = append(out, host+":53")
				} else {
					out = append(out, "["+host+"]:53")
				}
			}
		}
	}
	return out
}
