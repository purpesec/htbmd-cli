package labs

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestFetchMachineTargetIPImmediate(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/machine/profile/Meow" {
			_, _ = w.Write([]byte(`{"info":{"id":394,"name":"Meow","ip":"10.129.12.34","playInfo":{"isSpawned":true,"isActive":true}}}`))
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()

	client, err := NewClient("tok")
	if err != nil {
		t.Fatal(err)
	}
	ip, err := EnsureMachineTargetIPWithBase(context.Background(), client, srv.URL, Machine{Name: "Meow"}, time.Millisecond, 50*time.Millisecond, nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if ip != "10.129.12.34" {
		t.Fatalf("got IP %q, want 10.129.12.34", ip)
	}
}

func TestEnsureMachineTargetIPAutoSpawnsAndPolls(t *testing.T) {
	var profileCalls atomic.Int32
	var spawnedID atomic.Int32

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/machine/profile/Meow":
			n := profileCalls.Add(1)
			if n < 3 {
				_, _ = w.Write([]byte(`{"info":{"id":394,"name":"Meow","ip":null,"playInfo":{"isSpawning":false}}}`))
			} else {
				_, _ = w.Write([]byte(`{"info":{"id":394,"name":"Meow","ip":"10.129.99.10","playInfo":{"isSpawned":true,"isActive":true}}}`))
			}
		case r.Method == http.MethodPost && r.URL.Path == "/vm/spawn":
			var body struct {
				MachineID int `json:"machine_id"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			spawnedID.Store(int32(body.MachineID))
			_, _ = w.Write([]byte(`{"success":1,"message":"Machine deployed."}`))
		case r.Method == http.MethodGet && r.URL.Path == "/machine/active":
			_, _ = w.Write([]byte(`{"info":null}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	client, err := NewClient("tok")
	if err != nil {
		t.Fatal(err)
	}
	ip, err := EnsureMachineTargetIPWithBase(context.Background(), client, srv.URL, Machine{Name: "Meow"}, 5*time.Millisecond, time.Second, nil)
	if err != nil {
		t.Fatalf("EnsureMachineTargetIPWithBase failed: %v", err)
	}
	if spawnedID.Load() != 394 {
		t.Fatalf("expected /vm/spawn machine_id=394, got %d", spawnedID.Load())
	}
	if ip != "10.129.99.10" {
		t.Fatalf("got IP %q, want 10.129.99.10", ip)
	}
}

func TestEnsureMachineTargetIPSpawnErrorMessage(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/machine/profile/Meow":
			_, _ = w.Write([]byte(`{"info":{"id":394,"name":"Meow","ip":null}}`))
		case "/machine/active":
			_, _ = w.Write([]byte(`{"info":null}`))
		case "/vm/spawn":
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"message":"You must stop your active machine before spawning another one."}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	client, err := NewClient("tok")
	if err != nil {
		t.Fatal(err)
	}
	_, err = EnsureMachineTargetIPWithBase(context.Background(), client, srv.URL, Machine{Name: "Meow"}, 5*time.Millisecond, 100*time.Millisecond, nil)
	if err == nil || !strings.Contains(err.Error(), "You must stop your active machine") {
		t.Fatalf("expected clean HTB spawn error message, got %v", err)
	}
}

func TestFetchMachineTargetIPIgnoresInactiveProfileIP(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/machine/active":
			// Account currently has Meow running on 10.129.169.17
			_, _ = w.Write([]byte(`{"info":{"id":394,"name":"Meow","ip":"10.129.169.17"}}`))
		case "/machine/profile/Fawn":
			// HTB echoes the active machine's IP on Fawn's profile even though Fawn is inactive!
			_, _ = w.Write([]byte(`{"info":{"id":393,"name":"Fawn","ip":"10.129.169.17","playInfo":{"isSpawned":null,"isActive":false}}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	client, err := NewClient("tok")
	if err != nil {
		t.Fatal(err)
	}
	ip, id, _, err := FetchMachineTargetIPWithBase(client, srv.URL, Machine{ID: 393, Name: "Fawn"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if id != 393 {
		t.Fatalf("expected resolved id=393, got %d", id)
	}
	if ip != "" {
		t.Fatalf("expected empty IP for inactive machine Fawn, got Meow's leaked IP %q", ip)
	}
}

func TestEnsureMachineTargetIPTerminatesOtherActiveAndSpawnsTarget(t *testing.T) {
	var terminatedID atomic.Int32
	var spawnedID atomic.Int32
	var fawnPolls atomic.Int32

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/machine/active":
			if terminatedID.Load() == 394 && spawnedID.Load() == 393 && fawnPolls.Load() >= 2 {
				_, _ = w.Write([]byte(`{"info":{"id":393,"name":"Fawn","ip":"10.129.200.44"}}`))
				return
			}
			if terminatedID.Load() == 394 {
				_, _ = w.Write([]byte(`{"info":null}`))
				return
			}
			_, _ = w.Write([]byte(`{"info":{"id":394,"name":"Meow","ip":"10.129.169.17"}}`))
		case r.Method == http.MethodGet && r.URL.Path == "/machine/profile/Fawn":
			n := fawnPolls.Add(1)
			if spawnedID.Load() == 393 && n >= 2 {
				_, _ = w.Write([]byte(`{"info":{"id":393,"name":"Fawn","ip":"10.129.200.44","playInfo":{"isSpawned":true,"isActive":true}}}`))
			} else {
				// Still echoes Meow's IP while Fawn is inactive!
				_, _ = w.Write([]byte(`{"info":{"id":393,"name":"Fawn","ip":"10.129.169.17","playInfo":{"isSpawned":null,"isActive":false}}}`))
			}
		case r.Method == http.MethodPost && r.URL.Path == "/vm/terminate":
			var body struct {
				MachineID int `json:"machine_id"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			terminatedID.Store(int32(body.MachineID))
			_, _ = w.Write([]byte(`{"message":"Machine terminated."}`))
		case r.Method == http.MethodPost && r.URL.Path == "/vm/spawn":
			var body struct {
				MachineID int `json:"machine_id"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			spawnedID.Store(int32(body.MachineID))
			_, _ = w.Write([]byte(`{"message":"Machine deployed."}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	client, err := NewClient("tok")
	if err != nil {
		t.Fatal(err)
	}
	ip, err := EnsureMachineTargetIPWithBase(context.Background(), client, srv.URL, Machine{ID: 393, Name: "Fawn"}, 5*time.Millisecond, time.Second, nil)
	if err != nil {
		t.Fatalf("EnsureMachineTargetIPWithBase failed: %v", err)
	}
	if terminatedID.Load() != 394 {
		t.Fatalf("expected Meow (394) to be terminated before spawning Fawn, got terminatedID=%d", terminatedID.Load())
	}
	if spawnedID.Load() != 393 {
		t.Fatalf("expected Fawn (393) to be spawned, got spawnedID=%d", spawnedID.Load())
	}
	if ip != "10.129.200.44" {
		t.Fatalf("expected Fawn's new IP 10.129.200.44, got %q", ip)
	}
}
