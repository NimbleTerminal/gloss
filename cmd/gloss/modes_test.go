package main

import (
	"io"
	"strings"
	"testing"
)

// A mode that takes no other does not quietly drop one it was given.
func TestStandaloneModesRefuseOtherModes(t *testing.T) {
	const token = "0123456789abcdef0123456789abcdef"
	others := [][]string{{"--grep", "x"}, {"--qr", "hi"}, {"--menu"}, {"--preview"}, {"--fetch"}, {"--print"}, {"--socket", "s"}}
	for _, mode := range [][]string{{"--status", token}, {"--resume", token}, {"--cancel", token}, {"--apps"}} {
		for _, other := range others {
			args := append(append([]string{}, mode...), other...)
			if _, _, err := parse(args, io.Discard); err == nil {
				t.Errorf("gloss %s was accepted", strings.Join(args, " "))
			}
		}
		if _, _, err := parse(mode, io.Discard); err != nil {
			t.Errorf("gloss %s: %v", strings.Join(mode, " "), err)
		}
	}
}
