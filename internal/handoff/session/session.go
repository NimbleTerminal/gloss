// Package session is the detached handoff's record: the state file a server
// run apart leaves for --status, --resume and --cancel, the objects those
// print, and the exit codes they share with a pick. It knows nothing of the
// page or the viewer, and imports only the standard library.
package session

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// A pick asked for with no terminal to answer it must not hold its caller.
// gloss then starts the server as a process of its own, prints where it
// is, and leaves. The answer is kept in a small state file, read back by
// `gloss --resume TOKEN`, so nothing needs the first process to stay alive.
//
// Two secrets come of a start. The page's address carries the server's own
// token, which lets a browser in and nothing more. The resume token names the
// state file, and is what --resume, --status, and --cancel take: the address
// does not lead to it.

// protocolVersion is put on every object a harness reads of a session, so
// that one can tell the shape it is reading. It changes only when a field
// changes meaning or goes; new fields do not change it.
const protocolVersion = 1

// keepSettled is how long, past its deadline, a session's state is kept for
// --status and --resume when nobody cancels it. A later start removes it.
const keepSettled = 24 * time.Hour

// DefaultTimeout bounds a server nobody is waiting on.
const DefaultTimeout = 10 * time.Minute

// startGrace is how long the server has to come up, and to be seen to.
var startGrace = 15 * time.Second // A variable so that tests can shorten it.

// executable finds the program to start as the server; tests stand in another.
var executable = os.Executable

var tokenPattern = regexp.MustCompile(`^[0-9a-f]{32}$`)

// How a session stands, as its state file and the page's own record say it.
const (
	StatusWaiting  = "waiting"
	StatusPicked   = "picked"
	StatusDeclined = "declined"
	StatusTimeout  = "timeout"
	StatusClosed   = "closed" // A page that only showed something was closed.
	StatusError    = "error"
)

// ErrCancelled and ErrTimeout are how a pick ends without an answer.
var (
	ErrCancelled = errors.New("nothing was chosen")
	ErrTimeout   = errors.New("timed out waiting for the viewer")
)

// ExitCode is gloss's exit status for err: 2 for nothing chosen, 124 for a
// timeout, 1 for any other error.
func ExitCode(err error) int {
	switch {
	case err == nil:
		return 0
	case errors.Is(err, ErrCancelled):
		return 2
	case errors.Is(err, ErrTimeout):
		return 124
	}
	return 1
}

// NewToken makes a secret of 128 random bits, in the form ValidToken takes.
func NewToken() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

// ValidToken says whether s has the form of a session token, as --resume,
// --status and --cancel name one.
func ValidToken(s string) bool { return tokenPattern.MatchString(s) }

// Config is what a detached start and its --resume take from the command line.
type Config struct {
	Timeout time.Duration // How long a pick waits, or --resume waits for it; zero for the defaults.
	Pick    bool          // The session asks for files, and does not only show them.
	JSON    bool          // --resume answers as JSON rather than as lines of paths.

	// Arguments readies a detached start's file arguments inside its private
	// folder before the server runs apart: stdin is saved there and addresses
	// downloaded, so the server needs neither.
	Arguments func(ctx context.Context, args []string, dir string, stdin io.Reader) ([]string, error)
}

// Folder is the private folder of the session token names, where its drops land.
func Folder(token string) string {
	dir, _ := detachedPaths(token)
	return dir
}

// SaveLease records until when a show-only session's idle window now runs.
// The lease lives inside the session's folder, so a renewal cannot recreate
// the state that --cancel removed.
func SaveLease(token string, deadline time.Time) {
	_ = writeState(filepath.Join(Folder(token), "viewer-lease.json"), state{Deadline: deadline})
}

// state is what the server says of itself, and finally of the answer.
type state struct {
	Status             string    `json:"status"`
	URL                string    `json:"url,omitempty"`
	Dir                string    `json:"dir"`
	PID                int       `json:"pid,omitempty"`
	Deadline           time.Time `json:"deadline,omitempty"` // After this a waiting server is taken as timed out.
	Paths              []string  `json:"paths,omitempty"`
	Message            string    `json:"message,omitempty"`
	Error              string    `json:"error,omitempty"`
	IdleTimeoutSeconds int       `json:"idle_timeout_seconds,omitempty"`
}

