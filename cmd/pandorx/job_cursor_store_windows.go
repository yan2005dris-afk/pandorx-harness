//go:build windows

package main

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

const cursorWindowsFileAllAccess = 0x001f01ff

func createCursorDirectory(path string) error {
	sid, err := jobCursorUserSID()
	if err != nil {
		return err
	}
	sd, err := newJobCursorSecurityDescriptor(sid, true)
	if err != nil {
		return err
	}
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	return windows.CreateDirectory(name, jobCursorSecurityAttributes(sd))
}

func createCursorTemp(dir string) (*os.File, error) {
	sid, err := jobCursorUserSID()
	if err != nil {
		return nil, err
	}
	sd, err := newJobCursorSecurityDescriptor(sid, false)
	if err != nil {
		return nil, err
	}
	var nonce [16]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return nil, fmt.Errorf("generate temporary cursor name: %w", err)
	}
	path := filepath.Join(dir, ".cursor-"+hex.EncodeToString(nonce[:]))
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return nil, err
	}
	handle, err := windows.CreateFile(name, windows.GENERIC_WRITE, 0, jobCursorSecurityAttributes(sd), windows.CREATE_NEW, windows.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		return nil, err
	}
	file := os.NewFile(uintptr(handle), path)
	if file == nil {
		_ = windows.CloseHandle(handle)
		return nil, fmt.Errorf("wrap temporary cursor handle")
	}
	return file, nil
}

func secureCursorTemp(file *os.File) error {
	info, err := os.Lstat(file.Name())
	if err != nil {
		return err
	}
	handleInfo, err := file.Stat()
	if err != nil {
		return err
	}
	if !os.SameFile(info, handleInfo) {
		return fmt.Errorf("temporary cursor path changed during creation")
	}
	return verifyCursorPath(file.Name(), info, false, 0o600)
}

func replaceCursorFile(source, target string) error {
	from, err := windows.UTF16PtrFromString(source)
	if err != nil {
		return err
	}
	to, err := windows.UTF16PtrFromString(target)
	if err != nil {
		return err
	}
	result, _, callErr := replaceFileW.Call(
		uintptr(unsafe.Pointer(to)),
		uintptr(unsafe.Pointer(from)),
		0,
		0,
		0,
		0,
	)
	if result != 0 {
		return nil
	}
	if !errors.Is(callErr, windows.ERROR_FILE_NOT_FOUND) {
		return callErr
	}
	const moveFileReplaceExisting = 0x1
	const moveFileWriteThrough = 0x8
	return windows.MoveFileEx(from, to, moveFileReplaceExisting|moveFileWriteThrough)
}

var replaceFileW = windows.NewLazySystemDLL("kernel32.dll").NewProc("ReplaceFileW")

func readCursorFile(path string) (data []byte, err error) {
	dirHandle, _, err := openVerifiedCursorPath(filepath.Dir(path), true)
	if err != nil {
		return nil, err
	}
	defer func() {
		if closeErr := windows.CloseHandle(dirHandle); err == nil {
			err = closeErr
		}
	}()
	handle, info, err := openVerifiedCursorPath(path, false)
	if err != nil {
		return nil, err
	}
	defer func() {
		if closeErr := windows.CloseHandle(handle); err == nil {
			err = closeErr
		}
	}()
	size := uint64(info.FileSizeHigh)<<32 | uint64(info.FileSizeLow)
	if size < 2 || size > 21 {
		return nil, fmt.Errorf("invalid cursor file size %d", size)
	}
	data = make([]byte, int(size))
	var read uint32
	if err = windows.ReadFile(handle, data, &read, nil); err != nil {
		return nil, err
	}
	if uint64(read) != size {
		return nil, fmt.Errorf("incomplete durable job cursor read")
	}
	return data, nil
}

func openVerifiedCursorPath(path string, directory bool) (handle windows.Handle, info windows.ByHandleFileInformation, err error) {
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return 0, info, err
	}
	flags := uint32(windows.FILE_FLAG_OPEN_REPARSE_POINT)
	if directory {
		flags |= windows.FILE_FLAG_BACKUP_SEMANTICS
	}
	for attempt := 0; ; attempt++ {
		handle, err = windows.CreateFile(name, windows.GENERIC_READ, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE, nil, windows.OPEN_EXISTING, flags, 0)
		if err == nil {
			break
		}
		if directory || !errors.Is(err, windows.ERROR_SHARING_VIOLATION) || attempt >= 99 {
			return 0, info, err
		}
		time.Sleep(time.Millisecond)
	}
	valid := false
	defer func() {
		if !valid {
			_ = windows.CloseHandle(handle)
		}
	}()
	if err = windows.GetFileInformationByHandle(handle, &info); err != nil {
		return 0, info, err
	}
	if info.FileAttributes&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 || (info.FileAttributes&windows.FILE_ATTRIBUTE_DIRECTORY != 0) != directory {
		return 0, info, fmt.Errorf("cursor path has an unsafe file type")
	}
	sd, err := windows.GetSecurityInfo(handle, windows.SE_FILE_OBJECT, windows.OWNER_SECURITY_INFORMATION|windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		return 0, info, fmt.Errorf("inspect cursor owner and DACL: %w", err)
	}
	sid, err := jobCursorUserSID()
	if err != nil {
		return 0, info, err
	}
	if err := validateJobCursorSecurityDescriptor(sd, sid, directory); err != nil {
		return 0, info, err
	}
	valid = true
	return handle, info, nil
}

