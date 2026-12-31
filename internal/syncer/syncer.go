package syncer

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"golang.org/x/text/cases"
	"golang.org/x/text/unicode/norm"

	"silo-nfo-tag-sync/internal/nfo"
)

type Version struct {
	FilePath string `json:"file_path"`
}

type Item struct {
	ID       string    `json:"content_id"`
	Type     string    `json:"type"`
	SeriesID string    `json:"series_id"`
	Versions []Version `json:"versions"`
}

type page struct {
	Items []Item `json:"items"`
	Page  struct {
		HasMore bool   `json:"has_more"`
		Next    string `json:"next_cursor"`
	} `json:"page"`
}

var seasonFolder = regexp.MustCompile(`(?i)^(season[ ._-]*[0-9]+|specials)$`)

func seriesDirs(dir string) []string {
	dirs := []string{dir}
	if seasonFolder.MatchString(filepath.Base(dir)) {
		dirs = append(dirs, filepath.Dir(dir))
	}
	return dirs
}

func singleMovieFile(dir, video string) bool {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return false
	}
	count := 0
	found := false
	for _, entry := range entries {
		switch strings.ToLower(filepath.Ext(entry.Name())) {
		case ".mkv", ".mp4", ".m4v", ".avi", ".mov", ".ts", ".m2ts", ".mpg", ".mpeg", ".wmv", ".webm", ".iso", ".strm":
			count++
			found = found || entry.Name() == filepath.Base(video)
		}
	}
	return count == 1 && found
}

// Client uses an administrator account key. The caller controls the URL.
type Client struct {
	BaseURL string
	Token   string
	Profile string
	HTTP    *http.Client
	Write   bool
}

