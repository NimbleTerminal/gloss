package main

import (
	"io"
	"strings"
	"testing"

	"github.com/spf13/pflag"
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

// An option a mode would only ignore is refused, whichever mode it is.
func TestModesRefuseOptionsTheyDoNotTake(t *testing.T) {
	for _, args := range [][]string{
		{"--remote", "preview", "--type", "pdf", "a.pdf"},
		{"--remotes", "--dpi", "72"},
		{"--info", "--fetch", "a.pdf"},
		{"--grep", "x", "--text", "a.pdf"},
		{"--info", "--print-width", "80", "a.pdf"},
		{"--text", "--socket", "s", "a.pdf"},
		{"--output", "a.png", "--socket", "s", "a.pdf"},
		{"--print", "--no-open", "a.pdf"},
		{"--status", "0123456789abcdef0123456789abcdef", "a.pdf"},
		{"--apps", "--glob", "images"},
	} {
		if _, _, err := parse(args, io.Discard); err == nil {
			t.Errorf("gloss %s was accepted", strings.Join(args, " "))
		}
	}
	_, _, err := parse([]string{"--info", "--menu", "a.pdf"}, io.Discard)
	if err == nil || !strings.Contains(err.Error(), "--info prints and exits; it cannot be combined with --menu") {
		t.Errorf("--info --menu: %v", err)
	}
}

// Every option says which modes take it.
func TestEveryOptionSaysItsModes(t *testing.T) {
	f := pflag.NewFlagSet("t", pflag.ContinueOnError)
	f.Bool("menu", false, "")
	f.Bool("stray", false, "a new option nobody placed")
	err := checkTakes(f)
	if err == nil || !strings.Contains(err.Error(), "--stray says no mode") || !strings.Contains(err.Error(), "takes lists --preview, which is not an option") {
		t.Fatalf("checkTakes: %v", err)
	}
	// gloss's own options pass: writing the reference checks them.
	if _, _, err := parse([]string{"--docs-man", t.TempDir()}, io.Discard); err != nil {
		t.Fatal(err)
	}
}

// The reference's own examples are commands gloss takes.
func TestExamplesAreTaken(t *testing.T) {
	t.Setenv(noFetchVariable, "")
	for _, d := range domains {
		for _, e := range d.Examples {
			for _, line := range strings.Split(e.Cmd, "\n") {
				line, _, _ = strings.Cut(line, " > ")
				args := words(line)
				if len(args) == 0 || args[0] != "gloss" || (len(args) > 1 && (args[1] == "skill" || args[1] == "help")) {
					continue
				}
				if _, _, err := parse(args[1:], io.Discard); err != nil {
					t.Errorf("%s: %v", line, err)
				}
			}
		}
	}
}

// words splits a command line as a shell would its plain and quoted words.
func words(line string) []string {
	var out []string
	var word strings.Builder
	quote, in := rune(0), false
	for _, r := range line {
		switch {
		case quote != 0 && r == quote:
			quote = 0
		case quote != 0:
			word.WriteRune(r)
		case r == '"' || r == '\'':
			quote, in = r, true
		case r == ' ':
			if in {
				out = append(out, word.String())
				word.Reset()
				in = false
			}
		default:
			word.WriteRune(r)
			in = true
		}
	}
	if in {
		out = append(out, word.String())
	}
	return out
}
