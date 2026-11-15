// Package download fetches a web address the user named into a file. It is
// the only place gloss reaches the network for a document, and it is kept
// out of the loaders' package so that those plainly cannot: a test there
// checks that nothing in internal/document imports net or net/http.
package download

import (
	"context"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
	"unicode"

	"nimbleterminal.dev/gloss/internal/document"
	"nimbleterminal.dev/gloss/internal/termsafe"
)

// Fetch downloads what a URL names into dir and returns its path. It takes
// only http and https, follows redirects only to the same, reads no more
// than a file may be, and keeps only what gloss can show. The request names
// agent as its User-Agent. Nothing is fetched unless the user asked: gloss
// does not reach the network on its own. With strict, what arrived is looked
// at only in a confined worker, as every other file is in strict mode.
func Fetch(ctx context.Context, address, dir, agent string, strict bool, filters ...document.AcceptFilter) (string, error) {
	return FetchWithProgress(ctx, address, dir, agent, strict, nil, filters...)
}

// Progress is told how a download is going: the bytes received so far, and
// the size the server gave, or -1 when it gave none. It is called on the
// downloading goroutine, after the response's headers and as data arrives.
type Progress func(received, total int64)

// FetchWithProgress is Fetch, telling progress, when not nil, how it goes.
func FetchWithProgress(ctx context.Context, address, dir, agent string, strict bool, progress Progress, filters ...document.AcceptFilter) (string, error) {
	u, err := url.Parse(strings.TrimSpace(address))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return "", fmt.Errorf("only http and https addresses are fetched")
	}
	client := &http.Client{CheckRedirect: fetchRedirect}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", agent)
	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("%s: %s", termsafe.Text(u.Host), sanitizeErr(err))
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("%s: HTTP %d", termsafe.Text(u.Host), resp.StatusCode)
	}
	name := fetchedName(resp.Request.URL, resp.Header.Get("Content-Type"))
	var body io.Reader = resp.Body
	if progress != nil {
		progress(0, resp.ContentLength)
		body = &counting{r: resp.Body, total: resp.ContentLength, progress: progress}
	}
	kept, size, err := document.WriteNewFrom(filepath.Join(dir, name), io.LimitReader(body, document.MaxFileBytes+1), 0o600)
	if err != nil {
		return "", fmt.Errorf("%s: %s", termsafe.Text(u.Host), sanitizeErr(err))
	}
	if size > document.MaxFileBytes {
		os.Remove(kept)
		return "", fmt.Errorf("%s: %w", termsafe.Text(name), document.ErrTooLarge)
	}
	if _, err := document.Probe(kept, "", strict); err != nil {
		os.Remove(kept)
		return "", fmt.Errorf("%s: %s", termsafe.Text(name), document.SkipReason(err))
	}
	for _, accept := range filters {
		if err := accept.CheckFile(nil, kept, strict); err != nil {
			os.Remove(kept)
			return "", err
		}
	}
	return kept, nil
}

// fetchRedirect decides whether a redirect is followed: only on the web, only
// ten times, and never from https to http, which would send in the clear what
// was asked for over a secure connection.
func fetchRedirect(r *http.Request, via []*http.Request) error {
	if r.URL.Scheme != "http" && r.URL.Scheme != "https" {
		return errors.New("redirected away from the web")
	}
	if len(via) >= 10 {
		return errors.New("too many redirects")
	}
	if r.URL.Scheme == "http" {
		for _, earlier := range via {
			if earlier.URL.Scheme == "https" {
				return errors.New("redirected from https to http")
			}
		}
	}
	return nil
}

func sanitizeErr(err error) string {
	// Network errors repeat the address, which came from a file.
	return termsafe.Text(err.Error())
}

// fetchedName names a download after the end of its address, with an
// extension from the content type where the address has none.
func fetchedName(u *url.URL, contentType string) string {
	name := path.Base(u.Path)
	name = strings.Map(func(r rune) rune {
		if r == '/' || r == '\\' || r == ':' || unicode.IsControl(r) {
			return '_'
		}
		return r
	}, name)
	if name == "" || name == "." || name == ".." {
		name = "download"
	}
	if filepath.Ext(name) == "" {
		kind, _, _ := mime.ParseMediaType(contentType)
		name += document.TypeExtension(kind)
	}
	return name
}

// counting is a response body that tells Progress what it has read.
type counting struct {
	r        io.Reader
	got      int64
	total    int64
	progress Progress
}

func (c *counting) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	if n > 0 {
		c.got += int64(n)
		c.progress(c.got, c.total)
	}
	return n, err
}
