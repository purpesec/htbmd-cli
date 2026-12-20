package academy

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestConcurrentSectionsPreserveReadingOrder(t *testing.T) {
	thirdServed := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v2/modules/1":
			fmt.Fprint(w, `{"data":{"id":1,"name":"Test","state":"unlocked"}}`)
		case "/api/v3/modules/1/sections":
			fmt.Fprint(w, `{"data":[{"sections":[{"id":30,"page":3},{"id":10,"page":1},{"id":20,"page":2}]}]}`)
		case "/api/v2/modules/1/sections/10":
			fmt.Fprint(w, `{"data":{"content":"first"}}`)
		case "/api/v2/modules/1/sections/20":
			select {
			case <-thirdServed:
			case <-time.After(3 * time.Second):
				t.Error("third section was never requested concurrently")
			}
			fmt.Fprint(w, `{"data":{"content":"second"}}`)
		case "/api/v2/modules/1/sections/30":
			fmt.Fprint(w, `{"data":{"content":"third"}}`)
			close(thirdServed)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	res, err := ExportModuleWithBase(srv.Client(), srv.URL, ModuleRef{ID: "1"}, ExportOptions{OutputRoot: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(res.OutputPath)
	if err != nil || !strings.HasSuffix(string(data), "first\n\n\nsecond\n\n\nthird\n\n\n") {
		t.Fatalf("incorrect section order: %s, %v", data, err)
	}
}

func TestUnlockRequiresConfirmedFreePrice(t *testing.T) {
	for _, tc := range []struct {
		price string
		want  int32
	}{
		{"", 0}, {"null", 0}, {`"unknown"`, 0}, {"-1", 0}, {"0.1", 0},
		{`"0%"`, 0}, {"false", 0}, {"500", 0}, {"0", 1}, {`"0"`, 1},
	} {
		for _, state := range []string{"locked", "in_progress"} {
			t.Run(state+"/"+tc.price, func(t *testing.T) {
				var attempts atomic.Int32
				price := ""
				if tc.price != "" {
					price = `,"cubes_to_unlock":` + tc.price
				}
				srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					switch r.URL.Path {
					case "/api/v2/modules/1":
						fmt.Fprintf(w, `{"data":{"id":1,"name":"Example","state":%q%s}}`, state, price)
					case "/api/v3/modules/1/sections":
						fmt.Fprint(w, `{"data":[{"sections":[{"id":2}]}]}`)
					case "/api/v2/modules/1/unlock":
						attempts.Add(1)
						w.WriteHeader(http.StatusForbidden)
					default:
						w.WriteHeader(http.StatusForbidden)
					}
				}))
				defer srv.Close()
				_, err := ExportModuleWithBase(srv.Client(), srv.URL, ModuleRef{ID: "1"}, ExportOptions{AutoUnlock: true, OutputRoot: t.TempDir()})
				if err == nil || attempts.Load() != tc.want {
					t.Fatalf("got %d unlock requests, want %d; err=%v", attempts.Load(), tc.want, err)
				}
			})
		}
	}
}

