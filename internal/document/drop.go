package document

import (
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"unicode"

	svg "nimbleterminal.dev/ntsvg"
)

const maxDropBytes = 64 << 10
const maxDropFiles = 256

// ParseDrop extracts file paths from a bracketed paste. Terminals deliver a
// drop as pasted text: one path per line, or several shell-quoted on one line.
// Text that does not read as paths yields nothing.
func ParseDrop(text string) []string {
	if len(text) > maxDropBytes {
		return nil
	}
	var paths []string
	// Terminals commonly send a pasted newline as a carriage return.
	for _, line := range strings.FieldsFunc(text, func(r rune) bool { return r == '\n' || r == '\r' }) {
		line = strings.TrimSpace(line)
		if line == "" || strings.ContainsFunc(line, func(r rune) bool { return r != '\t' && (r < ' ' || r == 0x7f) }) {
			continue
		}
		// Some terminals paste names containing spaces without quoting them.
		if path, ok := dropPath(line); ok && regularFile(path) {
			paths = append(paths, path)
			continue
		}
		words, ok := shellWords(line)
		if !ok {
			continue
		}
		found := make([]string, 0, len(words))
		for _, word := range words {
			path, ok := dropPath(word)
			if !ok || (!pathLike(word) && !regularFile(path)) {
				found = nil
				break
			}
			found = append(found, path)
		}
		paths = append(paths, found...)
	}
	if len(paths) > maxDropFiles {
		return nil
	}
	return paths
}

func pathLike(s string) bool {
	for _, prefix := range []string{"/", "./", "../", "~/", "file://"} {
		if strings.HasPrefix(s, prefix) {
			return true
		}
	}
	return false
}

func regularFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}

// FileURL parses a local file:// URL into its filesystem path and optional
// 1-based starting line from a #L<n> or #L<n>-L<m> fragment. Remote hosts,
// credentials, queries, control characters and other fragments are refused.
func FileURL(address string) (path string, line int, ok bool) {
	if strings.IndexFunc(address, unicode.IsControl) >= 0 {
		return "", 0, false
	}
	u, err := url.Parse(address)
	if err != nil || !strings.EqualFold(u.Scheme, "file") || u.User != nil || u.RawQuery != "" ||
		(u.Host != "" && !strings.EqualFold(u.Host, "localhost")) || !strings.HasPrefix(u.Path, "/") || strings.ContainsRune(u.Path, 0) {
		return "", 0, false
	}
	if u.Fragment != "" {
		line, ok = parseLineFragment(u.Fragment)
		if !ok {
			return "", 0, false
		}
	}
	p := u.Path
	if filepath.Separator == '\\' && len(p) >= 3 && p[0] == '/' && p[2] == ':' {
		p = p[1:]
	}
	return filepath.FromSlash(p), line, true
}

func parseLineFragment(frag string) (int, bool) {
	if len(frag) < 2 || (frag[0] != 'L' && frag[0] != 'l') {
		return 0, false
	}
	start, end, ranged := strings.Cut(frag[1:], "-")
	n, err := strconv.Atoi(start)
	if err != nil || n < 1 {
		return 0, false
	}
	if ranged {
		if len(end) > 0 && (end[0] == 'L' || end[0] == 'l') {
			end = end[1:]
		}
		m, err := strconv.Atoi(end)
		if err != nil || m < n {
			return 0, false
		}
	}
	return n, true
}

func dropPath(s string) (string, bool) {
	if strings.HasPrefix(s, "file://") || strings.HasPrefix(strings.ToLower(s), "file://") {
		path, _, ok := FileURL(s)
		return path, ok
	}
	if strings.Contains(s, "://") {
		return "", false
	}
	if rest, ok := strings.CutPrefix(s, "~/"); ok {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", false
		}
		return filepath.Join(home, rest), true
	}
	return s, true
}

// shellWords splits a line as a POSIX shell would, without expansion.
func shellWords(line string) ([]string, bool) {
	var words []string
	var word strings.Builder
	var quote rune
	inWord, escaped := false, false
	for _, r := range line {
		switch {
		case escaped:
			if quote == '"' && !strings.ContainsRune("\"\\$`", r) {
				word.WriteRune('\\')
			}
			word.WriteRune(r)
			escaped = false
		case r == '\\' && quote != '\'':
			escaped, inWord = true, true
		case quote != 0:
			if r == quote {
				quote = 0
			} else {
				word.WriteRune(r)
			}
		case r == '\'' || r == '"':
			quote, inWord = r, true
		case r == ' ' || r == '\t':
			if inWord {
				words = append(words, word.String())
				word.Reset()
				inWord = false
			}
		default:
			word.WriteRune(r)
			inWord = true
		}
	}
	if escaped || quote != 0 {
		return nil, false
	}
	if inWord {
		words = append(words, word.String())
	}
	return words, true
}

// Skipped words a passed-over input the same way for arguments and drops.
func Skipped(path string, err error) string {
	return fmt.Sprintf("gloss: %s: %s (skipped)", svg.SanitizeForTerminal(path), SkipReason(err))
}

// SkipReason says briefly why an input cannot be shown.
func SkipReason(err error) string {
	reason := err.Error()
	var pathErr *fs.PathError
	if errors.As(err, &pathErr) {
		reason = pathErr.Err.Error() // The message already names the path.
	}
	if errors.Is(err, ErrUnsupported) && !errors.Is(err, ErrNotGrist) {
		reason = "unsupported format"
	}
	return reason
}

// ProbeFS is Probe for an embedded filesystem; nil probes the host.
func ProbeFS(files fs.FS, path, forced string, strict ...bool) (string, error) {
	if len(strict) > 0 && strict[0] {
		return confinedProbe(files, path, forced, "")
	}
	if files == nil {
		return Probe(path, forced)
	}
	data, err := readFileFrom(files, path)
	if err != nil {
		return "", err
	}
	return Detect(path, data, forced)
}

// DropURL recognizes one explicitly pasted web address, never prose or a list.
func DropURL(text string) string {
	if len(text) > maxDropBytes {
		return ""
	}
	text = strings.TrimSpace(text)
	if strings.ContainsAny(text, " \t\r\n") {
		return ""
	}
	u, err := url.Parse(text)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil {
		return ""
	}
	return text
}
