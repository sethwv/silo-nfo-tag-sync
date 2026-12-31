package nfo

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestReadTags(t *testing.T) {
	tests := []struct {
		name, text, kind string
		want             []string
		fail             bool
	}{
		{"series tags", `<tvshow><tag>2-seth</tag><tag>not-anime</tag></tvshow>`, "tvshow", []string{"2-seth", "not-anime"}, false},
		{"empty", `<movie><title>Film</title></movie>`, "movie", []string{}, false},
		{"wrong root", `<tvshow/>`, "movie", nil, true},
		{"bad xml", `<movie><tag>x</movie>`, "movie", nil, true},
		{"trailing root", `<movie/><movie/>`, "movie", nil, true},
		{"excessive tags", `<movie>` + strings.Repeat("<tag>x</tag>", 51) + `</movie>`, "movie", nil, true},
		{"long tag", `<movie><tag>` + strings.Repeat("x", 65) + `</tag></movie>`, "movie", nil, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "item.nfo")
			if err := os.WriteFile(path, []byte(tt.text), 0600); err != nil {
				t.Fatal(err)
			}
			got, err := ReadTags(path, tt.kind)
			if (err != nil) != tt.fail {
				t.Fatalf("ReadTags error = %v", err)
			}
			if !tt.fail && !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("got %#v, want %#v", got, tt.want)
			}
		})
	}
}

func TestReadTagsRejectsMissingAndSymlink(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "missing.nfo")
	if _, err := ReadTags(path, "movie"); err == nil {
		t.Fatal("missing file must not be treated as empty")
	}
	target := filepath.Join(dir, "target.nfo")
	if err := os.WriteFile(target, []byte("<movie/>"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, path); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadTags(path, "movie"); err == nil {
		t.Fatal("symlink must be rejected")
	}
}
