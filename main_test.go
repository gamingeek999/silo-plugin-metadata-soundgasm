package main

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	pluginv1 "github.com/Silo-Server/silo-plugin-sdk/pkg/pluginproto/silo/plugin/v1"
	"github.com/Silo-Server/silo-plugin-sdk/pkg/pluginsdk/manifest"

	"github.com/gamingeek999/silo-plugin-metadata-soundgasm/internal/soundgasm"
)

const head = `<html><head><title>soundgasm.net</title></head><body>`

func entry(slug, title, desc string, plays int) string {
	return fmt.Sprintf(`<div class="sound-details"><a href="https://soundgasm.net/u/Jane_Sample/%s">%s</a></br><span class="soundDescription">%s</span></br><span class="playCount">Play Count: %d</span></div>`, slug, title, desc, plays)
}

func testServer(t *testing.T) *server {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch strings.ToLower(r.URL.Path) {
		case "/u/jane_sample":
			fmt.Fprint(w, head+entry("Rain", "[F4A] Reading To You While It Rains [Cozy] [Rain sounds] [Script fill]", "Line one &amp; more\n[Whispers] [cozy]", 5)+
				entry("Train", "[F4A] A Quiet Evening On The Night Train Home Together [Cozy]", "", 50)+
				entry("Tea", "Tea [Cozy]", "", 7)+entry("Tea-2", "Tea Again [Cozy]", "", 1))
		case "/u/jane_sample/hidden":
			fmt.Fprint(w, head+`<div class="jp-title" aria-label="title">Hidden One [F4A]</div><div class="jp-description"> <p style="x">By link only</p></div>`)
		case "/u/slow":
			time.Sleep(300 * time.Millisecond)
			fmt.Fprint(w, head+entry("Rain", "Rain", "", 1))
		case "/u/down":
			w.WriteHeader(http.StatusBadGateway)
		case "/u/nobody":
			fmt.Fprint(w, head)
		default:
			if strings.Count(r.URL.Path, "/") == 3 {
				w.WriteHeader(http.StatusNotFound)
			} else {
				fmt.Fprint(w, head)
			}
		}
	}))
	t.Cleanup(srv.Close)
	return &server{api: soundgasm.New(srv.URL, 0)}
}

func TestSearch(t *testing.T) {
	s := testServer(t)
	for query, want := range map[string]string{
		"Jane_Sample":             "Jane_Sample",
		"Jane Sample":             "Jane_Sample",
		"jane sample Jane Sample": "Jane_Sample", // title, then author
		"Jane Sample - [F4A] Reading To You While It Rains [Cozy] [Rain sounds] [Script fill]": "Jane_Sample/Rain",
		"Jane_Sample - Reading To You While It Rains Jane_Sample":                              "Jane_Sample/Rain",
		"Jane Sample - [F4A] A Quiet Evening On The Night Train Ho....":                        "Jane_Sample/Train", // cut
		"Reading To You While It Rains [Cozy] Jane_Sample 1080p":                               "Jane_Sample/Rain",
		"Reading To You While It Rains [Cozy] Jane_Sample 1080p Jane_Sample":                   "Jane_Sample/Rain",
		"Jane_Sample - Tea":                          "Jane_Sample/Tea",
		"https://soundgasm.net/u/Jane_Sample/Hidden": "Jane_Sample/Hidden",
		"https://soundgasm.net/u/Jane_Sample":        "Jane_Sample",
		"Jane Sample - Reading To Me While It Snows": "", // similar only
		"nobody": "",
		"https://soundgasm.net/u/Jane_Sample/gone": "",
	} {
		r, err := s.Search(context.Background(), &pluginv1.SearchMetadataRequest{Query: query, ItemType: "audiobook"})
		if err != nil {
			t.Errorf("%s: %v", query, err)
			continue
		}
		got := ""
		for _, x := range r.Results {
			for _, a := range x.TitleAliases {
				if a.Title == query {
					got = x.ProviderId
				}
			}
		}
		if got != want {
			t.Errorf("%s: got %q, want %q", query, got, want)
		}
		if strings.Contains(query, "Snows") && len(r.Results) != 1 {
			t.Errorf("similar recordings should be offered: %v", r.Results)
		}
	}
	if _, err := s.Search(context.Background(), &pluginv1.SearchMetadataRequest{Query: "down", ItemType: "audiobook"}); err == nil {
		t.Error("an outage must be an error, not a missing performer")
	}
	if r, _ := s.Search(context.Background(), &pluginv1.SearchMetadataRequest{Query: "Jane_Sample", ItemType: "movie"}); len(r.Results) != 0 {
		t.Error("answered for a movie")
	}
}

func TestSlowPage(t *testing.T) {
	s := testServer(t)
	ask := func(wait time.Duration) (*pluginv1.SearchMetadataResponse, error) {
		ctx, cancel := context.WithTimeout(context.Background(), wait)
		defer cancel()
		return s.Search(ctx, &pluginv1.SearchMetadataRequest{Query: "slow", ItemType: "audiobook"})
	}
	if _, err := ask(20 * time.Millisecond); err == nil {
		t.Error("a page that is not here yet must be an error")
	}
	time.Sleep(600 * time.Millisecond)
	if r, err := ask(20 * time.Millisecond); err != nil || len(r.Results) != 1 {
		t.Errorf("the page should have finished loading: %v %v", r, err)
	}
}

func TestMetadata(t *testing.T) {
	s := testServer(t)
	get := func(ref string) *pluginv1.MetadataItem {
		r, err := s.GetMetadata(context.Background(), &pluginv1.GetMetadataRequest{ProviderId: ref, ItemType: "audiobook"})
		if err != nil {
			t.Fatal(err)
		}
		return r.Item
	}
	if i := get("Jane_Sample/Hidden"); i.Title != "Hidden One" || i.Overview != "By link only" {
		t.Errorf("%v", i)
	}
	if _, err := s.api.Profile(context.Background(), "Jane_Sample"); err != nil {
		t.Fatal(err)
	}
	i := get("Jane_Sample/Rain")
	if i.Title != "Reading To You While It Rains" || !strings.HasPrefix(i.Overview, "Line one & more\n") ||
		strings.Join(i.Genres, ",") != "F4A,Cozy,Rain sounds,Whispers" || len(i.People) != 2 || i.People[0].Name != "Jane_Sample" {
		t.Errorf("%v", i)
	}
	i = get("Jane_Sample")
	if i.Title != "Jane_Sample" || strings.Join(i.Genres, ",") != "Cozy,F4A" ||
		!strings.HasPrefix(i.Overview, "4 recordings on Soundgasm. Most played:\n• A Quiet Evening On The Night Train Home Together\n• Tea\n") {
		t.Errorf("%v", i)
	}
	if get("nobody") != nil || get("Jane_Sample/gone") != nil {
		t.Error("made up a book")
	}
}

func TestManifest(t *testing.T) {
	if _, err := manifest.LoadWithChecksum(manifestJSON, "0.1.0"); err != nil {
		t.Error(err)
	}
}
