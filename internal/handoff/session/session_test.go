package session

import (
	"bytes"
	"encoding/json"
	"errors"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"
)

const testToken = "0123456789abcdef0123456789abcdef"

// settle puts a state in place as the detached server would leave it.
func settle(t *testing.T, token string, st state) (dir string) {
	t.Helper()
	dir, file := detachedPaths(token)
	t.Cleanup(func() { os.RemoveAll(dir); os.Remove(file) })
	os.MkdirAll(dir, 0700)
	st.Dir = dir
	if err := writeState(file, st); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestResumeAnswersAsPickDoes(t *testing.T) {
	dir := settle(t, testToken, state{Status: StatusPicked})
	picked := filepath.Join(dir, "invoice.pdf")
	os.WriteFile(picked, []byte("x"), 0600)
	_, file := detachedPaths(testToken)
	st, _ := readState(file)
	st.Paths = []string{picked}
	writeState(file, st)

	var stdout, stderr bytes.Buffer
	if err := Resume(testToken, Config{}, &stdout, &stderr); err != nil || strings.TrimSpace(stdout.String()) != picked {
		t.Fatalf("picked: %q %v", stdout.String(), err)
	}
	// An answer stays while its files do, so a second ask gives it again.
	stdout.Reset()
	if err := Resume(testToken, Config{}, &stdout, &stderr); err != nil || strings.TrimSpace(stdout.String()) != picked {
		t.Fatalf("picked again: %q %v", stdout.String(), err)
	}
	// The caller deleting its files does not take the answer away.
	os.RemoveAll(dir)
	stdout.Reset()
	if err := Resume(testToken, Config{JSON: true}, &stdout, &stderr); err != nil {
		t.Fatal(err)
	}
	var got Resumed
	if err := json.Unmarshal(stdout.Bytes(), &got); err != nil || got.Protocol != 1 || got.Status != StatusPicked || len(got.Paths) != 1 {
		t.Fatalf("resume --json: %q %v", stdout.String(), err)
	}
	if _, err := os.Stat(file); err != nil {
		t.Fatalf("state removed by resume: %v", err)
	}
}

func TestCancelEndsASettledSession(t *testing.T) {
	dir := settle(t, testToken, state{Status: StatusPicked, Paths: []string{"x"}})
	os.WriteFile(filepath.Join(dir, "x"), []byte("x"), 0600)
	if err := Cancel(testToken); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatal("cancel left the folder")
	}
	if _, err := ask(t, testToken); !errors.Is(err, errNoSession) || ExitCode(err) != 1 {
		t.Fatalf("status after cancel: %v", err)
	}
	if err := Resume(testToken, Config{}, &bytes.Buffer{}, &bytes.Buffer{}); ExitCode(err) != 1 {
		t.Fatalf("resume after cancel: %v", err)
	}
	if err := Cancel(testToken); !errors.Is(err, errNoSession) {
		t.Fatalf("second cancel: %v", err)
	}
	if err := Cancel("../x"); err == nil {
		t.Fatal("cancel took what is not a token")
	}
}

func TestConcludeAfterCancelWritesNothing(t *testing.T) {
	dir := settle(t, testToken, state{Status: StatusWaiting})
	_, file := detachedPaths(testToken)
	os.Remove(file)
	Conclude(testToken, ErrCancelled, nil, true, "")
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Fatal("conclude brought a cancelled state back")
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatal("conclude left a cancelled folder")
	}
}

func TestPruneRemovesOnlyLongSettledSessions(t *testing.T) {
	now := time.Now()
	old, recent, abandoned := testToken, strings.Repeat("b", 32), strings.Repeat("c", 32)
	oldDir := settle(t, old, state{Status: StatusPicked, Deadline: now.Add(-keepSettled - time.Hour)})
	settle(t, recent, state{Status: StatusPicked, Deadline: now.Add(-time.Hour)})
	goneDir := settle(t, abandoned, state{Status: StatusWaiting, Deadline: now.Add(-keepSettled - time.Hour)})
	pruneSessions(now)
	for token, want := range map[string]bool{old: false, recent: true, abandoned: false} {
		_, file := detachedPaths(token)
		if _, err := os.Stat(file); (err == nil) != want {
			t.Errorf("%s: state kept = %v, want %v", token[:4], err == nil, want)
		}
	}
	if _, err := os.Stat(oldDir); err != nil {
		t.Error("an answer's files are the caller's: pruning removed them")
	}
	if _, err := os.Stat(goneDir); !os.IsNotExist(err) {
		t.Error("an abandoned session's drops outlived pruning")
	}
}