// Started is the one object a detached start prints on stdout.
type Started struct {
	Protocol           int    `json:"protocol" const:"1" doc:"Version of this object's shape."`
	Status             string `json:"status" enum:"waiting" doc:"Always waiting: the session started, nobody has answered yet."`
	URL                string `json:"url" doc:"The page for the human: localhost by default, or the advertised host and actual port with --pick-web --listen/--advertise-host. Reachability depends on the network. Its token lets a browser in, and nothing else; treat it as a secret."`
	Dir                string `json:"dir" doc:"The private folder (mode 0700) where dropped files land."`
	TimeoutSeconds     int    `json:"timeout_seconds" doc:"Hard session lifetime in seconds; zero when there is only an idle timeout."`
	IdleTimeoutSeconds int    `json:"idle_timeout_seconds,omitempty" doc:"Viewing inactivity limit; real browser input renews it. Absent for fixed-deadline pick sessions."`
	ResumeToken        string `json:"resume_token" doc:"The secret that --resume, --status, and --cancel take; not the token in url."`
	Resume             string `json:"resume" doc:"The command that collects the answer."`
	Pick               bool   `json:"pick" doc:"Whether the session asks for files (--pick) or only shows them."`
}

// The folder for drops, and the file for state, are named by a hash of the
// token, so that listing the temporary directory does not give it away.
func detachedPaths(token string) (dir, file string) {
	sum := sha256.Sum256([]byte(token))
	base := filepath.Join(os.TempDir(), "gloss-pick-"+hex.EncodeToString(sum[:8]))
	return base, base + ".json"
}

func writeState(file string, st state) error {
	data, err := json.Marshal(st)
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(file), ".gloss-state-*")
	if err != nil {
		return err
	}
	_, writeErr := tmp.Write(data)
	if err := errors.Join(writeErr, tmp.Close()); err != nil {
		os.Remove(tmp.Name())
		return err
	}
	if err := os.Chmod(tmp.Name(), 0600); err != nil {
		os.Remove(tmp.Name())
		return err
	}
	return os.Rename(tmp.Name(), file) // Atomic: a reader sees all of it or the last.
}

func readState(file string) (state, error) {
	var st state
	data, err := os.ReadFile(file)
	if err != nil {
		return st, err
	}
	return st, json.Unmarshal(data, &st)
}

