package labs

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestShouldReuseTunnel(t *testing.T) {
	if !shouldReuseTunnel("", VPNProductStartingPoint) {
		t.Fatal("external tunnel should be reused")
	}
	if !shouldReuseTunnel(VPNProductStartingPoint, VPNProductStartingPoint) {
		t.Fatal("matching product tunnel should be reused")
	}
	if shouldReuseTunnel(VPNProductStartingPoint, VPNProductLabs) {
		t.Fatal("different HTB VPN product should rotate tunnel")
	}
}

func TestDetectOpenVPNFatalLog(t *testing.T) {
	if got := detectOpenVPNFatalLog("Initialization Sequence Completed\n"); got != "" {
		t.Fatalf("unexpected fatal error: %q", got)
	}
	if got := detectOpenVPNFatalLog("SENT CONTROL: AUTH_FAILED\n"); !strings.Contains(got, "AUTH_FAILED") {
		t.Fatalf("expected AUTH_FAILED detection, got %q", got)
	}
	if got := detectOpenVPNFatalLog("ERROR: Cannot open TUN/TAP dev /dev/net/tun\n"); !strings.Contains(got, "tun") {
		t.Fatalf("expected TUN/TAP detection, got %q", got)
	}
	if got := detectOpenVPNFatalLog("Exiting due to fatal error\n"); got == "" {
		t.Fatal("expected fatal error line")
	}
}

func TestEnsureBackgroundVPNRequiresKali(t *testing.T) {
	if DetectHostEnv().IsKali {
		t.Skip("running on Kali Linux")
	}
	_, err := EnsureBackgroundVPN(context.Background(), t.TempDir(), Machine{Name: "Meow", IsStartingPoint: true}, "tok", nil)
	if !errors.Is(err, ErrKaliRequired) {
		t.Fatalf("expected ErrKaliRequired outside Kali, got %v", err)
	}
}