func TestResumeExitCodes(t *testing.T) {
	for status, want := range map[string]int{StatusDeclined: 2, StatusTimeout: 124, StatusError: 1, StatusClosed: 0} {
		settle(t, testToken, state{Status: status, Error: "boom"})
		var stdout bytes.Buffer
		err := Resume(testToken, Config{}, &stdout, &bytes.Buffer{})
		if got := ExitCode(err); got != want || stdout.Len() != 0 {
			t.Errorf("%s: exit %d (%v), stdout %q; want %d", status, got, err, stdout.String(), want)
		}
	}
}

func TestResumeTimesOutAWaitingServerThatIsGone(t *testing.T) {
	dir := settle(t, testToken, state{Status: StatusWaiting, Deadline: time.Now().Add(-time.Second)})
	os.WriteFile(filepath.Join(dir, "dropped.pdf"), []byte("x"), 0600)
	err := Resume(testToken, Config{}, &bytes.Buffer{}, &bytes.Buffer{})
	if !errors.Is(err, ErrTimeout) {
		t.Fatalf("err = %v", err)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatal("dropped files outlived the timeout")
	}
}

func TestResumeOwnTimeoutLeavesThePickAlone(t *testing.T) {
	dir := settle(t, testToken, state{Status: StatusWaiting, Deadline: time.Now().Add(time.Hour)})
	err := Resume(testToken, Config{Timeout: 300 * time.Millisecond}, &bytes.Buffer{}, &bytes.Buffer{})
	if !errors.Is(err, ErrTimeout) {
		t.Fatalf("err = %v", err)
	}
	if _, err := os.Stat(dir); err != nil {
		t.Fatal("waiting gave up the pick")
	}
}

func TestResumeRefusesWhatIsNotAToken(t *testing.T) {
	for _, token := range []string{"../../etc/passwd", "short", strings.Repeat("g", 32)} {
		if err := Resume(token, Config{}, &bytes.Buffer{}, &bytes.Buffer{}); err == nil {
			t.Errorf("accepted %q", token)
		}
	}
	if err := Resume(strings.Repeat("a", 32), Config{}, &bytes.Buffer{}, &bytes.Buffer{}); err == nil || ExitCode(err) != 1 {
		t.Fatalf("unknown token: %v", err)
	}
}

func TestConcludeKeepsFilesOnlyForAnAnswer(t *testing.T) {
	for _, tt := range []struct {
		err   error
		pick  bool
		keeps bool
		want  string
	}{
		{nil, true, true, StatusPicked}, {nil, false, false, StatusClosed},
		{ErrCancelled, true, false, StatusDeclined}, {ErrTimeout, true, false, StatusTimeout},
		{errors.New("bad"), true, false, StatusError},
	} {
		dir := settle(t, testToken, state{Status: StatusWaiting})
		Conclude(testToken, tt.err, []string{filepath.Join(dir, "a")}, tt.pick, "user reply")
		_, file := detachedPaths(testToken)
		st, err := readState(file)
		_, statErr := os.Stat(dir)
		if err != nil || st.Status != tt.want || (statErr == nil) != tt.keeps {
			t.Errorf("%v: %+v kept=%v", tt.err, st, statErr == nil)
		}
		if tt.want != StatusPicked && len(st.Paths) != 0 {
			t.Errorf("%s keeps paths: %v", tt.want, st.Paths)
		}
		if (st.Message == "user reply") != tt.keeps {
			t.Errorf("%s retained the wrong message: %q", tt.want, st.Message)
		}
	}
}

