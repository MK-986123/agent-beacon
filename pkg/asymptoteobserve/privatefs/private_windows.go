//go:build windows

// Package privatefs creates and validates account-private Windows filesystem objects.
package privatefs

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

var ErrNotPrivate = errors.New("destination is not an owner-only Windows filesystem object; replace the destination before writing")

func privateDescriptor(directory bool) (string, *windows.SECURITY_DESCRIPTOR, error) {
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return "", nil, err
	}
	sid := user.User.Sid.String()
	flags := ""
	if directory {
		flags = "OICI"
	}
	// A protected DACL never inherits grants from a shared parent. The explicit
	// owner also avoids an elevated token's default owner being Administrators.
	sd, err := windows.SecurityDescriptorFromString("O:" + sid + "D:P(A;" + flags + ";FA;;;" + sid + ")")
	return sid, sd, err
}

func attributes(sd *windows.SECURITY_DESCRIPTOR) *windows.SecurityAttributes {
	return &windows.SecurityAttributes{Length: uint32(unsafe.Sizeof(windows.SecurityAttributes{})), SecurityDescriptor: sd}
}

func inspect(h windows.Handle, directory bool, sid string) (*windows.SECURITY_DESCRIPTOR, error) {
	var info windows.ByHandleFileInformation
	if err := windows.GetFileInformationByHandle(h, &info); err != nil {
		return nil, err
	}
	isDir := info.FileAttributes&windows.FILE_ATTRIBUTE_DIRECTORY != 0
	if isDir != directory || info.FileAttributes&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 || (!directory && info.NumberOfLinks != 1) {
		return nil, ErrNotPrivate
	}
	sd, err := windows.GetSecurityInfo(h, windows.SE_FILE_OBJECT, windows.OWNER_SECURITY_INFORMATION|windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		return nil, err
	}
	owner, _, err := sd.Owner()
	if err != nil || owner == nil || owner.String() != sid {
		return nil, ErrNotPrivate
	}
	return sd, nil
}

func ownerOnly(sd *windows.SECURITY_DESCRIPTOR, sid string) bool {
	defer runtime.KeepAlive(sd)
	control, _, err := sd.Control()
	if err != nil || control&windows.SE_DACL_PROTECTED == 0 {
		return false
	}
	acl, _, err := sd.DACL()
	if err != nil || acl == nil || acl.AceCount == 0 {
		return false
	}
	for i := uint32(0); i < uint32(acl.AceCount); i++ {
		var ace *windows.ACCESS_ALLOWED_ACE
		if windows.GetAce(acl, i, &ace) != nil || ace.Header.AceType != windows.ACCESS_ALLOWED_ACE_TYPE {
			return false
		}
		if (*windows.SID)(unsafe.Pointer(&ace.SidStart)).String() != sid {
			return false
		}
	}
	return true
}

func settle(h windows.Handle, directory bool, sid string, desired *windows.SECURITY_DESCRIPTOR, repair bool) error {
	observed, err := inspect(h, directory, sid)
	if err != nil {
		return err
	}
	if ownerOnly(observed, sid) {
		return nil
	}
	if !repair {
		return ErrNotPrivate
	}
	acl, _, err := desired.DACL()
	if err != nil {
		return err
	}
	err = windows.SetSecurityInfo(h, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION, nil, nil, acl, nil)
	runtime.KeepAlive(desired)
	if err != nil {
		return err
	}
	observed, err = inspect(h, directory, sid)
	if err != nil {
		return err
	}
	if !ownerOnly(observed, sid) {
		return ErrNotPrivate
	}
	return nil
}