func syncCursorDirectory(string) error {
	return nil
}

func verifyCursorPath(path string, info os.FileInfo, directory bool, _ os.FileMode) error {
	if info.Mode()&os.ModeSymlink != 0 || (directory && !info.IsDir()) || (!directory && !info.Mode().IsRegular()) {
		return fmt.Errorf("cursor path has an unsafe file type")
	}
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	attributes, err := windows.GetFileAttributes(name)
	if err != nil {
		return fmt.Errorf("inspect cursor file attributes: %w", err)
	}
	if attributes&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
		return fmt.Errorf("cursor path is a reparse point")
	}
	if (attributes&windows.FILE_ATTRIBUTE_DIRECTORY != 0) != directory {
		return fmt.Errorf("cursor path has an unexpected directory attribute")
	}
	sid, err := jobCursorUserSID()
	if err != nil {
		return err
	}
	sd, err := windows.GetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.OWNER_SECURITY_INFORMATION|windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		return fmt.Errorf("inspect cursor owner and DACL: %w", err)
	}
	return validateJobCursorSecurityDescriptor(sd, sid, directory)
}

func jobCursorUserSID() (*windows.SID, error) {
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return nil, fmt.Errorf("get current account SID: %w", err)
	}
	if user == nil || user.User.Sid == nil {
		return nil, fmt.Errorf("current account SID is unavailable")
	}
	return user.User.Sid, nil
}

func newJobCursorSecurityDescriptor(sid *windows.SID, directory bool) (*windows.SECURITY_DESCRIPTOR, error) {
	if sid == nil {
		return nil, fmt.Errorf("cursor security descriptor requires an account SID")
	}
	inherit := ""
	if directory {
		inherit = "OICI"
	}
	sidString := sid.String()
	sd, err := windows.SecurityDescriptorFromString(fmt.Sprintf("O:%sD:P(A;%s;FA;;;%s)", sidString, inherit, sidString))
	if err != nil {
		return nil, fmt.Errorf("build cursor security descriptor: %w", err)
	}
	return sd, nil
}

func jobCursorSecurityAttributes(sd *windows.SECURITY_DESCRIPTOR) *windows.SecurityAttributes {
	return &windows.SecurityAttributes{
		Length:             uint32(unsafe.Sizeof(windows.SecurityAttributes{})),
		SecurityDescriptor: sd,
	}
}

func validateJobCursorSecurityDescriptor(sd *windows.SECURITY_DESCRIPTOR, expectedSID *windows.SID, directory bool) error {
	if sd == nil || !sd.IsValid() || expectedSID == nil {
		return fmt.Errorf("cursor security descriptor is unavailable or invalid")
	}
	owner, ownerDefaulted, err := sd.Owner()
	if err != nil || ownerDefaulted || owner == nil || !owner.Equals(expectedSID) {
		return fmt.Errorf("cursor owner does not match the current account")
	}
	control, _, err := sd.Control()
	if err != nil || control&windows.SE_DACL_PROTECTED == 0 {
		return fmt.Errorf("cursor DACL is not explicitly protected")
	}
	dacl, daclDefaulted, err := sd.DACL()
	if err != nil || daclDefaulted || dacl == nil || dacl.AceCount != 1 {
		return fmt.Errorf("cursor DACL is missing, defaulted, or has unexpected entries")
	}
	var ace *windows.ACCESS_ALLOWED_ACE
	if err := windows.GetAce(dacl, 0, &ace); err != nil {
		return fmt.Errorf("inspect cursor DACL entry: %w", err)
	}
	expectedFlags := uint8(0)
	if directory {
		expectedFlags = windows.OBJECT_INHERIT_ACE | windows.CONTAINER_INHERIT_ACE
	}
	if ace.Header.AceType != windows.ACCESS_ALLOWED_ACE_TYPE || ace.Header.AceFlags != expectedFlags || ace.Mask != cursorWindowsFileAllAccess {
		return fmt.Errorf("cursor DACL entry has unexpected type, inheritance, or rights")
	}
	aceSID := (*windows.SID)(unsafe.Pointer(&ace.SidStart))
	if !aceSID.Equals(expectedSID) {
		return fmt.Errorf("cursor DACL grants access to an unexpected account")
	}
	return nil
}