// With no terminal, a pick prints one JSON object and leaves; the server
// goes on apart, and a second call gives the answer once it times out.
func TestDetachedPickDoesNotBlock(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("detached server is exercised on Unix")
	}
	bin := filepath.Join(t.TempDir(), "gloss")
	if out, err := exec.Command("go", "build", "-o", bin, "nimbleterminal.dev/gloss/cmd/gloss").CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, out)
	}
	for _, args := range [][]string{{"--pick", "--prompt", "A file?"}, {"--serve", "--pick", "--timeout", "2s"}} {
		args = append(args, "--timeout", "2s")
		var stdout, stderr bytes.Buffer
		cmd := exec.Command(bin, args...)
		cmd.Stdout, cmd.Stderr = &stdout, &stderr // Stdin is the null device: no terminal.
		began := time.Now()
		if err := cmd.Run(); err != nil {
			t.Fatalf("%v: %v\n%s", args, err, stderr.String())
		}
		if time.Since(began) > 1500*time.Millisecond {
			t.Fatalf("%v held its caller for %v", args, time.Since(began))
		}
		var got Started
		if err := json.Unmarshal(stdout.Bytes(), &got); err != nil || bytes.Count(bytes.TrimSpace(stdout.Bytes()), []byte("\n")) != 0 {
			t.Fatalf("stdout is not one JSON object: %q", stdout.String())
		}
		if got.Protocol != 1 {
			t.Fatalf("protocol = %d", got.Protocol)
		}
		// The address lets a browser in, and is not the resume token.
		urlToken := strings.Trim(got.URL[strings.LastIndex(strings.TrimSuffix(got.URL, "/"), "/"):], "/")
		if urlToken == got.ResumeToken || strings.Contains(got.URL, got.ResumeToken) {
			t.Fatalf("the page's address carries the resume token: %+v", got)
		}
		for _, verb := range []string{"--status", "--resume", "--cancel"} {
			c := exec.Command(bin, verb, urlToken)
			var exit *exec.ExitError
			if err := c.Run(); !errors.As(err, &exit) || exit.ExitCode() != 1 {
				t.Fatalf("%s with the address's token: %v, want exit 1", verb, err)
			}
		}
		if !strings.HasPrefix(got.URL, "http://127.0.0.1:") || !strings.HasSuffix(got.URL, "/") || got.TimeoutSeconds != 2 || !got.Pick ||
			got.Resume != "gloss --resume "+got.ResumeToken || !tokenPattern.MatchString(got.ResumeToken) || got.Dir == "" {
			t.Fatalf("started = %+v", got)
		}
		if info, err := os.Stat(got.Dir); err != nil || info.Mode().Perm() != 0700 {
			t.Fatalf("drop folder: %v %v", info, err)
		}
		// Nobody comes: the answer is the timeout, and nothing is left.
		var resumed bytes.Buffer
		wait := exec.Command(bin, "--resume", got.ResumeToken)
		wait.Stdout = &resumed
		err := wait.Run()
		var exit *exec.ExitError
		if !errors.As(err, &exit) || exit.ExitCode() != 124 || resumed.Len() != 0 {
			t.Fatalf("resume: %v, stdout %q", err, resumed.String())
		}
		if _, err := os.Stat(got.Dir); !os.IsNotExist(err) {
			t.Fatal("the drop folder outlived the timeout")
		}
	}
}

// Cancelling a live session stops its server, and leaves nothing behind.
func TestCancelStopsADetachedServer(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("detached server is exercised on Unix")
	}
	bin := filepath.Join(t.TempDir(), "gloss")
	if out, err := exec.Command("go", "build", "-o", bin, "nimbleterminal.dev/gloss/cmd/gloss").CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, out)
	}
	var stdout bytes.Buffer
	cmd := exec.Command(bin, "--pick", "--timeout", "1m")
	cmd.Stdout = &stdout
	if err := cmd.Run(); err != nil {
		t.Fatal(err)
	}
	var got Started
	if err := json.Unmarshal(stdout.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	_, file := detachedPaths(got.ResumeToken)
	st, err := readState(file)
	if err != nil || st.PID == 0 {
		t.Fatalf("state: %+v %v", st, err)
	}
	os.WriteFile(filepath.Join(got.Dir, "dropped.pdf"), []byte("x"), 0600)
	began := time.Now()
	if out, err := exec.Command(bin, "--cancel", got.ResumeToken).CombinedOutput(); err != nil || len(out) != 0 {
		t.Fatalf("cancel: %v %q", err, out)
	}
	if running(st.PID) {
		t.Fatalf("the server outlived --cancel (%v)", time.Since(began))
	}
	if time.Since(began) > 3*time.Second {
		t.Fatalf("cancel took %v: the server did not notice", time.Since(began))
	}
	for _, path := range []string{got.Dir, file} {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatalf("%s outlived --cancel", path)
		}
	}
	var exit *exec.ExitError
	if err := exec.Command(bin, "--status", got.ResumeToken).Run(); !errors.As(err, &exit) || exit.ExitCode() != 1 {
		t.Fatalf("status after cancel: %v", err)
	}
}

