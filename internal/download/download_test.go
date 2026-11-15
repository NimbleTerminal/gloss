package download

import (
	"bytes"
	"context"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"nimbleterminal.dev/gloss/internal/document"
)

func pngBytes(t *testing.T) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewRGBA(image.Rect(0, 0, 4, 4))); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestFetchSendsTheUserAgent(t *testing.T) {
	agent := make(chan string, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		agent <- r.UserAgent()
		w.Header().Set("Content-Type", "image/png")
		w.Write(pngBytes(t))
	}))
	defer server.Close()
	if _, err := Fetch(context.Background(), server.URL+"/photo.png", t.TempDir(), "probe/1.0", false); err != nil {
		t.Fatal(err)
	}
	if got := <-agent; got != "probe/1.0" {
		t.Fatalf("User-Agent = %q", got)
	}
}

func TestFetch(t *testing.T) {
	served := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/photos/holiday.png":
			w.Header().Set("Content-Type", "image/png")
			w.Write(pngBytes(t))
		case "/photo":
			w.Header().Set("Content-Type", "image/png")
			w.Write(pngBytes(t))
		case "/readme":
			w.Header().Set("Content-Type", "text/plain")
			w.Write([]byte("# Hello\n\nA readme.\n"))
		case "/moved":
			http.Redirect(w, r, "/photos/holiday.png", http.StatusFound)
		case "/away":
			http.Redirect(w, r, "file:///etc/passwd", http.StatusFound)
		case "/huge":
			w.Header().Set("Content-Type", "image/png")
			w.Write(pngBytes(t))
			w.Write(make([]byte, document.MaxFileBytes))
		case "/slow":
			time.Sleep(2 * time.Second)
		case "/blob":
			w.Header().Set("Content-Type", "application/octet-stream")
			w.Write([]byte("\x00\x01\x02 not a picture, nor anything else gloss shows"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer served.Close()
	dir := t.TempDir()
	fetch := func(url string) (string, error) {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		return Fetch(ctx, url, dir, "gloss/test", false)
	}
	path, err := fetch(served.URL + "/photos/holiday.png")
	if err != nil || filepath.Base(path) != "holiday.png" || filepath.Dir(path) != dir {
		t.Fatalf("path=%q err=%v", path, err)
	}
	if kind, err := document.Probe(path, "", false); err != nil || kind != "png" {
		t.Fatalf("what was fetched: %q %v", kind, err)
	}
	// A name is taken from the content where the address has none.
	if path, err := fetch(served.URL + "/photo"); err != nil || filepath.Base(path) != "photo.png" {
		t.Errorf("path=%q err=%v", path, err)
	}
	if path, err := fetch(served.URL + "/moved"); err != nil || filepath.Base(path) != "holiday-2.png" {
		t.Errorf("after a redirect: path=%q err=%v", path, err)
	}
	// Anything gloss shows may be fetched, not only pictures.
	if path, err := fetch(served.URL + "/readme"); err != nil || filepath.Ext(path) != ".md" {
		t.Errorf("readme: path=%q err=%v", path, err)
	}
	for name, url := range map[string]string{
		"not a picture":     served.URL + "/blob",
		"missing":           served.URL + "/gone",
		"too large":         served.URL + "/huge",
		"too slow":          served.URL + "/slow",
		"away from the web": served.URL + "/away",
		"a file":            "file:///etc/passwd",
		"mail":              "mailto:someone@example.com",
		"nothing":           "",
	} {
		if path, err := fetch(url); err == nil {
			t.Errorf("%s: fetched to %q", name, path)
		} else if strings.Contains(err.Error(), "\x1b") {
			t.Errorf("%s: %v", name, err)
		}
	}
	// What could not be used was not kept.
	left, _ := os.ReadDir(dir)
	var names []string
	for _, f := range left {
		names = append(names, f.Name())
	}
	if want := "holiday-2.png holiday.png photo.png readme.md"; strings.Join(names, " ") != want {
		t.Errorf("left %q, want %q", names, want)
	}
}

func TestFetchRequiredContentAndCleanup(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png") // Neither this nor the filename can bypass the filter.
		w.Write([]byte("<!doctype html><html>Sign in</html>"))
	}))
	defer server.Close()
	dir := t.TempDir()
	if _, err := Fetch(context.Background(), server.URL+"/photo.png", dir, "gloss/test", false, document.AcceptFilter("image/*")); err == nil || !strings.Contains(err.Error(), "received html") {
		t.Fatalf("error: %v", err)
	}
	files, err := os.ReadDir(dir)
	if err != nil || len(files) != 0 {
		t.Fatalf("rejected download left files: %v %v", files, err)
	}
}

