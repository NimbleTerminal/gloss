package main

import (
	"fmt"
	"strings"

	"github.com/spf13/pflag"
)

// A domain is a cluster of options that belong together. gloss has one default
// verb, view, with many options, and a few small verbs (see verbs.go); the
// domains are how the options are grouped for the reference (the man page and
// the website). Every option that is not hidden belongs to exactly one domain,
// and a domain of a verb has none; checkDomains enforces it.
type domain struct {
	ID       string   // The page it has: view -> view.md.
	Title    string   // What it is called.
	Summary  string   // Prose, in Markdown with `code` spans.
	Flags    []string // Long names, in the order they are listed.
	Examples []example
}

type example struct {
	Note string // A comment line above the command.
	Cmd  string
}

// usageLines and usageAbout are the first words of --help, and of the
// reference.
var usageLines = []string{"gloss [view] [options] [file | folder]...", "command | gloss [options] -", "gloss skill show", "gloss skill install [agent | rex] [folder]", "gloss help [command]"}

const usageAbout = "A visual pager for images, SVG, PDF, 3D meshes, Markdown, Word, Excel and CSV.\nWith no file, gloss opens empty: drop files on it, or press o to browse.\nA folder opens the file browser there.\nOptions may appear before or after filenames. Use -- to end options.\nA file named like a command (view, skill, help) is opened with the command spelled out: gloss view skill."

