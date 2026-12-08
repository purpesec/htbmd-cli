package labs

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestFetchLabsProgressAndTokenProtection(t *testing.T) {
	const secret = "labs-secret-jwt-fixture"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.Header.Get("Authorization") != "Bearer "+secret {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch req.URL.Path {
		case "/user/info":
			_, _ = w.Write([]byte(`{"info":{"id":42,"name":"tonysec","isVip":true,"subscription_plan":"VIP+"}}`))
		case "/user/profile/basic/42":
			_, _ = w.Write([]byte(`{"profile":{"name":"tonysec","points":450,"ranking":1234,"rank":"Hacker","next_rank":"Pro Hacker","current_rank_progress":62.5,"respects":5,"user_owns":24,"system_owns":21,"team":{"name":"PurpSec"}}}`))
		case "/user/profile/progress/machines/os/42":
			_, _ = w.Write([]byte(`{"profile":{"operating_systems":[{"name":"Linux","owned_machines":16,"total_machines":40,"completion_percentage":40.0}]}}`))
		case "/user/profile/progress/challenges/42":
			_, _ = w.Write([]byte(`{"profile":{"challenge_categories":[{"name":"Web","owned_flags":6,"total_flags":20,"completion_percentage":30.0}]}}`))
		case "/user/profile/progress/prolab/42":
			w.WriteHeader(http.StatusNotFound)
		case "/user/profile/activity/42":
			_, _ = w.Write([]byte(`{"profile":{"activity":[{"date":"2026-12-07T10:00:00Z","type":"root","object_type":"machine","name":"CodePartTwo","points":20}]}}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	client, err := NewClient(secret)
	if err != nil {
		t.Fatal(err)
	}
	rep, err := FetchProgressWithBase(client, srv.URL)
	if err != nil {
		t.Fatalf("FetchProgressWithBase failed: %v", err)
	}
	if rep.Profile.Name != "tonysec" || rep.Profile.UserOwns != 24 || len(rep.MachinesOS) != 1 || len(rep.Warnings) == 0 {
		t.Fatalf("unexpected report: %+v", rep)
	}

	badClient, _ := NewClient("wrong-secret-token")
	if _, err := FetchProgressWithBase(badClient, srv.URL); err == nil || strings.Contains(err.Error(), "wrong-secret-token") {
		t.Fatalf("expected 401 without leaking token, got %v", err)
	}
}
