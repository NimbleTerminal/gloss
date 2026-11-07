package remote

import (
	"errors"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// viewerProbeLimit is how many named sockets one listing asks. The rest are
// counted and left alone, so a crowded temporary folder cannot turn a listing
// into a long run of connection attempts.
var viewerProbeLimit = 64

// Listed is one viewer answering on a named socket. --remotes prints Name,
// and --remotes --json prints these objects.
type Listed struct {
	Name  string `json:"name" doc:"The name to pass to --remote. A path given to --socket is not listed."`
	Path  string `json:"path" doc:"The socket file, gloss-NAME.sock in the temporary folder."`
	File  string `json:"file,omitempty" doc:"The file on screen, when the viewer has one."`
	Kind  string `json:"kind,omitempty" doc:"The kind of that file, as --info names it."`
	Page  int    `json:"page,omitempty" doc:"Its page or sheet, from 1."`
	Pages int    `json:"pages,omitempty" doc:"How many pages or sheets it has."`
	Files int    `json:"files,omitempty" doc:"How many files the viewer lists."`
	Error string `json:"error,omitempty" doc:"Why the viewer, though listening, could not say what it shows."`
}

// Viewers lists the viewers listening on a named socket in dir. A name is
// gloss-NAME.sock there, owner-only, and answering the status request. A
// stale file, a socket someone else owns, and anything that does not speak
// this protocol are left out. Listing removes nothing. more is how many
// matching sockets were past the probe limit and not asked. Names come back
// in order.
func Viewers(dir string) (list []Listed, more int, err error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, 0, err
	}
	var names []string
	for _, entry := range entries {
		name, ok := namedSocket(entry.Name())
		if !ok {
			continue
		}
		info, err := os.Lstat(filepath.Join(dir, entry.Name()))
		if err != nil || !privateSocket(info) {
			continue
		}
		names = append(names, name)
	}
	slices.Sort(names)
	if len(names) > viewerProbeLimit {
		more = len(names) - viewerProbeLimit
		names = names[:viewerProbeLimit]
	}
	for _, name := range names {
		item, ok := askViewer(filepath.Join(dir, "gloss-"+name+".sock"), name)
		if ok {
			list = append(list, item)
		}
	}
	return list, more, nil
}

// namedSocket is the --socket name of a gloss-NAME.sock file, when the file
// name is one.
func namedSocket(file string) (string, bool) {
	rest, ok := strings.CutPrefix(file, "gloss-")
	if !ok {
		return "", false
	}
	name, ok := strings.CutSuffix(rest, ".sock")
	if !ok || !validName.MatchString(name) {
		return "", false
	}
	return name, true
}

// privateSocket reports whether info is a socket this user alone can use.
func privateSocket(info os.FileInfo) bool {
	if info.Mode()&os.ModeSocket == 0 {
		return false
	}
	return ownedByUs(info)
}

// askViewer asks path what it is showing. A socket nothing accepts, or that
// answers something other than this protocol, is not a viewer.
func askViewer(path, name string) (Listed, bool) {
	resp, err := Send(path, Request{Action: "status"}, dialTimeout)
	item := Listed{Name: name, Path: path}
	if err != nil {
		var timeout net.Error
		if errors.As(err, &timeout) && timeout.Timeout() {
			item.Error = "the viewer did not answer"
			return item, true
		}
		return Listed{}, false
	}
	if !resp.OK && resp.Error == "" && resp.File == "" {
		return Listed{}, false
	}
	item.File, item.Kind = resp.File, resp.Kind
	item.Page, item.Pages, item.Files = resp.Page, resp.Pages, resp.Files
	if !resp.OK {
		item.Error = resp.Error
	}
	return item, true
}
