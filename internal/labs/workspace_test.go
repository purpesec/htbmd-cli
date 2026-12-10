package labs

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCreateWorkspaceDifferentiatesStartingPointVsLabsVPN(t *testing.T) {
	var requestedProducts []string
	var requestedOvpnIDs []string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/connections/servers":
			prod := r.URL.Query().Get("product")
			requestedProducts = append(requestedProducts, prod)
			w.Header().Set("Content-Type", "application/json")
			if prod == VPNProductStartingPoint {
				_, _ = w.Write([]byte(`{"status":true,"data":{"assigned":{"id":414,"friendly_name":"US StartingPoint 1"}}}`))
			} else {
				_, _ = w.Write([]byte(`{"status":true,"data":{"assigned":{"id":614,"friendly_name":"SG Machines 2"}}}`))
			}
		case strings.HasPrefix(r.URL.Path, "/access/ovpnfile/"):
			requestedOvpnIDs = append(requestedOvpnIDs, r.URL.Path)
			_, _ = w.Write([]byte("client\ndev tun\nproto udp\nremote edge.hackthebox.eu 1337\n"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	client, err := NewClient("tok-test")
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()

	// 1. Starting Point machine -> uses starting_point VPN & Tier-0 folder
	spRes, err := CreateMachineWorkspaceWithBase(client, srv.URL, root, Machine{
		ID: 394, Name: "Meow", OS: "Linux", Difficulty: "Very Easy", IsStartingPoint: true, Tier: "Tier 0", TierNum: 0,
	})
	if err != nil {
		t.Fatalf("Starting Point workspace failed: %v", err)
	}
	if spRes.VPNProduct != VPNProductStartingPoint || !strings.HasSuffix(spRes.VPNFile, "starting-point-us-startingpoint-1.ovpn") {
		t.Fatalf("unexpected Starting Point VPN: %+v", spRes)
	}
	if !strings.Contains(filepath.ToSlash(spRes.Dir), "/Starting-Point/Tier-0/Meow") {
		t.Fatalf("unexpected Starting Point dir: %s", spRes.Dir)
	}

	// 2. Regular Labs machine -> uses labs VPN & Machines folder
	regRes, err := CreateMachineWorkspaceWithBase(client, srv.URL, root, Machine{
		ID: 1024, Name: "Spindle", OS: "Linux", Difficulty: "Easy", IsStartingPoint: false,
	})
	if err != nil {
		t.Fatalf("Regular workspace failed: %v", err)
	}
	if regRes.VPNProduct != VPNProductLabs || !strings.HasSuffix(regRes.VPNFile, "labs-sg-machines-2.ovpn") {
		t.Fatalf("unexpected Labs VPN: %+v", regRes)
	}
	if !strings.Contains(filepath.ToSlash(regRes.Dir), "/Machines/Spindle") {
		t.Fatalf("unexpected Machines dir: %s", regRes.Dir)
	}

	// Verify writeup.md & subfolders created
	for _, sub := range []string{"nmap", "exploits", "loot", "vpn", "writeup.md"} {
		if _, err := os.Stat(filepath.Join(spRes.Dir, sub)); err != nil {
			t.Fatalf("missing %s in Starting Point workspace: %v", sub, err)
		}
	}
	if len(requestedProducts) != 2 || requestedProducts[0] != "starting_point" || requestedProducts[1] != "labs" {
		t.Fatalf("expected [starting_point labs], got %v", requestedProducts)
	}
	if len(requestedOvpnIDs) != 2 || requestedOvpnIDs[0] != "/access/ovpnfile/414/0" || requestedOvpnIDs[1] != "/access/ovpnfile/614/0" {
		t.Fatalf("unexpected ovpn IDs: %v", requestedOvpnIDs)
	}
}