var domains = []domain{
	{
		ID: "view", Title: "Opening and viewing",
		Summary: "How gloss starts and what it draws with: the file menu and preview pane, terminal graphics, the screen it uses, which files it finds, and what it may fetch. gloss fetches only an http(s) address you name on the command line, or one you choose inside a document with --fetch; GLOSS_NO_FETCH in the environment forbids both.",
		Flags:   []string{"strict", "menu", "preview", "render", "theme", "lang", "no-alt-screen", "print", "print-width", "print-height", "qr", "type", "glob", "fetch", "user-agent"},
		Examples: []example{
			{"Print one view into captured shell output", "gloss --print --print-width 80 photo.png"},
			{"Hand a link to a phone: show it as a QR code on a web page", "gloss --serve --qr https://example.com/"},
			{"Look at some files, with a menu to choose among them", "gloss --menu photo.png report.pdf model.stl"},
			{"A menu with a preview pane", "gloss --preview *.png"},
			{"Every image under the current folder", "gloss --glob images"},
			{"A file whose name does not say what it is", "gloss --type markdown notes"},
		},
	},
	{
		ID: "documents", Title: "Documents, pages and tables",
		Summary: "Choosing the page of a PDF or the sheet of a workbook, how finely a PDF is drawn, typesetting text, and which columns of a table to show.",
		Flags:   []string{"page", "dpi", "markdown", "typeset", "font", "mono", "line-numbers", "chop-long-lines", "cols", "coln"},
		Examples: []example{
			{"The third page of a PDF", "gloss --page 3 report.pdf"},
			{"Sharper pages", "gloss --dpi 300 report.pdf"},
			{"Only some columns of a sheet, by header or by number", "gloss --cols name,total sales.xlsx\ngloss --coln 2,4-6 sales.csv"},
		},
	},
	{
		ID: "mesh", Title: "Meshes: STL, 3MF, OBJ and PLY",
		Summary: "How a model is drawn and posed: the renderer, the camera or a named view, the projection, its paint, and which parts of a 3MF are shown. These apply to exports as well as to the viewer.",
		Flags:   []string{"3d", "view", "camera", "projection", "up", "color", "parts", "partn"},
		Examples: []example{
			{"Start from the front, in perspective", "gloss --view front --projection perspective model.stl"},
			{"An OBJ exported Z-up, stood upright", "gloss --up z model.obj"},
			{"Paint the faces the file left plain", "gloss --color orange model.stl"},
			{"Two parts of a 3MF, by name or by number", "gloss --parts lid,base lantern.3mf\ngloss --partn 1,3 lantern.3mf"},
		},
	},
	{
		ID: "video", Title: "Videos",
		Summary: "Frames of a video for a model to look at, drawn by ffmpeg without playing it: at the times named, or a number spread through it, as one labelled sheet or a file each. With `--json` each frame comes with its time and the subtitle shown then. `--text` gives a video's subtitles, with their times: an SRT or WebVTT file named after it beside it, or its own text subtitles.",
		Flags:   []string{"at", "frames", "video-sandbox"},
		Examples: []example{
			{"The frame at 1:23, as a PNG", "gloss --at 1:23 --output frame.png clip.mp4"},
			{"Nine frames through a video, as one sheet", "gloss --frames 9 --output sheet.png clip.mp4"},
			{"Frames at three times, a file each, with their subtitles", "gloss --at 0:05,0:30,1:00 --output-dir frames --json clip.mp4"},
			{"The subtitles, with their times", "gloss --text clip.mp4"},
			{"Start playing at 1:23", "gloss --at 1:23 clip.mp4"},
		},
	},
	{
		ID: "export", Title: "Exporting images",
		Summary: "Writing PNGs without a terminal, sized for the vision models that will read them. Export never overwrites a file; it numbers the name instead. `--max-edge` is the stable way to size an image; `--vision-profile` is only an alias for one.",
		Flags:   []string{"output", "output-dir", "max-edge", "vision-profile"},
		Examples: []example{
			{"One page, as a PNG", "gloss --page 2 --output page2.png report.pdf"},
			{"Every page, into a folder", "gloss --page all --output-dir pages report.pdf"},
			{"A contact sheet of a model's views, to a pipe", "gloss --view front,top,iso --output - model.stl > sheet.png"},
		},
	},
	{
		ID: "extract", Title: "Text and details",
		Summary: "Reading a file without drawing it: its text, or what it says about itself, or where a PDF says something. All work without a terminal and write only the answer to standard output. With `--json`, a PDF page's text comes with `chars` and `images`, and `sparse` when it is a picture with next to no text, better exported with `--output`. `--grep` prints each match's page and a line around it, not the document.",
		Flags:   []string{"text", "grep", "info", "apps", "json"},
		Examples: []example{
			{"The text of a PDF page", "gloss --text --page 4 report.pdf"},
			{"The pages of a PDF that mention an invoice, and where", "gloss --grep '(?i)invoice' report.pdf"},
			{"What files say about themselves, as JSON", "gloss --info --json *.pdf model.stl"},
		},
	},
	{
		ID: "handoff", Title: "Handing files over, and showing them",
		Summary: "Asking the user for a file, or showing them one, when the caller has no terminal of its own: an agent, for instance. `--pick` prints the paths the user sends; `--serve` shows them a page. Without a terminal on standard input both detach, print one line of JSON, and exit at once. Show that page's address, then ask `--status` between turns; `--resume` collects a settled answer and waits only while the page is still open. `--status` changes nothing and still answers after `--resume`. `--cancel` ends the session, deleting its folder. All three take the resume token, not the one in the page's address.",
		Flags:   []string{"accept", "pick", "pick-web", "listen", "advertise-host", "serve", "no-open", "prompt", "prompt-loc", "timeout", "resume", "status", "cancel"},
		Examples: []example{
			{"Ask in the terminal", "gloss --pick --prompt \"Which report?\""},
			{"Ask in a browser, and print what is sent", "gloss --serve --pick"},
			{"Ask for uploads over a specific LAN address", "gloss --pick-web --listen 192.168.1.42:0 --timeout 10m"},
			{"Show the user a file", "gloss --serve report.pdf"},
			{"Collect the answer of a detached pick, waiting for it", "gloss --resume TOKEN"},
			{"Ask how a detached pick stands, at once, without disturbing it", "gloss --status TOKEN"},
			{"End a detached session, and delete what was dropped", "gloss --cancel TOKEN"},
		},
	},
	{
		ID: "remote", Title: "Steering a running viewer",
		Summary: "A viewer started with `--socket NAME` answers other programs on a Unix socket, `gloss-NAME.sock` in the temporary folder (or at the path given). `gloss --remotes` lists the viewers listening on such a name. `gloss --remote NAME FILE` opens the file in that viewer, whatever it is doing: help, a search, a picker or the file browser gets out of the way. With `--reload` the viewer loads its file again, with `--quit` it ends, and with nothing it prints the file it shows; `--json` gives the viewer's whole answer. The socket is the user's alone, and the viewer treats what arrives as paths to probe, as it does a drop. On Unix, `SIGUSR1` reloads too. An editor or terminal multiplexer keeps one gloss pane and points it at each file in turn.",
		Flags:   []string{"socket", "remote", "remotes", "reload", "quit"},
		Examples: []example{
			{"A viewer that takes requests, in one pane", "gloss --socket preview README.md"},
			{"Which of those viewers are listening?", "gloss --remotes"},
			{"Show another file in it, from another pane or a script", "gloss --remote preview notes.pdf --page 3"},
			{"Reload after a build rewrote the file", "gloss --remote preview --reload\npkill -USR1 gloss"},
			{"Which file is it showing? Then close it", "gloss --remote preview\ngloss --remote preview --quit"},
		},
	},
	{
		ID: "agents", Title: "Teaching agents: gloss skill",
		Summary: "`gloss skill` has no options of its own. gloss carries a skill that teaches an agent its headless surface, so it always matches the flags this binary has. `gloss skill` prints help; `gloss skill show` prints the skill; `gloss skill install`, or `gloss skill install agent`, writes it where the agents on this machine look, or into the skills folder named. `gloss skill install rex` writes the Lua that joins gloss to the Rex terminal multiplexer into Rex's config folder: the `gloss_companion` action (`cmd+shift+g`), a gloss split that follows the shell and editor beside it over `--socket`, and `gloss_push`; it adds `require(\"gloss\")` to `init.lua` once and has Rex reload.",
		Examples: []example{
			{"Install it for the agents found on this machine", "gloss skill install"},
			{"Or into the skills folder named", "gloss skill install agent ~/.claude/skills"},
			{"Print it, to place by hand", "gloss skill show"},
			{"Join gloss to Rex: a split that follows your shell and editor", "gloss skill install rex"},
		},
	},
	{
		ID: "general", Title: "General",
		Summary: "Help and version. `gloss help` is the usage, and `gloss help skill` that of a command.",
		Flags:   []string{"help", "version"},
	},
}