func TestFetchDoesNotFollowHTTPSDownToHTTP(t *testing.T) {
	get := func(url string) *http.Request {
		r, err := http.NewRequest("GET", url, nil)
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	for _, c := range []struct {
		next string
		via  []string
		ok   bool
	}{
		{"https://b.example/x", []string{"https://a.example/"}, true},
		{"http://b.example/x", []string{"http://a.example/"}, true},
		{"https://b.example/x", []string{"http://a.example/"}, true},
		{"http://b.example/x", []string{"https://a.example/"}, false},
		{"http://c.example/x", []string{"https://a.example/", "http://b.example/"}, false},
		{"ftp://b.example/x", []string{"http://a.example/"}, false},
	} {
		var via []*http.Request
		for _, v := range c.via {
			via = append(via, get(v))
		}
		if err := fetchRedirect(get(c.next), via); (err == nil) != c.ok {
			t.Errorf("%v -> %s: err = %v, want ok = %v", c.via, c.next, err, c.ok)
		}
	}
	tooMany := make([]*http.Request, 10)
	for i := range tooMany {
		tooMany[i] = get("http://a.example/")
	}
	if err := fetchRedirect(get("http://a.example/"), tooMany); err == nil {
		t.Error("ten redirects were followed")
	}
}

// A download with no extension in its address takes one from its content
// type, whatever parameters follow it.
func TestFetchedNameTakesTheContentTypesExtension(t *testing.T) {
	for kind, want := range map[string]string{"image/png; charset=utf-8": "get.png", "text/csv": "get.csv", "application/octet-stream": "get", "": "get"} {
		if got := fetchedName(&url.URL{Path: "/get"}, kind); got != want {
			t.Errorf("a download of %q is named %q, want %q", kind, got, want)
		}
	}
	if got := fetchedName(&url.URL{Path: "/a/photo.jpg"}, "image/png"); got != "photo.jpg" {
		t.Errorf("a named download is renamed %q", got)
	}
	if got := fetchedName(&url.URL{}, ""); got != "download" {
		t.Errorf("an address with no name gives %q", got)
	}
}

// Strict mode looks at what arrived only in a confined worker. A format
// strict mode does not take is refused there, though it is fetched without:
// where there is no confinement at all, strict refuses it for that instead.
func TestStrictDownloadsAreNotIdentifiedInProcess(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/csv")
		w.Write([]byte("name,qty\nbolt,4\n"))
	}))
	defer server.Close()
	dir := t.TempDir()
	if path, err := Fetch(context.Background(), server.URL+"/parts.csv", dir, "gloss/test", true); err == nil {
		t.Fatalf("a strict download of a format strict mode does not take was kept at %q", path)
	}
	if left, _ := os.ReadDir(dir); len(left) != 0 {
		t.Fatalf("a refused download was kept: %v", left)
	}
	if _, err := Fetch(context.Background(), server.URL+"/parts.csv", dir, "gloss/test", false); err != nil {
		t.Fatalf("the same download, not strict: %v", err)
	}
}

func TestFetchReportsProgress(t *testing.T) {
	body := []byte(strings.Repeat("A readable line of text.\n", 4000))
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		w.Header().Set("Content-Length", strconv.Itoa(len(body)))
		w.Write(body)
	}))
	defer server.Close()
	var last, total int64 = -1, -2
	calls := 0
	progress := func(got, size int64) {
		if got < last {
			t.Errorf("progress went back from %d to %d", last, got)
		}
		last, total = got, size
		calls++
	}
	if _, err := FetchWithProgress(context.Background(), server.URL+"/notes.txt", t.TempDir(), "probe/1.0", false, progress); err != nil {
		t.Fatal(err)
	}
	if calls == 0 || last != int64(len(body)) || total != int64(len(body)) {
		t.Fatalf("progress ended at %d of %d after %d calls, want %d of %d", last, total, calls, len(body), len(body))
	}
}

func TestFetchProgressWithoutLength(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		w.(http.Flusher).Flush() // chunked: no Content-Length
		w.Write([]byte("hello\n"))
	}))
	defer server.Close()
	var total int64
	if _, err := FetchWithProgress(context.Background(), server.URL+"/notes.txt", t.TempDir(), "probe/1.0", false, func(_, size int64) { total = size }); err != nil {
		t.Fatal(err)
	}
	if total != -1 {
		t.Fatalf("total = %d, want -1 for an unknown length", total)
	}
}