// Detach starts the server in a process of its own and prints, as one JSON
// object, where to find it and how to ask what came of it. args are those
// gloss was given; "-" in them is replaced by standard input, kept in the
// private folder, since the server will have none.
func Detach(args []string, opts Config, stdout, stderr io.Writer) error {
	pruneSessions(time.Now())
	token, err := NewToken()
	if err != nil {
		return err
	}
	dir, file := detachedPaths(token)
	if err := os.Mkdir(dir, 0700); err != nil {
		return err
	}
	failed := true
	defer func() {
		if failed {
			os.RemoveAll(dir)
			os.Remove(file)
		}
	}()
	child := args
	if opts.Arguments != nil {
		if child, err = opts.Arguments(context.Background(), args, dir, os.Stdin); err != nil {
			return err
		}
	}
	timeout := opts.Timeout
	idle := time.Duration(0)
	extra := []string{"--serve", "--no-open", "--detached=" + token}
	if timeout == 0 {
		if opts.Pick {
			timeout = DefaultTimeout
			extra = append(extra, "--timeout="+timeout.String())
		} else {
			idle = DefaultTimeout
		}
	}
	// Ahead of the rest, so that nothing after a -- is taken for a flag.
	child = append(extra, child...)
	exe, err := executable()
	if err != nil {
		return err
	}
	st := state{Status: StatusWaiting, Dir: dir, Deadline: time.Now().Add(timeout + idle + startGrace), IdleTimeoutSeconds: int(idle.Seconds())}
	if err := writeState(file, st); err != nil {
		return err
	}
	cmd := exec.Command(exe, child...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = nil, nil, nil // The null device: the server answers through its state.
	detached(cmd)
	if err := cmd.Start(); err != nil {
		return err
	}
	// Watch the child for the moment, so that one that dies at once (a flag it
	// refuses, say) is said so, and not waited on for the whole grace period.
	exited := make(chan error, 1)
	go func() { exited <- cmd.Wait() }()
	// Say where it is once it is up, or why it is not. A child that is not up
	// by then is stopped: it would otherwise run on, to its timeout, with a
	// state file nobody holds the token to.
	for end := time.Now().Add(startGrace); ; {
		cur, err := readState(file)
		if err == nil && cur.Status == StatusError {
			return errors.New(cur.Error)
		}
		if err == nil && cur.URL != "" {
			st = cur
			break
		}
		select {
		case <-exited:
			return errors.New("the server stopped before it was up")
		case <-time.After(25 * time.Millisecond):
		}
		if time.Now().After(end) {
			_ = cmd.Process.Kill()
			return errors.New("the server did not start")
		}
	}
	failed = false
	return json.NewEncoder(stdout).Encode(Started{
		Protocol:           protocolVersion,
		Status:             StatusWaiting,
		URL:                st.URL,
		Dir:                dir,
		TimeoutSeconds:     int(timeout.Seconds()),
		IdleTimeoutSeconds: int(idle.Seconds()),
		ResumeToken:        token,
		Resume:             "gloss --resume " + token,
		Pick:               opts.Pick,
	})
}

// pruneSessions removes the state of sessions long over, which nobody
// cancelled: their deadline passed more than keepSettled ago. A session that
// still says waiting was abandoned, and its dropped files go too; an answer's
// files are the caller's, and stay.
func pruneSessions(now time.Time) {
	files, _ := filepath.Glob(filepath.Join(os.TempDir(), "gloss-pick-*.json"))
	for _, file := range files {
		st, err := readState(file)
		if err == nil && st.IdleTimeoutSeconds > 0 {
			if lease, e := readState(filepath.Join(st.Dir, "viewer-lease.json")); e == nil {
				st.Deadline = lease.Deadline
			}
		}
		if err != nil || st.Deadline.IsZero() || !now.After(st.Deadline.Add(keepSettled)) {
			continue
		}
		if st.Status == StatusWaiting {
			os.RemoveAll(strings.TrimSuffix(file, ".json"))
		}
		os.Remove(file)
	}
}

// Announce records where the detached server is.
func Announce(token, address string) {
	dir, file := detachedPaths(token)
	st, err := readState(file)
	if err != nil {
		st = state{Dir: dir}
	}
	st.Status, st.URL, st.PID = StatusWaiting, address, os.Getpid()
	_ = writeState(file, st)
}

// Conclude records how the detached server ended. What was dropped is
// kept only for an answer; for anything else the folder goes first, so that
// whoever reads the state can count on it being gone.
func Conclude(token string, err error, paths []string, pick bool, message string) {
	dir, file := detachedPaths(token)
	st, readErr := readState(file)
	if errors.Is(readErr, fs.ErrNotExist) {
		os.RemoveAll(dir) // Cancelled: nothing is to be kept, or said.
		return
	}
	if readErr == nil && st.Status != "" && st.Status != StatusWaiting {
		// --resume settled it while this server was overdue or thought gone:
		// that answer has been given, and stays.
		if st.Status != StatusPicked {
			os.RemoveAll(dir)
		}
		return
	}
	st.Dir, st.URL, st.Paths, st.Message = dir, "", nil, ""
	if lease, err := readState(filepath.Join(dir, "viewer-lease.json")); err == nil && st.IdleTimeoutSeconds > 0 {
		st.Deadline = lease.Deadline
	}
	switch {
	case err == nil && pick:
		st.Status, st.Paths, st.Message = StatusPicked, paths, message
	case err == nil:
		st.Status = StatusClosed
	case errors.Is(err, ErrCancelled):
		st.Status = StatusDeclined
	case errors.Is(err, ErrTimeout):
		st.Status = StatusTimeout
	default:
		st.Status, st.Error = StatusError, err.Error()
	}
	if st.Status != StatusPicked {
		os.RemoveAll(dir)
	}
	_ = writeState(file, st)
}

// Resume waits for the answer of a detached pick and gives it as pick does:
// the paths, one to a line, and exit status 0, 2, or 124. With --timeout it
// gives up on waiting, not on the pick, which a later call can still ask.
func Resume(token string, opts Config, stdout, stderr io.Writer) error {
	if !tokenPattern.MatchString(token) {
		return fmt.Errorf("--resume takes the token the start printed")
	}
	dir, file := detachedPaths(token)
	var late <-chan time.Time
	if opts.Timeout > 0 {
		late = time.After(opts.Timeout)
	}
	for {
		st, derived, err := observe(file, time.Now())
		if err != nil {
			return errNoSession
		}
		if derived {
			// The server is gone or late; the files are not left behind. This
			// is the part of asking that changes anything: --status leaves it.
			// A late server may still be serving, its own clock behind, as
			// after the machine slept: the state is settled first, which it
			// then leaves alone, and it is stopped before its folder goes.
			_ = writeState(file, st)
			stopServer(st)
			os.RemoveAll(dir)
			continue
		}
		if st.Status == StatusWaiting {
			select {
			case <-late:
				fmt.Fprintln(stderr, "gloss: still waiting; the pick itself has not timed out")
				return ErrTimeout
			case <-time.After(200 * time.Millisecond):
			}
			continue
		}
		return answer(st, opts.JSON, stdout)
	}
}

var errNoSession = errors.New("no such session: the token is not a resume token gloss gave, or the session was cancelled")

// observe reads a pick's state as it now stands, without changing it. A state
// that says waiting may be out of date: the deadline has passed, or the server
// died without writing its answer. Then the state is what it has become, and
// derived says it was worked out here and is not on disk. Asking the question
// is the same for --resume, which then settles the matter, and for --status,
// which does not.
func observe(file string, now time.Time) (st state, derived bool, err error) {
	st, err = readState(file)
	if err != nil || st.Status != StatusWaiting {
		return st, false, err
	}
	if st.IdleTimeoutSeconds > 0 {
		if lease, err := readState(filepath.Join(st.Dir, "viewer-lease.json")); err == nil {
			st.Deadline = lease.Deadline
		}
	}
	switch {
	case !st.Deadline.IsZero() && now.After(st.Deadline):
		st.Status = StatusTimeout
		return st, true, nil
	case st.PID != 0 && !running(st.PID):
		// It may have written its answer in its last moment.
		if again, err := readState(file); err == nil && again.Status != StatusWaiting {
			return again, false, nil
		}
		st.Status, st.Error = StatusError, "the server ended without an answer"
		return st, true, nil
	}
	return st, false, nil
}

// SessionStatus is what --status prints: how a pick stands, at once.
type SessionStatus struct {
	Protocol           int      `json:"protocol" const:"1" doc:"Version of this object's shape."`
	State              string   `json:"state" enum:"waiting,picked,declined,timeout,closed,failed" doc:"How the session stands."`
	Settled            bool     `json:"settled" doc:"False only while waiting."`
	Paths              []string `json:"paths,omitempty" doc:"The answer, once picked."`
	Message            string   `json:"message,omitempty" doc:"Optional user-authored message sent with the files by --pick-web (up to 2,000 Unicode characters); present only when picked and nonempty."`
	Error              string   `json:"error,omitempty" doc:"Why, when failed."`
	SecondsLeft        *int     `json:"seconds_left,omitempty" doc:"About how long the session has, while waiting."`
	IdleTimeoutSeconds int      `json:"idle_timeout_seconds,omitempty" doc:"When present, seconds_left is the renewable viewing inactivity window, not a hard deadline."`
}

// Status says at once how a pick stands, as one JSON object, and exit Status
// 0: the state is in the object. It waits for nothing and changes nothing,
// neither the answer, nor the files, nor the session, so it can be asked as
// often as wanted, and --resume then answers as it would have.
func Status(token string, stdout io.Writer) error {
	if !tokenPattern.MatchString(token) {
		return fmt.Errorf("--status takes the token the start printed")
	}
	_, file := detachedPaths(token)
	now := time.Now()
	st, _, err := observe(file, now)
	if err != nil {
		return errNoSession
	}
	out := SessionStatus{Protocol: protocolVersion, State: st.Status, Settled: st.Status != StatusWaiting, Error: st.Error}
	out.IdleTimeoutSeconds = st.IdleTimeoutSeconds
	switch st.Status {
	case StatusError:
		out.State = "failed"
	case StatusPicked:
		out.Paths = st.Paths
		out.Message = st.Message
	case StatusWaiting:
		if !st.Deadline.IsZero() {
			// The deadline allows the server its start-up as well as its run.
			deadline := st.Deadline
			if st.IdleTimeoutSeconds == 0 {
				deadline = deadline.Add(-startGrace)
			}
			left := max(0, int(math.Ceil(deadline.Sub(now).Seconds())))
			out.SecondsLeft = &left
		}
	}
	return json.NewEncoder(stdout).Encode(out)
}

// Resumed is what --resume --json prints, also used for a confirmed
// foreground --pick-web --json answer.
type Resumed struct {
	Protocol int      `json:"protocol" const:"1" doc:"Version of this object's shape."`
	Status   string   `json:"status" enum:"picked,declined,timeout,closed,error" doc:"How the session ended."`
	Paths    []string `json:"paths" doc:"The answer when picked; null otherwise."`
	Message  string   `json:"message,omitempty" doc:"Optional user-authored message sent with the files by --pick-web (up to 2,000 Unicode characters); omitted when empty."`
	Error    string   `json:"error" doc:"Why, when status is error; empty otherwise."`
}

// Answer writes a pick's answer as --resume would: the paths, one to a
// line, or the JSON object with the requester's message.
func Answer(paths []string, message string, asJSON bool, stdout io.Writer) error {
	return answer(state{Status: StatusPicked, Paths: paths, Message: message}, asJSON, stdout)
}

// answer gives a settled state's outcome. The state stays, so that --status
// still says what came of the session, and --resume says it again, until
// --cancel or pruneSessions removes it.
func answer(st state, asJSON bool, stdout io.Writer) error {
	if st.Status != StatusPicked {
		st.Message = ""
	}
	if asJSON {
		_ = json.NewEncoder(stdout).Encode(Resumed{Protocol: protocolVersion, Status: st.Status, Paths: st.Paths, Message: st.Message, Error: st.Error})
	}
	switch st.Status {
	case StatusPicked:
		if !asJSON {
			for _, path := range st.Paths {
				fmt.Fprintln(stdout, path)
			}
		}
		return nil
	case StatusClosed:
		return nil
	case StatusDeclined:
		return ErrCancelled
	case StatusTimeout:
		return ErrTimeout
	}
	return errors.New(st.Error)
}

// cancelWait is how long --cancel gives a server to notice and go, before it
// is stopped. A variable so that tests can shorten it.
var cancelWait = 5 * time.Second

// Cancel ends a session at once, whatever it stands at: its state goes, which
// the server watches for and stops at, and so does its folder, dropped files
// and answer alike. --status and --resume then know of no such session. It
// prints nothing.
func Cancel(token string) error {
	if !tokenPattern.MatchString(token) {
		return fmt.Errorf("--cancel takes the resume token the start printed")
	}
	dir, file := detachedPaths(token)
	st, err := readState(file)
	if err != nil {
		return errNoSession
	}
	clear := func() {
		os.Remove(file)
		os.RemoveAll(dir)
	}
	clear()
	if st.Status == StatusWaiting && st.PID != 0 {
		for end := time.Now().Add(cancelWait); running(st.PID) && time.Now().Before(end); {
			time.Sleep(50 * time.Millisecond)
		}
		stopServer(st)
		clear() // What a server wrote, or dropped, as it went.
	}
	return nil
}

// stopServer ends the session's server, if it is still there. The id alone
// does not say whose process it is: a server that died without an answer
// leaves it behind for another program to be given. Only one still answering
// at the session's address is stopped, and waited for.
func stopServer(st state) {
	if st.PID == 0 || !running(st.PID) || !answers(st.URL) {
		return
	}
	if p, err := os.FindProcess(st.PID); err == nil {
		_ = p.Kill()
	}
	for end := time.Now().Add(cancelWait); running(st.PID) && time.Now().Before(end); {
		time.Sleep(50 * time.Millisecond)
	}
}

// WatchCancel stops a detached server once its state is gone, which is how
// --cancel tells it to.
func WatchCancel(token string, stop func(), done <-chan struct{}) {
	_, file := detachedPaths(token)
	tick := time.NewTicker(250 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-done:
			return
		case <-tick.C:
			if _, err := os.Stat(file); errors.Is(err, fs.ErrNotExist) {
				stop()
				return
			}
		}
	}
}

// answers says whether the session's server is still serving its page: proof
// that the process the state names is that server, and not a later one that
// was given its id.
func answers(url string) bool {
	if url == "" {
		return false
	}
	client := &http.Client{Timeout: time.Second, Transport: &http.Transport{Proxy: nil, DisableKeepAlives: true}}
	resp, err := client.Get(url)
	if err != nil {
		return false
	}
	resp.Body.Close()
	return resp.StatusCode == http.StatusOK
}
