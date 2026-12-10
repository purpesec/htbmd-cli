package labs

import (
	"context"
	"errors"
	"os/exec"
	"reflect"
	"testing"
)

func TestSearchQueries(t *testing.T) {
	cases := []struct {
		name string
		svc  ObservedService
		want []string
	}{
		{
			name: "specific service with version",
			svc:  ObservedService{Name: "redis", Version: "Redis key-value store 5.0.7"},
			want: []string{"redis 5.0", "redis"},
		},
		{
			name: "generic http uses product name",
			svc:  ObservedService{Name: "http", Version: "Apache httpd 2.4.41 ((Ubuntu))"},
			want: []string{"Apache httpd 2.4", "Apache httpd"},
		},
		{
			name: "generic ssh uses product name",
			svc:  ObservedService{Name: "ssh", Version: "OpenSSH 8.2p1 Ubuntu 4ubuntu0.5"},
			want: []string{"OpenSSH 8.2", "OpenSSH"},
		},
		{
			name: "specific service without version",
			svc:  ObservedService{Name: "redis"},
			want: []string{"redis"},
		},
		{
			name: "unidentified service has no query",
			svc:  ObservedService{Name: "tcpwrapped"},
			want: nil,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := searchQueries(tc.svc); !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("searchQueries(%+v) = %#v, want %#v", tc.svc, got, tc.want)
			}
		})
	}
}

func TestParseSearchSploitJSON(t *testing.T) {
	raw := []byte(`
warning: ignored preamble
{
  "SEARCH": "redis",
  "RESULTS_EXPLOIT": [
    {
      "Title": "Redis 4.x / 5.x - Unauthenticated Code Execution (Metasploit)",
      "EDB-ID": "47195",
      "Type": "remote",
      "Platform": "linux",
      "Port": "6379",
      "Verified": "1",
      "Codes": "CVE-2019-10192"
    },
    {"Title": "", "EDB-ID": "", "Type": "", "Platform": "", "Port": "", "Verified": "0"}
  ],
  "RESULTS_SHELLCODE": []
}`)
	hits, err := parseSearchSploitJSON(raw)
	if err != nil {
		t.Fatalf("parseSearchSploitJSON: %v", err)
	}
	if len(hits) != 1 {
		t.Fatalf("expected 1 hit, got %d (%+v)", len(hits), hits)
	}
	got := hits[0]
	if got.EDBID != "47195" || got.Port != "6379" || !got.Verified ||
		got.Type != "remote" || got.Platform != "linux" || got.Codes != "CVE-2019-10192" {
		t.Fatalf("unexpected hit: %+v", got)
	}
}

func TestRankExploitHitsPrefersPortAndVerified(t *testing.T) {
	hits := []ExploitHit{
		{EDBID: "1", Type: "local"},
		{EDBID: "2", Port: "6379", Type: "remote"},
		{EDBID: "3", Verified: true, Type: "remote"},
	}
	ranked := rankExploitHits(hits, 6379)
	got := []string{ranked[0].EDBID, ranked[1].EDBID, ranked[2].EDBID}
	want := []string{"2", "3", "1"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("ranking = %v, want %v", got, want)
	}
}

func TestSearchExploitsFallsBackAndCachesQueries(t *testing.T) {
	var calls []string
	run := func(ctx context.Context, bin string, args ...string) ([]byte, error) {
		query := args[len(args)-1]
		calls = append(calls, query)
		switch query {
		case "redis 5.0":
			return []byte(`{"RESULTS_EXPLOIT":[]}`), nil
		case "redis":
			return []byte(`{"RESULTS_EXPLOIT":[{"Title":"Redis - Replication Code Execution","EDB-ID":"48272","Type":"remote","Platform":"linux","Port":"6379","Verified":"1"}]}`), nil
		default:
			return nil, errors.New("unexpected query: " + query)
		}
	}
	lookPath := func(string) (string, error) { return "/usr/bin/searchsploit", nil }
	services := []ObservedService{
		{Port: 6379, Protocol: "tcp", Name: "redis", Version: "Redis key-value store 5.0.7"},
		{Port: 6380, Protocol: "tcp", Name: "redis", Version: "Redis key-value store 5.0.7"},
	}
	results, err := searchExploitsWith(context.Background(), services, lookPath, run)
	if err != nil {
		t.Fatalf("searchExploitsWith: %v", err)
	}
	if len(results) != 2 {
		t.Fatalf("expected 2 services, got %d", len(results))
	}
	if len(calls) != 2 {
		t.Fatalf("expected 2 searchsploit executions (specific + broad, then cached), got %v", calls)
	}
	if results[0].Query != "redis" || len(results[0].Hits) != 1 {
		t.Fatalf("unexpected first result: %+v", results[0])
	}
	if results[1].Query != "redis" || len(results[1].Hits) != 1 {
		t.Fatalf("second service should reuse cached hits: %+v", results[1])
	}
}

func TestSearchExploitsMissingBinary(t *testing.T) {
	lookPath := func(string) (string, error) { return "", exec.ErrNotFound }
	_, err := searchExploitsWith(context.Background(), []ObservedService{{Name: "redis"}}, lookPath,
		func(context.Context, string, ...string) ([]byte, error) {
			t.Fatal("runner should not be called when searchsploit is missing")
			return nil, nil
		})
	if !errors.Is(err, ErrSearchSploitMissing) {
		t.Fatalf("expected ErrSearchSploitMissing, got %v", err)
	}
}