// exitStatus is what gloss exits with, for the reference.
var exitStatus = [][2]string{
	{"0", "Success; with `--pick`, the paths were printed; with `--status`, a state was reported (it is in the JSON); with `--cancel`, the session was ended."},
	{"1", "An error; in a batch, at least one input failed; with `--status`, `--resume`, or `--cancel`, no such session (the token is not one, or the session was cancelled)."},
	{"2", "`--pick` or `--resume`: nothing was chosen."},
	{"124", "`--pick` or `--resume`: the wait timed out."},
}

// checkDomains reports every visible option that no domain lists, every name
// a domain lists that is not an option, and any option listed twice.
func checkDomains(f *pflag.FlagSet) error {
	seen := map[string]string{}
	var problems []string
	for _, d := range domains {
		for _, name := range d.Flags {
			switch {
			case f.Lookup(name) == nil:
				problems = append(problems, fmt.Sprintf("domain %s lists --%s, which is not an option", d.ID, name))
			case seen[name] != "":
				problems = append(problems, fmt.Sprintf("--%s is in both %s and %s", name, seen[name], d.ID))
			}
			seen[name] = d.ID
		}
	}
	f.VisitAll(func(fl *pflag.Flag) {
		if !fl.Hidden && seen[fl.Name] == "" {
			problems = append(problems, fmt.Sprintf("--%s belongs to no domain: add it to one in domains.go", fl.Name))
		}
	})
	if len(problems) > 0 {
		return fmt.Errorf("%s", strings.Join(problems, "\n"))
	}
	return nil
}