// EnsureDir creates a protected account-only directory or tightens an existing
// directory after confirming ownership and rejecting reparse points.
func EnsureDir(path string) error {
	sid, sd, err := privateDescriptor(true)
	if err != nil {
		return err
	}
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	err = windows.CreateDirectory(name, attributes(sd))
	runtime.KeepAlive(sd)
	if err != nil && !errors.Is(err, windows.ERROR_ALREADY_EXISTS) {
		return err
	}
	h, err := windows.CreateFile(name, windows.READ_CONTROL|windows.WRITE_DAC|windows.FILE_READ_ATTRIBUTES, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE, nil, windows.OPEN_EXISTING, windows.FILE_FLAG_BACKUP_SEMANTICS|windows.FILE_FLAG_OPEN_REPARSE_POINT, 0)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(h)
	return settle(h, true, sid, sd, true)
}

// OpenFile securely creates an account-only file or verifies the existing
// descriptor before returning it. Repair is reserved for non-appending state
// and lock files; appending to a previously shared object must be refused
// because existing readable handles cannot be revoked by changing its DACL.
func OpenFile(path string, flags int, repair bool) (*os.File, error) {
	if flags&os.O_APPEND != 0 && repair {
		return nil, fmt.Errorf("cannot repair permissions on an append destination: %w", ErrNotPrivate)
	}
	sid, sd, err := privateDescriptor(false)
	if err != nil {
		return nil, err
	}
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return nil, err
	}
	access := uint32(windows.READ_CONTROL | windows.FILE_READ_ATTRIBUTES | windows.SYNCHRONIZE)
	switch flags & (os.O_WRONLY | os.O_RDWR) {
	case os.O_WRONLY:
		access |= windows.GENERIC_WRITE
	case os.O_RDWR:
		access |= windows.GENERIC_READ | windows.GENERIC_WRITE
	default:
		access |= windows.GENERIC_READ
	}
	if flags&os.O_APPEND != 0 {
		access &^= windows.GENERIC_WRITE
		access |= windows.FILE_APPEND_DATA | windows.FILE_WRITE_ATTRIBUTES | windows.FILE_WRITE_EA | windows.STANDARD_RIGHTS_WRITE
	}
	if repair {
		access |= windows.WRITE_DAC
	}
	creation := uint32(windows.OPEN_EXISTING)
	if flags&os.O_CREATE != 0 {
		creation = windows.OPEN_ALWAYS
		if flags&os.O_EXCL != 0 {
			creation = windows.CREATE_NEW
		}
	}
	// No share-delete while using the validated object, and never follow a
	// final-component junction/symlink.
	h, err := windows.CreateFile(name, access, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE, attributes(sd), creation, windows.FILE_ATTRIBUTE_NORMAL|windows.FILE_FLAG_OPEN_REPARSE_POINT, 0)
	runtime.KeepAlive(sd)
	if err != nil {
		return nil, &os.PathError{Op: "open private file", Path: path, Err: err}
	}
	if err := settle(h, false, sid, sd, repair); err != nil {
		_ = windows.CloseHandle(h)
		return nil, &os.PathError{Op: "validate private file", Path: path, Err: err}
	}
	f := os.NewFile(uintptr(h), path)
	if f == nil {
		_ = windows.CloseHandle(h)
		return nil, os.ErrInvalid
	}
	if flags&os.O_TRUNC != 0 {
		if err := f.Truncate(0); err != nil {
			_ = f.Close()
			return nil, err
		}
	}
	return f, nil
}

// CreateTemp creates a unique protected file rather than depending on inherited ACLs.
func CreateTemp(dir, pattern string) (*os.File, error) {
	if strings.ContainsAny(pattern, `/\`) {
		return nil, os.ErrInvalid
	}
	for range 8 {
		var random [16]byte
		if _, err := rand.Read(random[:]); err != nil {
			return nil, err
		}
		name := hex.EncodeToString(random[:])
		if i := strings.LastIndexByte(pattern, '*'); i >= 0 {
			name = pattern[:i] + name + pattern[i+1:]
		} else {
			name = pattern + name
		}
		f, err := OpenFile(filepath.Join(dir, name), os.O_RDWR|os.O_CREATE|os.O_EXCL, false)
		if !os.IsExist(err) {
			return f, err
		}
	}
	return nil, os.ErrExist
}