func TestDetachedStartReportsABadInput(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("detached server is exercised on Unix")
	}
	bin := filepath.Join(t.TempDir(), "gloss")
	if out, err := exec.Command("go", "build", "-o", bin, "nimbleterminal.dev/gloss/cmd/gloss").CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, out)
	}
	var stdout, stderr bytes.Buffer
	cmd := exec.Command(bin, "--serve", "/no/such/file.pdf")
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 1 || stdout.Len() != 0 || stderr.Len() == 0 {
		t.Fatalf("err=%v stdout=%q stderr=%q", err, stdout.String(), stderr.String())
	}
}

// A start that names the view command detaches as one that leaves it out.
func TestDetachedStartTakesTheViewVerb(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("detached server is exercised on Unix")
	}
	bin := filepath.Join(t.TempDir(), "gloss")
	if out, err := exec.Command("go", "build", "-o", bin, "nimbleterminal.dev/gloss/cmd/gloss").CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, out)
	}
	file := filepath.Join(t.TempDir(), "note.txt")
	os.WriteFile(file, []byte("hello\n"), 0600)
	var stdout, stderr bytes.Buffer
	cmd := exec.Command(bin, "view", "--serve", "--timeout", "1m", file)
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("start: %v: %s", err, stderr.String())
	}
	var got Started
	if err := json.Unmarshal(stdout.Bytes(), &got); err != nil || got.URL == "" {
		t.Fatalf("started: %q %v", stdout.String(), err)
	}
	if out, err := exec.Command(bin, "--cancel", got.ResumeToken).CombinedOutput(); err != nil {
		t.Fatalf("cancel: %v %q", err, out)
	}
}

// The process id a dead server left in its state may be another program's by
// now: cancelling stops only a server that still answers at its address.
func TestCancelSparesAProcessThatIsNotTheServer(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses sleep")
	}
	old := cancelWait
	cancelWait = 100 * time.Millisecond
	t.Cleanup(func() { cancelWait = old })
	bystander := exec.Command("sleep", "60")
	if err := bystander.Start(); err != nil {
		t.Fatal(err)
	}
	ended := make(chan struct{})
	go func() { bystander.Wait(); close(ended) }()
	t.Cleanup(func() { bystander.Process.Kill(); <-ended })
	// An address nothing listens at: the port of a listener just closed.
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	url := "http://" + l.Addr().String() + "/?token=x"
	l.Close()
	settle(t, testToken, state{Status: StatusWaiting, PID: bystander.Process.Pid, URL: url, Deadline: time.Now().Add(time.Hour)})
	if err := Cancel(testToken); err != nil {
		t.Fatal(err)
	}
	select {
	case <-ended:
		t.Fatal("cancel stopped a process that was not its server")
	case <-time.After(200 * time.Millisecond): // A kill would have shown by now.
	}
}

// A server that does not come up is stopped, and one that dies at once is
// said so without waiting out the grace period.
func TestDetachedStartStopsAServerThatDoesNotComeUp(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell scripts stand in for the server")
	}
	dir := t.TempDir()
	pidFile := filepath.Join(dir, "pid")
	script := func(name, body string) string {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		return path
	}
	oldExe, oldGrace := executable, startGrace
	t.Cleanup(func() { executable, startGrace = oldExe, oldGrace })
	startGrace = 20 * time.Second

	// Dies at once: reported at once, not after the grace period.
	executable = func() (string, error) { return script("dies", "exit 3"), nil }
	began := time.Now()
	var stdout, stderr bytes.Buffer
	err := Detach([]string{"--serve"}, Config{}, &stdout, &stderr)
	if err == nil || !strings.Contains(err.Error(), "stopped") || time.Since(began) > 5*time.Second {
		t.Fatalf("a server that died: err=%v after %v", err, time.Since(began))
	}

	// Alive but never up: stopped when the grace runs out.
	startGrace = 500 * time.Millisecond
	executable = func() (string, error) { return script("hangs", "echo $$ > "+pidFile+"\nexec sleep 60"), nil }
	err = Detach([]string{"--serve"}, Config{}, &stdout, &stderr)
	if err == nil || !strings.Contains(err.Error(), "did not start") {
		t.Fatalf("a server that hung: %v", err)
	}
	raw, rerr := os.ReadFile(pidFile)
	pid, perr := strconv.Atoi(strings.TrimSpace(string(raw)))
	if rerr != nil || perr != nil {
		t.Fatalf("the stand-in server never wrote its pid: %v %v", rerr, perr)
	}
	for end := time.Now().Add(3 * time.Second); running(pid); {
		if time.Now().After(end) {
			t.Fatalf("the server that did not start is still running (pid %d)", pid)
		}
		time.Sleep(25 * time.Millisecond)
	}
}

