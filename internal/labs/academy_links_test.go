package labs

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestDefaultMachineStudyIntelStartingPoint(t *testing.T) {
	intel, ok := DefaultMachineStudyIntel(Machine{Name: "Meow", IsStartingPoint: true})
	if !ok || len(intel.Modules) == 0 || intel.Modules[0].ID != 19 {
		t.Fatalf("expected Starting Point Meow to link Nmap #19, got ok=%v %+v", ok, intel)
	}
	if intel.Source != "starting-point" || len(intel.Tags) == 0 {
		t.Fatalf("unexpected starting point intel: %+v", intel)
	}
}

func TestFetchMachineStudyIntelRetiredAndActive(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/machine/profile/Cap":
			_, _ = w.Write([]byte(`{"info":{"id":351,"name":"Cap","retired":true,"academy_modules":[{"id":19,"name":"Network Enumeration with Nmap"},{"id":51,"name":"Linux Privilege Escalation"}]}}`))
		case "/machine/tags/351":
			_, _ = w.Write([]byte(`{"info":[{"name":"Security Operations","category":"Area of Interest"},{"name":"IDOR","category":"Vulnerability"},{"name":"Clear Text Credentials","category":"Vulnerability"}]}`))
		case "/machine/profile/Spindle":
			_, _ = w.Write([]byte(`{"info":{"id":1024,"name":"Spindle","retired":false,"academy_modules":[]}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	client, err := NewClient("tok")
	if err != nil {
		t.Fatal(err)
	}

	capIntel, err := FetchMachineStudyIntelWithBase(client, srv.URL, Machine{ID: 351, Name: "Cap", Retired: true})
	if err != nil {
		t.Fatal(err)
	}
	if capIntel.Source != "htb-api" || len(capIntel.Modules) != 2 || capIntel.Modules[0].ID != 19 {
		t.Fatalf("unexpected Cap modules: %+v", capIntel)
	}
	if len(capIntel.Tags) < 2 || capIntel.Tags[0] != "IDOR" {
		t.Fatalf("expected Vulnerability tags prioritized first, got %+v", capIntel.Tags)
	}

	activeIntel, err := FetchMachineStudyIntelWithBase(client, srv.URL, Machine{ID: 1024, Name: "Spindle", Retired: false})
	if err != nil {
		t.Fatal(err)
	}
	if activeIntel.Source != "active-hidden" || len(activeIntel.Modules) != 0 {
		t.Fatalf("expected active-hidden for Spindle, got %+v", activeIntel)
	}
}