func TestExportIntegrityAndResume(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v2/modules/1":
			fmt.Fprint(w, `{"data":{"id":1,"name":"Example","state":"unlocked"}}`)
		case "/api/v3/modules/1/sections":
			fmt.Fprint(w, `{"data":[{"sections":[{"id":2}]}]}`)
		case "/api/v2/modules/1/sections/2":
			switch lang := r.URL.Query().Get("language"); lang {
			case "ja":
				fmt.Fprint(w, `{"data":{}}`)
			case "hi":
				fmt.Fprint(w, `{"data":{"content":" "}}`)
			default:
				fmt.Fprintf(w, `{"data":{"content":"%s ![img](http://%s/example.png)"}}`, lang, r.Host)
			}
		case "/example.png":
			w.Write([]byte("\x89PNG\r\n\x1a\nfixture"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	dir := t.TempDir()
	export := func(lang string) (ExportResult, error) {
		return ExportModuleWithBase(srv.Client(), srv.URL, ModuleRef{ID: "1"}, ExportOptions{
			Lang: lang, SkipExisting: true, LocalImages: true, EmbedImages: true, OutputRoot: dir,
		})
	}
	for _, lang := range []string{"ja", "hi"} {
		if _, err := export(lang); !errors.Is(err, ErrIncomplete) {
			t.Fatalf("expected incomplete export for missing or blank content, got %v", err)
		}
	}
	es, err := export("es")
	if err != nil {
		t.Fatal(err)
	}
	fr, err := export("fr")
	if err != nil || fr.SkippedExists || es.OutputPath == fr.OutputPath {
		t.Fatalf("expected independent language exports: %+v, %v", fr, err)
	}
	if next, err := export("fr"); err != nil || !next.SkippedExists {
		t.Fatalf("did not reuse complete export: %+v, %v", next, err)
	}
	if err := os.Remove(filepath.Join(dir, "images", "module-1-001.png")); err != nil {
		t.Fatal(err)
	}
	if next, err := export("es"); err != nil || next.SkippedExists {
		t.Fatalf("did not repair missing image: %+v, %v", next, err)
	}
}

func TestAutoUnlockFreeModuleAndSectionReferer(t *testing.T) {
	unlocked := false
	gotXSRF := ""
	gotSectionReferer := ""

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		switch {
		case req.Method == http.MethodGet && req.URL.Path == "/api/v2/csrf-cookie":
			http.SetCookie(w, &http.Cookie{Name: "XSRF-TOKEN", Value: "tok%3D123", Path: "/"})
			w.WriteHeader(http.StatusNoContent)
		case req.Method == http.MethodGet && req.URL.Path == "/api/v2/modules/17":
			state := "locked"
			if unlocked {
				state = "in_progress"
			}
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"data":{"id":17,"name":"Hacking WordPress","slug":"hacking-wordpress","state":"` + state + `","cubes_to_unlock":0,"category":{"title":"Offensive"},"current_section_id":40}}`))
		case req.Method == http.MethodPost && req.URL.Path == "/api/v2/modules/17/unlock":
			gotXSRF = req.Header.Get("X-XSRF-TOKEN")
			unlocked = true
			w.WriteHeader(http.StatusNoContent)
		case req.Method == http.MethodGet && req.URL.Path == "/api/v3/modules/17/sections":
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"data":[{"group":"Intro","sections":[{"id":40,"title":"Overview","page":"1"}]}]}`))
		case req.Method == http.MethodGet && req.URL.Path == "/api/v2/modules/17/sections/40":
			if !unlocked {
				w.WriteHeader(http.StatusForbidden)
				return
			}
			gotSectionReferer = req.Header.Get("Referer")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"data":{"content":"# Hacking WordPress\r\nHello"}}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	client, err := NewClient("htb_academy_session=fixture")
	if err != nil {
		t.Fatal(err)
	}
	tmpDir := t.TempDir()
	res, err := ExportModuleWithBase(client, srv.URL, ModuleRef{ID: "17", RefererURL: srv.URL + "/app/module/17"}, ExportOptions{
		Lang:           "es",
		AutoUnlock:     true,
		OutputRoot:     tmpDir,
		OrganizeByArea: true,
	})
	if err != nil {
		t.Fatalf("ExportModuleWithBase failed: %v", err)
	}
	if !res.AutoUnlocked || gotXSRF != "tok=123" {
		t.Fatalf("auto-unlock failed: unlocked=%v xsrf=%q", res.AutoUnlocked, gotXSRF)
	}
	if gotSectionReferer != srv.URL+"/app/module/17/section/40" {
		t.Fatalf("unexpected section referer: %q", gotSectionReferer)
	}
	expectedPath := filepath.Join(tmpDir, "Offensive", "hacking-wordpress", "Hacking WordPress.md")
	if res.OutputPath != expectedPath {
		t.Fatalf("OutputPath = %q, want %q", res.OutputPath, expectedPath)
	}
	raw, err := os.ReadFile(res.OutputPath)
	if err != nil || !strings.Contains(string(raw), "# Hacking WordPress") {
		t.Fatalf("exported markdown missing content: %v", err)
	}
}

