package main

import (
	"bytes"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"
)

func TestProgressLine(t *testing.T) {
	for _, tc := range []struct {
		name        string
		got, total  int64
		width       int
		want, avoid []string
	}{
		{"known", 3 << 20, 8 << 20, 80, []string{"example.com/big.pdf", "37%", "3.0 MiB / 8.0 MiB", "█", "░"}, nil},
		{"unknown", 1536, -1, 80, []string{"example.com/big.pdf", "1.5 KiB"}, []string{"%", "█"}},
		{"done", 8 << 20, 8 << 20, 80, []string{"100%"}, []string{"░"}},
		{"narrow", 3 << 20, 8 << 20, 30, []string{"37%"}, nil},
	} {
		line := progressLine("https://example.com/big.pdf", tc.got, tc.total, tc.width)
		for _, w := range tc.want {
			if !strings.Contains(line, w) {
				t.Errorf("%s: %q lacks %q", tc.name, line, w)
			}
		}
		for _, a := range tc.avoid {
			if strings.Contains(line, a) {
				t.Errorf("%s: %q has %q", tc.name, line, a)
			}
		}
		if n := utf8.RuneCountInString(line); n >= tc.width {
			t.Errorf("%s: %q is %d wide, want under %d", tc.name, line, n, tc.width)
		}
	}
}

// syncBuffer is a bytes.Buffer the meter's ticker and the test can share.
type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

func TestMeterQuietWhenQuick(t *testing.T) {
	var out syncBuffer
	progress, done := startMeter(&out, 80, "https://example.com/a.png", time.Hour)
	progress(10, 10)
	done()
	if out.String() != "" {
		t.Fatalf("a quick download drew %q", out.String())
	}
}

func TestMeterDrawsWhenSlowAndClears(t *testing.T) {
	var out syncBuffer
	progress, done := startMeter(&out, 80, "https://example.com/a.png", 0)
	progress(512, 1024)
	deadline := time.Now().Add(2 * time.Second)
	for !strings.Contains(out.String(), "50%") && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	done()
	got := out.String()
	if !strings.Contains(got, "50%") || !strings.HasPrefix(got, "\r") {
		t.Fatalf("a slow download drew %q", got)
	}
	if !strings.HasSuffix(got, "\r\x1b[K") {
		t.Fatalf("the meter did not clear its line: %q", got)
	}
	done() // twice is harmless
}
