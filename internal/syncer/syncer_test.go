package syncer

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestSeriesSyncAndReadFailure(t *testing.T) {
	root := t.TempDir()
	show := filepath.Join(root, "show")
	season := filepath.Join(show, "Season 01")
	if err := os.MkdirAll(season, 0700); err != nil {
		t.Fatal(err)
	}
	nfoPath := filepath.Join(show, "tvshow.nfo")
	if err := os.WriteFile(nfoPath, []byte(`<tvshow><tag>2-seth</tag><tag>not-anime</tag></tvshow>`), 0600); err != nil {
		t.Fatal(err)
	}
	var writes [][]string
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer test" {
			t.Fatal("missing authorization")
		}
		switch {
		case r.URL.Path == "/api/v2/admin/catalog/items":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"items": []Item{{ID: "series-1", Type: "series"}, {ID: "episode-1", Type: "episode", SeriesID: "series-1", Versions: []Version{{FilePath: filepath.Join(season, "episode.mkv")}}}},
				"page":  map[string]any{"has_more": false},
			})
		case r.URL.Path == "/api/v2/catalog/items/series-1":
			_, _ = w.Write([]byte(`{"custom_tags":["old-tag"]}`))
		case r.URL.Path == "/api/v2/admin/items/series-1/metadata" && r.Method == http.MethodPatch:
			var body struct {
				Tags []string `json:"custom_tags"`
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Fatal(err)
			}
			writes = append(writes, body.Tags)
			_, _ = w.Write([]byte(`{}`))
		default:
			http.Error(w, "unexpected", http.StatusNotFound)
		}
	})
	server := httptest.NewServer(handler)
	defer server.Close()
	client := Client{BaseURL: server.URL, Token: "test"}
	if err := client.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(writes) != 0 {
		t.Fatal("dry run wrote tags")
	}
	client.Write = true
	if err := client.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(writes, [][]string{{"2-seth", "not-anime"}}) {
		t.Fatalf("writes = %#v", writes)
	}
	if err := os.WriteFile(nfoPath, []byte(`<tvshow><tag>broken`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := client.Run(context.Background()); err == nil {
		t.Fatal("invalid NFO should report an error")
	}
	if len(writes) != 1 {
		t.Fatalf("invalid NFO caused a write: %#v", writes)
	}
}

func TestCatalogRateLimitRetriesSamePage(t *testing.T) {
	var requests []string
	var waits []time.Duration
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cursor := r.URL.Query().Get("cursor")
		requests = append(requests, cursor)
		switch len(requests) {
		case 1:
			_, _ = w.Write([]byte(`{"items":[{"content_id":"one"}],"page":{"has_more":true,"next_cursor":"next"}}`))
		case 2:
			w.Header().Set("Retry-After", "3")
			w.WriteHeader(http.StatusTooManyRequests)
		default:
			_, _ = w.Write([]byte(`{"items":[{"content_id":"two"}],"page":{"has_more":false}}`))
		}
	}))
	defer server.Close()
	client := Client{BaseURL: server.URL, Token: "test", wait: func(_ context.Context, delay time.Duration) error {
		waits = append(waits, delay)
		return nil
	}}
	items, err := client.List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(requests, []string{"", "next", "next"}) {
		t.Fatalf("requests = %#v", requests)
	}
	if len(items) != 2 || items[0].ID != "one" || items[1].ID != "two" {
		t.Fatalf("items = %#v", items)
	}
	if !reflect.DeepEqual(waits, []time.Duration{requestInterval, requestInterval, 3 * time.Second, requestInterval}) {
		t.Fatalf("waits = %#v", waits)
	}
}

func TestRateLimitedWritesAreNotRetried(t *testing.T) {
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls++
		w.Header().Set("Retry-After", "1")
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	defer server.Close()
	client := Client{BaseURL: server.URL, Token: "test", wait: func(context.Context, time.Duration) error { return nil }}
	err := client.request(context.Background(), http.MethodPatch, "/api/v2/admin/items/id/metadata", map[string]any{"custom_tags": []string{}}, nil)
	if err == nil || calls != 1 {
		t.Fatalf("err = %v, calls = %d", err, calls)
	}
}

func TestRetryAfterAndCancellation(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	tests := []struct {
		header string
		want   time.Duration
		fail   bool
	}{
		{"", time.Second, false},
		{"0", requestInterval, false},
		{"4", 4 * time.Second, false},
		{now.Add(10 * time.Second).Format(http.TimeFormat), 10 * time.Second, false},
		{"121", 0, true},
		{"bad", 0, true},
	}
	for _, tt := range tests {
		got, err := retryDelay(tt.header, 0, now)
		if (err != nil) != tt.fail || got != tt.want {
			t.Errorf("retryDelay(%q) = %v, %v", tt.header, got, err)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := waitContext(ctx, time.Hour); err != context.Canceled {
		t.Fatalf("cancellation error = %v", err)
	}
}

func TestRepeated429DoesNotReturnPartialCatalog(t *testing.T) {
	count := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		count++
		if count == 1 {
			_, _ = w.Write([]byte(`{"items":[{"content_id":"one"}],"page":{"has_more":true,"next_cursor":"next"}}`))
			return
		}
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	defer server.Close()
	client := Client{BaseURL: server.URL, Token: "test", wait: func(context.Context, time.Duration) error { return nil }}
	items, err := client.List(context.Background())
	if err == nil || !strings.Contains(err.Error(), "429") || items != nil {
		t.Fatalf("items = %#v, err = %v", items, err)
	}
	if count != maxReadRetries+2 {
		t.Fatalf("requests = %d", count)
	}
}

func TestSeriesSidecarsMustAgree(t *testing.T) {
	root := t.TempDir()
	var versions []Version
	for _, name := range []string{"first", "second"} {
		dir := filepath.Join(root, name, "Season 01")
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(filepath.Dir(dir), "tvshow.nfo"), []byte("<tvshow><tag>"+name+"</tag></tvshow>"), 0600); err != nil {
			t.Fatal(err)
		}
		versions = append(versions, Version{FilePath: filepath.Join(dir, "e.mkv")})
	}
	writes := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v2/admin/catalog/items" {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"items": []Item{{ID: "e", Type: "episode", SeriesID: "s", Versions: versions}},
				"page":  map[string]any{"has_more": false},
			})
			return
		}
		writes++
		http.Error(w, "unexpected request", http.StatusInternalServerError)
	}))
	defer server.Close()
	if err := (&Client{BaseURL: server.URL, Token: "test", Write: true}).Run(context.Background()); err == nil {
		t.Fatal("conflicting NFOs must report an error")
	}
	if writes != 0 {
		t.Fatal("conflicting NFOs must not cause a write")
	}
}

func TestNormalize(t *testing.T) {
	got := normalize([]string{" Foo  BAR ", "foo bar", "NOT-Anime"})
	want := []string{"foo bar", "not-anime"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %#v, want %#v", got, want)
	}
}

func TestCatalogFailureDoesNotWrite(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "failed", http.StatusInternalServerError)
	}))
	defer server.Close()
	if err := (&Client{BaseURL: server.URL, Token: "test"}).Run(context.Background()); err == nil {
		t.Fatal("catalog failure must be reported")
	}
}