func TestNeverAutoUnlockPaidModule(t *testing.T) {
	unlockCalled := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		switch req.URL.Path {
		case "/api/v2/modules/99":
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"data":{"id":99,"name":"Paid Module","state":"locked","cubes_to_unlock":500,"category":"Offensive"}}`))
		case "/api/v2/modules/99/unlock":
			unlockCalled = true
			w.WriteHeader(http.StatusOK)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	client, _ := NewClient("htb_academy_session=fixture")
	_, err := ExportModuleWithBase(client, srv.URL, ModuleRef{ID: "99"}, ExportOptions{AutoUnlock: true, OutputRoot: t.TempDir()})
	var paidErr *ErrModuleLockedPaid
	if !errors.As(err, &paidErr) || paidErr.Cubes != 500 || unlockCalled {
		t.Fatalf("expected ErrModuleLockedPaid(500) with unlockCalled=false, got err=%v called=%v", err, unlockCalled)
	}
}

func TestLetsDefendDetectionAndProgress(t *testing.T) {
	if !isLetsDefendListItem(apiModuleListItem{ID: 496, Name: "AWS S3 Basics", Type: "mini", IsMiniModule: false, Logo: "https://cdn/x.jpg"}) {
		t.Fatal("expected ID 496 to be LetsDefend")
	}
	if isLetsDefendListItem(apiModuleListItem{ID: 314, Name: "AD Hardening", Type: "mini", IsMiniModule: false, Logo: "https://cdn/x.jpg"}) {
		t.Fatal("did not expect ID 314 to be LetsDefend")
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		switch req.URL.Path {
		case "/api/v2/user":
			_, _ = w.Write([]byte(`{"data":{"id":1,"name":"socuni","cubes":201,"plan":{"name":"Silver Annual"},"experience":{"level":1,"level_title":"Beginner","total_experience_points":115,"level_experience_points":115,"experience_until_next_level":35}},"meta":{"total_exam_vouchers":2}}`))
		case "/api/v2/modules/statistics":
			_, _ = w.Write([]byte(`{"data":{"completion_statistics":{"by_category":[{"category":{"title":"Offensive"},"statistics":{"completion_percentage":10,"total_completed":1,"total_remaining":9}}]}}}`))
		case "/api/v2/paths":
			_, _ = w.Write([]byte(`{"data":[{"id":419,"slug":"cjca","title":"Junior Cybersecurity Analyst","type":"job_role","certification_acronym":"CJCA","enrolled":true,"progress":10.5,"modules_count":20,"module_ids":[19,352]}],"meta":{"current_page":1,"last_page":1}}`))
		case "/api/v2/modules":
			_, _ = w.Write([]byte(`{"data":[{"id":19,"name":"Nmap","slug":"nmap","type":"regular","logo":"https://cdn/19.png","category":{"title":"Offensive"},"difficulty":{"title":"Easy"},"state":"in_progress","cubes_to_unlock":0,"progress":25,"completed_sections_count":3,"sections_count":12}],"meta":{"current_page":1,"last_page":1}}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	client, _ := NewClient("htb_academy_session=fixture")
	rep, err := FetchProgressWithBase(client, srv.URL)
	if err != nil || rep.User.Name != "socuni" || rep.InProgressCount != 1 || len(rep.Paths) != 1 {
		t.Fatalf("unexpected progress report: %+v, err=%v", rep, err)
	}
	if p, err := ResolvePath(rep.Paths, "cjca"); err != nil || p.ID != 419 {
		t.Fatalf("ResolvePath(cjca) failed: %+v, %v", p, err)
	}
}
