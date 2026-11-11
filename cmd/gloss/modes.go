package main

import (
	"fmt"
	"strings"

	"github.com/spf13/pflag"
)

// A mode is what one run of gloss view does. The options choose it, and every
// option says which modes take it (takes, below): given to another, it is an
// error rather than quietly dropped. checkModes enforces it for the options
// given, and checkTakes that every option has its line.
type mode uint

const (
	modeView    mode = 1 << iota // The terminal viewer.
	modeServe                    // The viewer or the request on a page: --serve, --pick-web, a detached pick.
	modePrint                    // --print
	modeExport                   // --output, --output-dir
	modeText                     // --text
	modeGrep                     // --grep
	modeInfo                     // --info
	modeApps                     // --apps
	modeResume                   // --resume
	modeStatus                   // --status
	modeCancel                   // --cancel
	modeRemote                   // --remote
	modeRemotes                  // --remotes

	// drawn are the modes that draw a document, and loaded those that read
	// one: what chooses its page, its look or its parts goes with them.
	drawn    = modeView | modeServe | modePrint | modeExport
	loaded   = drawn | modeText | modeGrep | modeInfo
	anyMode  = loaded | modeApps | modeResume | modeStatus | modeCancel | modeRemote | modeRemotes
	sessions = modeResume | modeStatus | modeCancel
	// written are the modes that write a result and exit, and shown those
	// that put a document before a person, in a terminal or on a page.
	written = modePrint | modeExport | modeText | modeGrep
	shown   = modeView | modeServe
)

// modeOf is the mode the options choose. run switches on it, so this is the
// one place that says which option wins where two could each choose;
// checkModes then refuses the loser.
func modeOf(o options) mode {
	switch {
	case o.Remotes:
		return modeRemotes
	case o.Remote != "":
		return modeRemote
	case o.Cancel != "":
		return modeCancel
	case o.Status != "":
		return modeStatus
	case o.Resume != "":
		return modeResume
	case o.Apps:
		return modeApps
	case o.Info:
		return modeInfo
	case o.Grep != nil:
		return modeGrep
	case o.Text:
		return modeText
	case o.Print:
		return modePrint
	case o.Output != "" || o.OutputDir != "":
		return modeExport
	case o.Serve:
		return modeServe
	}
	return modeView
}

// about is what is said of a mode when it is given an option it does not
// take; files says whether it takes file arguments.
var about = map[mode]struct {
	what  string
	files bool
}{
	modeView:    {"the terminal viewer does not take it", true},
	modeServe:   {"--serve draws on a page", true},
	modePrint:   {"--print writes one view and exits", true},
	modeExport:  {"an export draws nothing", true},
	modeText:    {"--text prints and exits", true},
	modeGrep:    {"--grep prints the matches and exits", true},
	modeInfo:    {"--info prints and exits", true},
	modeApps:    {"--apps lists applications", false},
	modeResume:  {"--resume only asks what a pick came to", false},
	modeStatus:  {"--status only asks how a pick stands", false},
	modeCancel:  {"--cancel only ends a session", false},
	modeRemote:  {"--remote only speaks to a running viewer", true},
	modeRemotes: {"--remotes only lists viewers", false},
}

// takes says, for every option, the modes it goes with. An option that
// chooses a mode goes with that mode, and with those it may be joined to.
var takes = map[string]mode{
	// Opening and viewing.
	"strict": loaded, "menu": modeView | modeServe, "preview": modeView | modeServe,
	"render": drawn, "theme": loaded, "lang": anyMode, "no-alt-screen": modeView,
	"print": modePrint, "print-width": modePrint, "print-height": modePrint,
	"qr": loaded, "type": loaded, "glob": loaded, "fetch": modeView | modeServe, "user-agent": loaded,
	// Documents, pages and tables.
	"page": loaded | modeRemote, "dpi": loaded, "markdown": loaded, "typeset": loaded, "font": loaded, "mono": loaded,
	"line-numbers": loaded, "chop-long-lines": loaded, "cols": loaded, "coln": loaded,
	// Meshes.
	"3d": loaded, "view": loaded, "camera": loaded, "projection": loaded, "up": loaded, "color": loaded, "parts": loaded, "partn": loaded,
	// Videos.
	"at": loaded, "frames": loaded, "video-sandbox": modeView,
	// Exporting images.
	"output": modeExport | modeText, "output-dir": modeExport | modeText, "max-edge": loaded, "vision-profile": modeExport,
	// Text and details.
	"text": modeText, "grep": modeGrep, "info": modeInfo, "apps": modeApps,
	"json": modeInfo | modeText | modeGrep | modeExport | modeApps | modeResume | modeRemote | modeRemotes | modeServe,
	// Handing files over.
	"accept": loaded, "pick": modeView | modeServe, "pick-web": modeServe, "listen": modeServe, "advertise-host": modeServe,
	"serve": modeServe, "no-open": modeServe, "prompt": modeView | modeServe, "prompt-loc": modeView | modeServe,
	"timeout": modeView | modeServe | modeResume, "resume": modeResume, "status": modeStatus, "cancel": modeCancel,
	// Steering a running viewer.
	"socket": modeView, "remote": modeRemote, "remotes": modeRemotes, "reload": modeRemote, "quit": modeRemote,
	// General.
	"help": anyMode, "version": anyMode,
}

// checkModes refuses an option given to a mode that does not take it, and
// files given to a mode that takes none.
func checkModes(f *pflag.FlagSet, o options) error {
	m := modeOf(o)
	var err error
	f.Visit(func(fl *pflag.Flag) {
		if err != nil || fl.Hidden || takes[fl.Name]&m != 0 {
			return
		}
		if m == modeView {
			err = fmt.Errorf("--%s goes with %s: %s", fl.Name, modeNames(takes[fl.Name]), about[m].what)
			return
		}
		err = fmt.Errorf("%s; it cannot be combined with --%s", about[m].what, fl.Name)
	})
	if err == nil && !about[m].files && (len(o.Files) > 0 || len(o.Globs) > 0) {
		err = fmt.Errorf("%s; it takes no files", about[m].what)
	}
	return err
}

// modeNames lists the options that choose the modes in m.
func modeNames(m mode) string {
	var names []string
	for _, n := range []struct {
		mode mode
		name string
	}{{modeServe, "--serve"}, {modePrint, "--print"}, {modeExport, "--output"}, {modeText, "--text"}, {modeGrep, "--grep"}, {modeInfo, "--info"}, {modeApps, "--apps"}, {modeResume, "--resume"}, {modeStatus, "--status"}, {modeCancel, "--cancel"}, {modeRemote, "--remote"}, {modeRemotes, "--remotes"}} {
		if m&n.mode != 0 {
			names = append(names, n.name)
		}
	}
	return strings.Join(names, ", ")
}

// checkTakes reports every visible option with no line in takes, and every
// line that names no option.
func checkTakes(f *pflag.FlagSet) error {
	var problems []string
	f.VisitAll(func(fl *pflag.Flag) {
		if _, ok := takes[fl.Name]; !ok && !fl.Hidden {
			problems = append(problems, fmt.Sprintf("--%s says no mode: add it to takes in modes.go", fl.Name))
		}
	})
	for name := range takes {
		if f.Lookup(name) == nil {
			problems = append(problems, fmt.Sprintf("takes lists --%s, which is not an option", name))
		}
	}
	if len(problems) > 0 {
		return fmt.Errorf("%s", strings.Join(problems, "\n"))
	}
	return nil
}
