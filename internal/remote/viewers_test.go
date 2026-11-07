package remote

import (
	"net"
	"os"
	"path/filepath"
	"testing"
)

// shortDir is a temporary folder whose path fits a Unix socket name.
func shortDir(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("", "gloss-v")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	return dir
}

func TestViewersListsListeners(t *testing.T) {
	dir := shortDir(t)
	alpha := filepath.Join(dir, "gloss-alpha.sock")
	beta := filepath.Join(dir, "gloss-beta.sock")
	for _, path := range []string{beta, alpha} {
		server, err := Listen(path, func(req Request) Response {
			if req.Action != "status" {
				t.Errorf("asked %q", req.Action)
			}
			return Response{OK: true, File: "/" + filepath.Base(path), Kind: "text", Page: 1, Pages: 1, Files: 1}
		})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { server.Close() })
	}
	// Not a socket, a name gloss would refuse, and a listener that is not gloss.
	if err := os.WriteFile(filepath.Join(dir, "gloss-file.sock"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "gloss-bad name.sock"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	junk := filepath.Join(dir, "gloss-junk.sock")
	ln, err := net.Listen("unix", junk)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close(); os.Remove(junk) })
	if err := os.Chmod(junk, 0o600); err != nil {
		t.Fatal(err)
	}
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			_, _ = conn.Write([]byte("hello\n"))
			conn.Close()
		}
	}()
	dead := filepath.Join(dir, "gloss-dead.sock")
	stopped, err := net.Listen("unix", dead)
	if err != nil {
		t.Fatal(err)
	}
	stopped.Close()

	list, more, err := Viewers(dir)
	if err != nil || more != 0 || len(list) != 2 {
		t.Fatalf("list=%+v more=%d err=%v", list, more, err)
	}
	if list[0].Name != "alpha" || list[1].Name != "beta" {
		t.Fatalf("order %+v", list)
	}
	if list[0].File != "/gloss-alpha.sock" || list[0].Kind != "text" || list[0].Page != 1 || list[0].Error != "" {
		t.Fatalf("alpha %+v", list[0])
	}

	shared, err := Listen(filepath.Join(dir, "gloss-shared.sock"), func(Request) Response {
		return Response{OK: true, File: "/nope"}
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { shared.Close() })
	if err := os.Chmod(shared.Path(), 0o666); err != nil {
		t.Fatal(err)
	}
	list, _, err = Viewers(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range list {
		if item.Name == "shared" {
			t.Fatalf("group-readable socket listed: %+v", item)
		}
	}
}

func TestViewersStopsAfterTheProbeLimit(t *testing.T) {
	dir := shortDir(t)
	prev := viewerProbeLimit
	viewerProbeLimit = 1
	t.Cleanup(func() { viewerProbeLimit = prev })
	for _, name := range []string{"alpha", "beta"} {
		server, err := Listen(filepath.Join(dir, "gloss-"+name+".sock"), func(Request) Response {
			return Response{OK: true, File: "/" + name}
		})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { server.Close() })
	}
	list, more, err := Viewers(dir)
	if err != nil || more != 1 || len(list) != 1 || list[0].Name != "alpha" {
		t.Fatalf("list=%+v more=%d err=%v", list, more, err)
	}
}
