//go:build windows

package localcredential

import (
	"context"
	"errors"
	"fmt"
	"syscall"
	"unsafe"
)

const (
	credentialTypeGeneric         = 1
	credentialPersistLocalMachine = 2
	credentialTargetPrefix        = "gmeter:"
)

var (
	advapi32      = syscall.NewLazyDLL("advapi32.dll")
	credReadW     = advapi32.NewProc("CredReadW")
	credWriteW    = advapi32.NewProc("CredWriteW")
	credDeleteW   = advapi32.NewProc("CredDeleteW")
	credFree      = advapi32.NewProc("CredFree")
)

type winCredential struct {
	Flags              uint32
	Type               uint32
	TargetName         *uint16
	Comment            *uint16
	LastWritten        syscall.Filetime
	CredentialBlobSize uint32
	CredentialBlob     *byte
	Persist            uint32
	AttributeCount     uint32
	Attributes         uintptr
	TargetAlias        *uint16
	UserName           *uint16
}

type systemStore struct{}

// NewSystemStore returns the Windows Credential Manager backend.
func NewSystemStore() Store {
	return systemStore{}
}

func (systemStore) Lookup(ctx context.Context, name string) (string, error) {
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return "", err
		}
	}
	if err := validateName(name); err != nil {
		return "", err
	}
	target, err := syscall.UTF16PtrFromString(credentialTargetPrefix + name)
	if err != nil {
		return "", fmt.Errorf("%w: %v", ErrUnavailable, err)
	}

	var credential *winCredential
	result, _, callErr := credReadW.Call(
		uintptr(unsafe.Pointer(target)),
		uintptr(credentialTypeGeneric),
		0,
		uintptr(unsafe.Pointer(&credential)),
	)
	if result == 0 {
		if errors.Is(callErr, syscall.ERROR_NOT_FOUND) {
			return "", fmt.Errorf("%w: %s", ErrNotFound, name)
		}
		return "", fmt.Errorf("%w: %v", ErrUnavailable, callErr)
	}
	defer credFree.Call(uintptr(unsafe.Pointer(credential)))

	if credential.CredentialBlobSize == 0 || credential.CredentialBlob == nil {
		return "", fmt.Errorf("%w: %s", ErrNotFound, name)
	}
	blob := unsafe.Slice(credential.CredentialBlob, credential.CredentialBlobSize)
	return string(blob), nil
}

func (systemStore) Set(name, value string) error {
	if err := validateName(name); err != nil {
		return err
	}
	if value == "" {
		return ErrEmptyValue
	}
	blob := []byte(value)
	if uint64(len(blob)) > uint64(^uint32(0)) {
		return fmt.Errorf("%w: value is too long", ErrUnavailable)
	}
	target, err := syscall.UTF16PtrFromString(credentialTargetPrefix + name)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	userName, err := syscall.UTF16PtrFromString("gmeter")
	if err != nil {
		return fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	credential := winCredential{
		Type:               credentialTypeGeneric,
		TargetName:         target,
		CredentialBlobSize: uint32(len(blob)),
		CredentialBlob:     &blob[0],
		Persist:            credentialPersistLocalMachine,
		UserName:           userName,
	}
	result, _, callErr := credWriteW.Call(uintptr(unsafe.Pointer(&credential)), 0)
	if result == 0 {
		return fmt.Errorf("%w: %v", ErrUnavailable, callErr)
	}
	return nil
}

func (systemStore) Delete(name string) error {
	if err := validateName(name); err != nil {
		return err
	}
	target, err := syscall.UTF16PtrFromString(credentialTargetPrefix + name)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	result, _, callErr := credDeleteW.Call(
		uintptr(unsafe.Pointer(target)),
		uintptr(credentialTypeGeneric),
		0,
	)
	if result == 0 {
		if errors.Is(callErr, syscall.ERROR_NOT_FOUND) {
			return fmt.Errorf("%w: %s", ErrNotFound, name)
		}
		return fmt.Errorf("%w: %v", ErrUnavailable, callErr)
	}
	return nil
}

func validateName(name string) error {
	if name == "" {
		return ErrEmptyName
	}
	return nil
}
