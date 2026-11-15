package main

import (
	"fmt"
	"io"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"nimbleterminal.dev/gloss/internal/download"
)

// meterDelay is how long a download runs before it shows a progress line:
// a quick one shows nothing. Under about a second a wait does not break the
// reader's flow (Miller 1968; Card, Robertson and Mackinlay 1991), and a line
// that appears and clears sooner is only a flicker.
const meterDelay = time.Second

// meterTick is how often the progress line is drawn again.
const meterTick = 100 * time.Millisecond

// startMeter shows a download's progress on one line of w, a terminal width
// columns wide, once it has run for delay, until done is called; done clears
// the line, and may be called more than once. label is the address.
func startMeter(w io.Writer, width int, label string, delay time.Duration) (download.Progress, func()) {
	var got, total atomic.Int64
	total.Store(-1)
	stop := make(chan struct{})
	var wg sync.WaitGroup
	shown := false
	draw := func() {
		fmt.Fprint(w, "\r"+progressLine(label, got.Load(), total.Load(), width)+"\x1b[K")
		shown = true
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		wait := time.NewTimer(delay)
		defer wait.Stop()
		select {
		case <-stop:
			return
		case <-wait.C:
		}
		draw()
		tick := time.NewTicker(meterTick)
		defer tick.Stop()
		for {
			select {
			case <-stop:
				return
			case <-tick.C:
				draw()
			}
		}
	}()
	var once sync.Once
	done := func() {
		once.Do(func() {
			close(stop)
			wg.Wait()
			if shown {
				fmt.Fprint(w, "\r\x1b[K")
			}
		})
	}
	progress := func(received, size int64) {
		got.Store(received)
		total.Store(size)
	}
	return progress, done
}

// progressLine is one line of a download's progress, under width columns:
// the address, and a bar with the share and sizes when the server gave a
// size, else what has arrived so far.
func progressLine(address string, got, total int64, width int) string {
	label := strings.TrimPrefix(strings.TrimPrefix(redacted(address), "https://"), "http://")
	var tail string
	if total > 0 {
		share := min(got, total) * 100 / total
		cells := 20
		filled := int(share) * cells / 100
		tail = fmt.Sprintf("%s%s %3d%%  %s / %s", strings.Repeat("█", filled), strings.Repeat("░", cells-filled), share, sizeText(got), sizeText(total))
	} else {
		tail = sizeText(got)
	}
	room := width - 1 - utf8.RuneCountInString(tail) - 2
	if room < 8 {
		return clip(tail, width-1)
	}
	return clip(label, room) + "  " + tail
}

// clip shortens s to at most n runes, ending it with an ellipsis when cut.
func clip(s string, n int) string {
	if n < 1 {
		return ""
	}
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	r := []rune(s)
	return string(r[:n-1]) + "…"
}

// sizeText is a byte count in the largest binary unit it reaches.
func sizeText(n int64) string {
	for _, unit := range []struct {
		name string
		size int64
	}{{"GiB", 1 << 30}, {"MiB", 1 << 20}, {"KiB", 1 << 10}} {
		if n >= unit.size {
			return fmt.Sprintf("%.1f %s", float64(n)/float64(unit.size), unit.name)
		}
	}
	return fmt.Sprintf("%d B", n)
}
