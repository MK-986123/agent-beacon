//go:build !windows

package config

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
)

func CreatePrivateTemp(dir, pattern string) (*os.File, error) {
	return os.CreateTemp(dir, pattern)
}

// ensurePrivateDir creates or settles one hook-owned directory. Lstat and the descriptor identity
// check keep a symlink (including one exchanged during the open) from steering chmod elsewhere.
// Existing directories owned by another account are refused rather than changed or traversed.
func ensurePrivateDir(path string) error {
	if err := os.Mkdir(path, HookDirMode); err != nil && !os.IsExist(err) {
		return err
	}
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("hook state path %s is not a directory", path)
	}
	f, err := os.OpenFile(path, os.O_RDONLY|privateOpenFlags(), 0)
	if err != nil {
		return err
	}
	defer f.Close()
	opened, err := f.Stat()
	if err != nil {
		return err
	}
	if !opened.IsDir() || !os.SameFile(info, opened) {
		return fmt.Errorf("hook state directory %s changed while opening", path)
	}
	if !ownedByCurrentUser(opened) {
		return fmt.Errorf("hook state directory %s is not owned by the current user", path)
	}
	return f.Chmod(HookDirMode)
}

// OpenPrivateFile opens a hook diagnostic or state file without following its final path component,
// verifies that the opened descriptor still names an owner-controlled regular file, and settles it
// to 0600. A descriptor is used for chmod so a path swap cannot redirect the permission change.
func OpenPrivateFile(path string, flag int) (*os.File, error) {
	named, err := os.Lstat(path)
	if err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	if err == nil && (!named.Mode().IsRegular() || !ownedByCurrentUser(named) || linkedElsewhere(named)) {
		return nil, fmt.Errorf("hook state file %s is not a private regular file", path)
	}

	f, err := os.OpenFile(path, flag|privateOpenFlags(), HookFileMode)
	if err != nil {
		return nil, err
	}
	opened, err := f.Stat()
	if err != nil || !opened.Mode().IsRegular() || !ownedByCurrentUser(opened) || linkedElsewhere(opened) {
		_ = f.Close()
		if err != nil {
			return nil, err
		}
		return nil, fmt.Errorf("hook state file %s is not an owner-controlled regular file", path)
	}
	current, err := os.Lstat(path)
	if err != nil || !os.SameFile(current, opened) {
		_ = f.Close()
		if err != nil {
			return nil, err
		}
		return nil, fmt.Errorf("hook state file %s changed while opening", path)
	}
	if err := f.Chmod(HookFileMode); err != nil {
		_ = f.Close()
		return nil, err
	}
	return f, nil
}

// migrateDiagnosticFile replaces a previously shared POSIX log with a fresh private inode,
// retaining existing records without allowing an old open reader to see future diagnostics.
// Call only while holding lockDiagnostics. The old inode is never appended to or chmodded here.
func migrateDiagnosticFile(path string) error {
	named, err := os.Lstat(path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if !named.Mode().IsRegular() || !ownedByCurrentUser(named) || linkedElsewhere(named) {
		return fmt.Errorf("hook diagnostic %s is not an owner-controlled regular file", path)
	}
	if os.PathSeparator != '/' || named.Mode().Perm()&0o077 == 0 {
		return nil
	}
	old, err := os.OpenFile(path, os.O_RDONLY|privateOpenFlags(), 0)
	if err != nil {
		return err
	}
	defer old.Close()
	opened, err := old.Stat()
	if err != nil || !os.SameFile(named, opened) || !ownedByCurrentUser(opened) || linkedElsewhere(opened) {
		return fmt.Errorf("hook diagnostic %s changed while opening", path)
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".diagnostic-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	defer tmp.Close()
	if _, err := io.Copy(tmp, old); err != nil {
		return err
	}
	if err := tmp.Chmod(HookFileMode); err != nil {
		return err
	}
	if err := tmp.Sync(); err != nil {
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	current, err := os.Lstat(path)
	if err != nil || !os.SameFile(opened, current) || linkedElsewhere(current) {
		return fmt.Errorf("hook diagnostic %s changed while migrating", path)
	}
	return os.Rename(tmp.Name(), path)
}
