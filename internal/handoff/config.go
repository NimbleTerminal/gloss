// Package handoff is gloss's localhost handoff page: the temporary,
// token-guarded page that shows files or asks a person for them (--serve,
// --pick, --pick-web), the upload quotas, the viewer's idle lifetime, and the
// terminal QR of a network request. The detached sessions an agent starts
// without a terminal and later asks after are package session's, with the
// JSON results and exit codes that are gloss's contract with its callers.
package handoff

import (
	"time"

	"nimbleterminal.dev/gloss/internal/app"
)

// Config is what a handoff takes from gloss's command line.
type Config struct {
	app.Options // The page's viewer: what it shows, accepts, and asks.

	Listen, AdvertiseHost string        // Where a --pick-web request listens, and the host its address names.
	Timeout               time.Duration // How long a pick waits, or a page is kept; zero for the defaults.
	JSON                  bool          // Answer as JSON rather than as lines of paths.
	PickWeb               bool          // The upload-only request page, with no terminal viewer.

	Detached string // Set on the server a detached start runs: its token.
}
