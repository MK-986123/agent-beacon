//go:build windows

package config

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/asymptote-labs/agent-beacon/pkg/asymptoteobserve/privatefs"
)

func TestWindowsHookFilesAreProtected(t *testing.T) {
	oldBeacon, oldCursor := BeaconDir, CursorDir
	BeaconDir = filepath.Join(t.TempDir(), ".beacon")
	CursorDir = filepath.Join(BeaconDir, "cursor")
	t.Cleanup(func() { BeaconDir, CursorDir = oldBeacon, oldCursor })
	if err := EnsureSessionLogDir("cursor"); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{GetLogFile("cursor"), GetSessionLogFile("cursor", "session")} {
		f, unlock, err := OpenDiagnosticFile("cursor", path)
		if err != nil {
			t.Fatal(err)
		}
		_, writeErr := f.WriteString("diagnostic\n")
		f.Close()
		unlock()
		if writeErr != nil {
			t.Fatal(writeErr)
		}
		checked, err := privatefs.OpenFile(path, os.O_RDONLY, false)
		if err != nil {
			t.Fatalf("diagnostic ACL not protected: %v", err)
		}
		checked.Close()
	}
	tmp, err := CreatePrivateTemp(CursorDir, "state.*.tmp")
	if err != nil {
		t.Fatal(err)
	}
	path := tmp.Name()
	tmp.Close()
	f, err := privatefs.OpenFile(path, os.O_RDONLY, false)
	if err != nil {
		t.Fatalf("state temporary ACL not protected: %v", err)
	}
	f.Close()
}
