package document

import (
	"fmt"
	"io/fs"
	"path/filepath"
	"strings"
)

// AcceptFilter restricts a session to the named content kinds. An empty filter
// accepts every supported kind. It never trusts --type or a binary extension.
type AcceptFilter string

func ParseAccept(value string) (AcceptFilter, error) {
	if value == "" {
		return "", nil
	}
	for _, item := range strings.Split(value, ",") {
		if !acceptWord(strings.TrimSpace(item)) {
			return "", fmt.Errorf("--accept: unknown format %q; use gloss format names, or image/*", item)
		}
	}
	return AcceptFilter(value), nil
}

// Check identifies the bytes without a forced type or misleading extension.
// Text formats without a distinctive signature retain their filename hint.
// This checks format, not complete document validity; loaders still validate.
func (a AcceptFilter) Check(name string, data []byte) error {
	if a == "" {
		return nil
	}
	kind, err := Detect("", data, "")
	if err != nil {
		return fmt.Errorf("content does not match --accept %s: %w", a, err)
	}
	if kind == "text" {
		if hinted, e := Detect(name, data, ""); e == nil {
			if f := formatOf(hinted); f != nil && f.hinted {
				kind = hinted
			}
		}
	}
	// GeoJSON is JSON known by its name.
	if kind == "json" && strings.EqualFold(filepath.Ext(name), ".geojson") {
		kind = "geojson"
	}
	for _, item := range strings.Split(string(a), ",") {
		item = strings.TrimSpace(item)
		switch item {
		case "image", "images", "image/*":
			if isRaster(kind) || kind == "svg" {
				return nil
			}
		case "map", "maps":
			if f := formatOf(kind); f != nil && f.group == "Maps" {
				return nil
			}
		}
		if acceptKind(item) == kind {
			return nil
		}
	}
	return fmt.Errorf("received %s; required --accept %s", kind, a)
}

func (a AcceptFilter) CheckFile(files fs.FS, name string, strict ...bool) error {
	if a != "" && len(strict) > 0 && strict[0] {
		_, err := confinedProbe(files, name, "", a)
		return err
	}
	if a == "" {
		return nil
	}
	// A video or a PMTiles archive is known by its first bytes, and is never
	// read whole.
	if head, err := readHead(files, name, videoHeadBytes); err == nil && (sniffVideo(head) || sniffPMTiles(head)) {
		return a.Check(name, head)
	}
	data, err := readFileFrom(files, name)
	if err != nil {
		return err
	}
	return a.Check(name, data)
}