func (c *Client) request(ctx context.Context, method, path string, body any, result any) error {
	u, err := url.Parse(c.BaseURL)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return errors.New("invalid Silo URL")
	}
	if strings.TrimSpace(c.Token) == "" {
		return errors.New("Silo API key is not configured")
	}
	var r io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		r = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(c.BaseURL, "/")+path, r)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+c.Token)
	if c.Profile != "" {
		req.Header.Set("X-Profile-Id", c.Profile)
	}
	req.Header.Set("Content-Type", "application/json")
	client := c.HTTP
	if client == nil {
		client = &http.Client{Timeout: 30 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("Silo request failed: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("Silo %s returned HTTP %d", method, resp.StatusCode)
	}
	if result != nil {
		if err := json.NewDecoder(io.LimitReader(resp.Body, 16<<20)).Decode(result); err != nil {
			return fmt.Errorf("decode Silo response: %w", err)
		}
	}
	return nil
}

// List reads the entire catalog before any writes. A failed page cannot be
// mistaken for an empty library.
func (c *Client) List(ctx context.Context) ([]Item, error) {
	var items []Item
	cursor := ""
	seen := map[string]bool{}
	for {
		q := url.Values{"limit": {"200"}, "include_file_paths": {"true"}}
		if cursor != "" {
			q.Set("cursor", cursor)
		}
		var p page
		if err := c.request(ctx, http.MethodGet, "/api/v2/admin/catalog/items?"+q.Encode(), nil, &p); err != nil {
			return nil, err
		}
		items = append(items, p.Items...)
		if !p.Page.HasMore {
			return items, nil
		}
		if p.Page.Next == "" || seen[p.Page.Next] {
			return nil, errors.New("invalid catalog continuation cursor")
		}
		seen[p.Page.Next] = true
		cursor = p.Page.Next
	}
}

// candidates builds sidecar candidates from present files only. A folder NFO
// is never used if files from another catalog item share that folder.
func candidates(items []Item) map[string]map[string]string {
	folders := map[string]map[string]bool{}
	addFolder := func(dir, id string) {
		if folders[dir] == nil {
			folders[dir] = map[string]bool{}
		}
		folders[dir][id] = true
	}
	for _, item := range items {
		owner := item.ID
		if item.Type == "episode" {
			owner = item.SeriesID
		}
		if owner == "" || (item.Type != "movie" && item.Type != "episode") {
			continue
		}
		for _, v := range item.Versions {
			if !filepath.IsAbs(v.FilePath) {
				continue
			}
			dir := filepath.Dir(filepath.Clean(v.FilePath))
			addFolder(dir, owner)
			if item.Type == "episode" && seasonFolder.MatchString(filepath.Base(dir)) {
				addFolder(filepath.Dir(dir), owner)
			}
		}
	}
	out := map[string]map[string]string{}
	add := func(id, path, kind string) {
		if out[id] == nil {
			out[id] = map[string]string{}
		}
		out[id][path] = kind
	}
	for _, item := range items {
		for _, v := range item.Versions {
			if !filepath.IsAbs(v.FilePath) {
				continue
			}
			dir := filepath.Dir(filepath.Clean(v.FilePath))
			switch item.Type {
			case "movie":
				path := strings.TrimSuffix(v.FilePath, filepath.Ext(v.FilePath)) + ".nfo"
				if _, err := os.Lstat(path); err == nil {
					add(item.ID, path, "movie")
				} else if !os.IsNotExist(err) {
					add(item.ID, path, "movie")
				} else if len(folders[dir]) == 1 && singleMovieFile(dir, v.FilePath) {
					add(item.ID, filepath.Join(dir, "movie.nfo"), "movie")
				} else {
					// Do not let another version's sidecar stand in for an
					// ambiguous or missing sidecar on this version.
					add(item.ID, path, "movie")
				}
			case "episode":
				if item.SeriesID == "" {
					continue
				}
				found := false
				dirs := seriesDirs(dir)
				for _, d := range dirs {
					if len(folders[d]) == 1 {
						path := filepath.Join(d, "tvshow.nfo")
						if _, err := os.Lstat(path); err == nil || !os.IsNotExist(err) {
							add(item.SeriesID, path, "tvshow")
							found = true
						}
					}
				}
				if !found {
					d := dirs[len(dirs)-1]
					if len(folders[d]) == 1 {
						add(item.SeriesID, filepath.Join(d, "tvshow.nfo"), "tvshow")
					}
				}
			}
		}
	}
	return out
}

// Run applies only unambiguous, readable sidecars. Multiple versions must
// agree before any tags on their shared title can be replaced.
func (c *Client) Run(ctx context.Context) error {
	items, err := c.List(ctx)
	if err != nil {
		return err
	}
	var failures []error
	for id, paths := range candidates(items) {
		var want []string
		first := true
		valid := true
		for path, kind := range paths {
			tags, err := nfo.ReadTags(path, kind)
			if err != nil {
				failures = append(failures, fmt.Errorf("%s: %w", id, err))
				valid = false
				continue
			}
			tags = normalize(tags)
			if !first && !equal(tags, want) {
				failures = append(failures, fmt.Errorf("%s: sidecar tags disagree", id))
				valid = false
			}
			first = false
			want = tags
		}
		if !valid || first {
			continue
		}
		var current struct {
			CustomTags *[]string `json:"custom_tags"`
		}
		if err := c.request(ctx, http.MethodGet, "/api/v2/catalog/items/"+url.PathEscape(id), nil, &current); err != nil {
			failures = append(failures, fmt.Errorf("%s: %w", id, err))
			continue
		}
		if current.CustomTags == nil {
			failures = append(failures, fmt.Errorf("%s: custom tags unavailable to API key", id))
			continue
		}
		if equal(want, normalize(*current.CustomTags)) {
			continue
		}
		if !c.Write {
			log.Printf("NFO tag sync dry run: %s would receive %q", id, want)
			continue
		}
		if err := c.request(ctx, http.MethodPatch, "/api/v2/admin/items/"+url.PathEscape(id)+"/metadata", map[string]any{"custom_tags": want}, nil); err != nil {
			failures = append(failures, fmt.Errorf("%s: %w", id, err))
		}
	}
	return errors.Join(failures...)
}

func normalize(tags []string) []string {
	out := make([]string, 0, len(tags))
	for _, tag := range tags {
		tag = norm.NFC.String(cases.Fold().String(strings.Join(strings.Fields(tag), " ")))
		if tag != "" {
			out = append(out, tag)
		}
	}
	sort.Strings(out)
	n := 0
	for _, tag := range out {
		if n == 0 || out[n-1] != tag {
			out[n] = tag
			n++
		}
	}
	return out[:n]
}

func equal(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
