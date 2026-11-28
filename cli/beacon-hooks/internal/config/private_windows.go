//go:build windows

package config

import (
	"github.com/asymptote-labs/agent-beacon/pkg/asymptoteobserve/privatefs"
	"os"
)

func ensurePrivateDir(path string) error { return privatefs.EnsureDir(path) }

func OpenPrivateFile(path string, flag int) (*os.File, error) {
	// State files are replaced atomically, and the lock file carries no
	// diagnostics. Tightening these existing objects is safe; append-only
	// diagnostics must instead validate a previously private object.
	return privatefs.OpenFile(path, flag, flag&os.O_APPEND == 0)
}

func CreatePrivateTemp(dir, pattern string) (*os.File, error) {
	return privatefs.CreateTemp(dir, pattern)
}

// Do not tighten an old diagnostic inode: a pre-existing reader may still
// have access. Refuse it until an operator replaces it with a new private file.
func migrateDiagnosticFile(path string) error {
	f, err := privatefs.OpenFile(path, os.O_RDONLY, false)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	return f.Close()
}
