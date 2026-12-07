package main

import (
	"io"
	"net/http"
	"reflect"
	"strings"
	"testing"
)

const catalogueFixture = `
<a href="/course/preview/intro-to-academy"><h3 class="module-name font-normal">Intro to Academy</h3><span class="badge difficulty">Easy</span><span class="badge category">General</span></a>
<a href="https://academy.hackthebox.com/course/preview/first-steps?ref=catalogue"><h3 class="module-name">First &amp; <em>Next</em> Steps</h3></a>
<a href="/course/preview/intro-to-academy"><h3 class="module-name">Duplicate</h3></a>
<a href="https://example.org/course/preview/not-htb"><h3 class="module-name">Not HTB</h3></a>
<a href="/course/preview/not-a-card">Unrelated link</a>`

type catalogueTransport func(*http.Request) (*http.Response, error)

func (transport catalogueTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	return transport(req)
}

func publicFixtureClient(t *testing.T, pages map[string]string) (*http.Client, *[]string) {
	t.Helper()
	var requested []string
	client := newCatalogueClient()
	client.Transport = catalogueTransport(func(req *http.Request) (*http.Response, error) {
		if !isAcademyURL(req.URL) || req.Header.Get("Cookie") != "" {
			t.Fatalf("unexpected public request: %s (cookie present: %v)", req.URL, req.Header.Get("Cookie") != "")
		}
		requested = append(requested, req.URL.String())
		body, ok := pages[req.URL.String()]
		if !ok {
			t.Fatalf("unexpected request for %s", req.URL)
		}
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	return client, &requested
}

func TestFindModules(t *testing.T) {
	client, _ := publicFixtureClient(t, map[string]string{catalogueURL: catalogueFixture})
	modules, err := fetchCatalogue(client)
	if err != nil {
		t.Fatal(err)
	}
	want := []catalogueModule{
		{Name: "First & Next Steps", Slug: "first-steps", PreviewURL: academyBase + previewPrefix + "first-steps"},
		{Name: "Intro to Academy", Slug: "intro-to-academy", PreviewURL: academyBase + previewPrefix + "intro-to-academy", Area: "General"},
	}
	if !reflect.DeepEqual(modules, want) {
		t.Fatalf("catalogue = %+v, want %+v", modules, want)
	}
	if found := findModules(modules, "AcAdeMy"); !reflect.DeepEqual(found, want[1:]) {
		t.Fatalf("search results = %+v, want %+v", found, want[1:])
	}
}

func TestCatalogueCosts(t *testing.T) {
	pages := map[string]string{
		cataloguePathsURL: `
		<span data-title="Total Reward">Reward: +200</span>
		<div class="rounded-lg border-1 border-gray-medium">
			<div><a href="/course/preview/intro-to-academy">Intro to Academy</a></div>
			<div><span data-title="Reward"><i></i>Reward: +0</span></div>
		</div>
		<div class="rounded-lg border-gray-medium">
			<div><a href="/course/preview/android-forensics">Android Forensics</a></div>
			<div><span data-title="Reward">Reward: +100</span></div>
		</div>
		<div class="rounded-lg border-gray-medium">
			<div><a href="/course/preview/conflicting">Conflicting</a></div>
			<span data-title="Reward">Reward: +20</span>
		</div>
		<div class="rounded-lg border-gray-medium">
			<div><a href="/course/preview/conflicting">Conflicting</a></div>
			<span data-title="Reward">Reward: +10</span>
		</div>
		<div class="rounded-lg border-gray-medium">
			<a href="/course/preview/unknown-reward">Unknown reward</a>
			<span data-title="Reward">Reward: +5</span>
		</div>
		<div class="rounded-lg border-gray-medium">
			<a href="/course/preview/reward-missing">Reward missing</a>
			<span data-title="Total Reward">Reward: +100</span>
		</div>`,
	}
	modules := []catalogueModule{
		{Slug: "intro-to-academy"},
		{Slug: "android-forensics"},
		{Slug: "conflicting"},
		{Slug: "unknown-reward"},
		{Slug: "reward-missing"},
		{Slug: "not-in-a-public-path"},
	}
	client, _ := publicFixtureClient(t, pages)
	if err := addCatalogueCosts(client, modules); err != nil {
		t.Fatal(err)
	}
	for i, want := range []int{0, 500} {
		if got := modules[i].CostCubes; got == nil || *got != want {
			t.Errorf("expected %d Cubes for %s, got %v", want, modules[i].Slug, got)
		}
	}
	for _, module := range modules[2:] {
		if module.CostCubes != nil {
			t.Errorf("unexpected price for %s: %d", module.Slug, *module.CostCubes)
		}
	}
}

func TestResolveModule(t *testing.T) {
	previewURL := academyBase + previewPrefix + "intro-to-academy"
	pages := map[string]string{
		catalogueURL: catalogueFixture,
		previewURL: `<a href="/module/details/99">Related Module</a>
			<a href="https://academy.hackthebox.com/module/details/15"><strong>Start Module</strong></a>`,
	}
	for _, tt := range []struct {
		input   string
		id      string
		section string
		calls   []string
	}{
		{"intro to academy", "15", "", []string{catalogueURL, previewURL}},
		{"intro-to-academy", "15", "", []string{catalogueURL, previewURL}},
		{previewURL + "?ref=catalogue", "15", "", []string{previewURL}},
		{academyBase + "/module/details/15", "15", "", nil},
		{academyBase + "/app/module/15", "15", "", nil},
		{academyBase + "/module/15/section/20", "15", "/section/20", nil},
		{academyBase + "/app/module/15/section/20/", "15", "/section/20", nil},
	} {
		t.Run(tt.input, func(t *testing.T) {
			client, requested := publicFixtureClient(t, pages)
			got, err := resolveModule(client, tt.input)
			if err != nil {
				t.Fatal(err)
			}
			want := moduleRef{tt.id, academyBase + "/app/module/" + tt.id + tt.section}
			if got != want || !reflect.DeepEqual(*requested, tt.calls) {
				t.Fatalf("got %+v via %v, want %+v via %v", got, *requested, want, tt.calls)
			}
		})
	}
}

func TestResolveModuleErrors(t *testing.T) {
	previewURL := academyBase + previewPrefix + "intro-to-academy"
	client, _ := publicFixtureClient(t, map[string]string{
		catalogueURL: catalogueFixture,
		previewURL:   `<a href="/module/details/15">Related Module</a>`,
	})
	for _, input := range []string{
		"https://example.org/module/15",
		academyBase + "/app/module/not-an-id",
		"no such module",
		previewURL,
	} {
		if _, err := resolveModule(client, input); err == nil {
			t.Errorf("expected an error for %q", input)
		}
	}
}