func TestViewerIdleStatusReadsLeaseWithoutChangingIt(t *testing.T) {
	dir := settle(t, testToken, state{Status: StatusWaiting, Deadline: time.Now().Add(-time.Hour), IdleTimeoutSeconds: 600})
	file := filepath.Join(dir, "viewer-lease.json")
	if err := writeState(file, state{Deadline: time.Now().Add(time.Minute)}); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := Status(testToken, &out); err != nil {
		t.Fatal(err)
	}
	var got SessionStatus
	if err := json.Unmarshal(out.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.State != "waiting" || got.IdleTimeoutSeconds != 600 || got.SecondsLeft == nil || *got.SecondsLeft < 55 {
		t.Fatalf("wrong idle status: %+v", got)
	}
}

// A settled state is not written over by a server that ends later: what
// --resume answered stays the answer, and its files are not left behind.
func TestConcludeDoesNotOverwriteASettledState(t *testing.T) {
	dir := settle(t, testToken, state{Status: StatusTimeout})
	dropped := filepath.Join(dir, "dropped.pdf")
	os.WriteFile(dropped, []byte("x"), 0600)
	Conclude(testToken, nil, []string{dropped}, true, "late")
	_, file := detachedPaths(testToken)
	st, err := readState(file)
	if err != nil || st.Status != StatusTimeout || len(st.Paths) != 0 || st.Message != "" {
		t.Fatalf("state after a late end: %+v %v", st, err)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatal("the folder outlived a session settled as timed out")
	}
}

// A server past its deadline that is still serving, as after the machine
// slept, is stopped before --resume takes its folder away, and cannot then
// answer over the timeout.
func TestResumeStopsAnOverdueServerBeforeRemovingItsFolder(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("detached server is exercised on Unix")
	}
	bin := filepath.Join(t.TempDir(), "gloss")
	if out, err := exec.Command("go", "build", "-o", bin, "nimbleterminal.dev/gloss/cmd/gloss").CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, out)
	}
	var stdout bytes.Buffer
	cmd := exec.Command(bin, "--pick", "--timeout", "1m")
	cmd.Stdout = &stdout
	if err := cmd.Run(); err != nil {
		t.Fatal(err)
	}
	var got Started
	if err := json.Unmarshal(stdout.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	dir, file := detachedPaths(got.ResumeToken)
	st, err := readState(file)
	if err != nil || st.PID == 0 || !answers(st.URL) {
		t.Fatalf("state: %+v %v", st, err)
	}
	t.Cleanup(func() {
		if p, err := os.FindProcess(st.PID); err == nil {
			p.Kill()
		}
		os.Remove(file)
		os.RemoveAll(dir)
	})
	os.WriteFile(filepath.Join(dir, "dropped.pdf"), []byte("x"), 0600)
	st.Deadline = time.Now().Add(-time.Second)
	if err := writeState(file, st); err != nil {
		t.Fatal(err)
	}
	if err := Resume(got.ResumeToken, Config{}, &bytes.Buffer{}, &bytes.Buffer{}); !errors.Is(err, ErrTimeout) {
		t.Fatalf("resume: %v", err)
	}
	if running(st.PID) {
		t.Fatal("the overdue server outlived --resume")
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatal("the folder outlived the timeout")
	}
	if after, err := readState(file); err != nil || after.Status != StatusTimeout {
		t.Fatalf("state after resume: %+v %v", after, err)
	}
}
