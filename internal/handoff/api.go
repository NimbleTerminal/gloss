package handoff

import (
	"context"
	"io"
	"nimbleterminal.dev/gloss/internal/handoff/session"
	"time"
)

// DefaultListen is where a --pick-web request listens unless told otherwise:
// loopback, on a port the system chooses.
const DefaultListen = defaultPickListen

// CheckNetwork reports what is wrong with a --listen and --advertise-host pair.
func CheckNetwork(listen, advertised string) error {
	_, err := parsePickNetwork(listen, advertised)
	return err
}

// Start opens the page cfg asks for, a viewer or the upload-only request,
// and sets its lifetime: a show-only viewer started apart from a terminal
// renews an idle window, and a detached session's drops, address and
// cancellation follow its token. end stops the session; the page closes when
// ctx is done.
func Start(ctx context.Context, end context.CancelFunc, cfg Config) (*Server, error) {
	var s *Server
	var err error
	if cfg.PickWeb {
		s, err = serveWebPick(ctx, cfg)
	} else {
		s, err = serve(ctx, cfg.Options)
	}
	if err != nil {
		return nil, err
	}
	if !cfg.PickWeb {
		idle := time.Duration(0)
		var save func(time.Time)
		if cfg.Detached != "" && !cfg.Pick && cfg.Timeout == 0 {
			idle = session.DefaultTimeout
			save = func(deadline time.Time) { session.SaveLease(cfg.Detached, deadline) }
		}
		s.lifetime.configure(cfg.Timeout, idle, save)
	}
	if cfg.Detached != "" {
		// Drops land in the folder the start made, and its state says where we are.
		s.useFolder(session.Folder(cfg.Detached))
		session.Announce(cfg.Detached, s.URL)
		go session.WatchCancel(cfg.Detached, end, ctx.Done())
	}
	go func() {
		<-ctx.Done()
		s.Close()
		s.ended.Do(func() { close(s.done) })
	}()
	return s, nil
}

// WaitWebPick waits for the person answering an upload-only request to send
// their files, or to decline. A network request shows its address as a QR
// code on the terminal while it waits, when there is a terminal to show it.
func (s *Server) WaitWebPick(ctx context.Context, cfg Config, stderr io.Writer) (paths []string, message string, err error) {
	if pickQRAvailable(cfg, stderr) {
		return waitWebPickQR(ctx, s, cfg, stderr)
	}
	return s.waitWebPick(ctx, cfg.Timeout)
}
