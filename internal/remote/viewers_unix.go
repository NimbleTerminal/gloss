//go:build unix

package remote

import (
	"os"
	"syscall"
)

// ownedByUs reports whether this user owns the socket and nobody else can
// use it. A shared or group-readable socket is not asked.
func ownedByUs(info os.FileInfo) bool {
	if info.Mode().Perm()&0o077 != 0 {
		return false
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	return ok && stat.Uid == uint32(os.Getuid())
}
