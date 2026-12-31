// Package nfo reads the tags used to synchronize Silo custom tags.
package nfo

import (
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"unicode/utf8"
)

const maxSize = 4 << 20

// ReadTags returns the tags in a movie or series NFO. A missing, invalid,
// oversized or symlinked file is an error, not an empty list.
func ReadTags(path, mediaType string) ([]string, error) {
	if mediaType != "movie" && mediaType != "tvshow" {
		return nil, fmt.Errorf("unsupported NFO type %q", mediaType)
	}
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > maxSize {
		return nil, errors.New("NFO must be a regular file no larger than 4 MiB")
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	opened, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !opened.Mode().IsRegular() || !os.SameFile(info, opened) {
		return nil, errors.New("NFO changed while opening")
	}
	data, err := io.ReadAll(io.LimitReader(f, maxSize+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxSize {
		return nil, errors.New("NFO exceeds 4 MiB")
	}
	if !utf8.Valid(data) {
		return nil, errors.New("NFO is not valid UTF-8")
	}
	var doc struct {
		XMLName xml.Name
		Tags    []string `xml:"tag"`
	}
	decoder := xml.NewDecoder(strings.NewReader(string(data)))
	if err := decoder.Decode(&doc); err != nil {
		return nil, fmt.Errorf("parse NFO: %w", err)
	}
	if doc.XMLName.Space != "" || doc.XMLName.Local != mediaType {
		return nil, fmt.Errorf("expected <%s> root", mediaType)
	}
	for {
		token, err := decoder.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("parse NFO: %w", err)
		}
		if text, ok := token.(xml.CharData); !ok || strings.TrimSpace(string(text)) != "" {
			return nil, errors.New("unexpected content after NFO root")
		}
	}
	if len(doc.Tags) > 50 {
		return nil, errors.New("NFO contains more than 50 tags")
	}
	for _, tag := range doc.Tags {
		if len([]rune(strings.TrimSpace(tag))) > 64 {
			return nil, errors.New("NFO tag exceeds 64 characters")
		}
	}
	if doc.Tags == nil {
		doc.Tags = []string{}
	}
	return doc.Tags, nil
}
