//go:build !unix

package remote

import "os"

// ownedByUs is true: a Windows socket has no owner bit that Go reports.
// Listing still only dials gloss-NAME.sock files that are sockets.
func ownedByUs(os.FileInfo) bool { return true }
