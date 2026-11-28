//go:build windows

package privatefs

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/windows"
)

func TestPrivateDirectoryAndFile(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "private")
	if err := EnsureDir(dir); err != nil {
		t.Fatal(err)
	}
	if err := EnsureDir(dir); err != nil {
		t.Fatal(err)
	}
	sid, _, err := privateDescriptor(true)
	if err != nil {
		t.Fatal(err)
	}
	name, err := windows.UTF16PtrFromString(dir)
	if err != nil {
		t.Fatal(err)
	}
	h, err := windows.CreateFile(name, windows.READ_CONTROL|windows.FILE_READ_ATTRIBUTES, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE, nil, windows.OPEN_EXISTING, windows.FILE_FLAG_BACKUP_SEMANTICS|windows.FILE_FLAG_OPEN_REPARSE_POINT, 0)
	if err != nil {
		t.Fatal(err)
	}
	sd, err := inspect(h, true, sid)
	windows.CloseHandle(h)
	if err != nil || !ownerOnly(sd, sid) {
		t.Fatalf("directory ACL not private: %v", err)
	}
	path := filepath.Join(dir, "events.jsonl")
	for _, value := range []string{"one\n", "two\n"} {
		f, err := OpenFile(path, os.O_WRONLY|os.O_APPEND|os.O_CREATE, false)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.WriteString(value); err != nil {
			t.Fatal(err)
		}
		if err := f.Close(); err != nil {
			t.Fatal(err)
		}
	}
	data, err := os.ReadFile(path)
	if err != nil || string(data) != "one\ntwo\n" {
		t.Fatalf("file = %q, %v", data, err)
	}
	tmp, err := CreateTemp(dir, "state.*.tmp")
	if err != nil {
		t.Fatal(err)
	}
	tmpPath := tmp.Name()
	if err := tmp.Close(); err != nil {
		t.Fatal(err)
	}
	f, err := OpenFile(tmpPath, os.O_RDONLY, false)
	if err != nil {
		t.Fatal(err)
	}
	f.Close()
}

func TestUnprotectedFileRefusedForAppend(t *testing.T) {
	path := filepath.Join(t.TempDir(), "existing.jsonl")
	if err := os.WriteFile(path, []byte("existing\n"), 0600); err != nil {
		t.Fatal(err)
	}
	sid, _, err := privateDescriptor(false)
	if err != nil {
		t.Fatal(err)
	}
	sd, err := windows.SecurityDescriptorFromString("D:(A;;FA;;;" + sid + ")")
	if err != nil {
		t.Fatal(err)
	}
	acl, _, err := sd.DACL()
	if err != nil {
		t.Fatal(err)
	}
	if err := windows.SetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION|windows.UNPROTECTED_DACL_SECURITY_INFORMATION, nil, nil, acl, nil); err != nil {
		t.Fatal(err)
	}
	f, err := OpenFile(path, os.O_WRONLY|os.O_APPEND|os.O_CREATE, false)
	if f != nil {
		f.Close()
	}
	if !errors.Is(err, ErrNotPrivate) {
		t.Fatalf("got %v, want privacy rejection", err)
	}
	data, err := os.ReadFile(path)
	if err != nil || string(data) != "existing\n" {
		t.Fatalf("existing file changed: %q, %v", data, err)
	}
}

func TestLinkedFileRefused(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "original")
	f, err := OpenFile(path, os.O_CREATE|os.O_RDWR|os.O_EXCL, false)
	if err != nil {
		t.Fatal(err)
	}
	f.Close()
	if err := os.Link(path, filepath.Join(dir, "alias")); err != nil {
		t.Skipf("hard links unavailable: %v", err)
	}
	f, err = OpenFile(path, os.O_RDWR, true)
	if f != nil {
		f.Close()
	}
	if !errors.Is(err, ErrNotPrivate) {
		t.Fatalf("got %v, want link rejection", err)
	}
}
