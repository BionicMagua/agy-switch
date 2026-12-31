//go:build windows

package winsec

import (
	"errors"
	"fmt"
	"math"
	"time"
	"unicode/utf16"
	"unsafe"

	"agyswitch/internal/apperr"
	"golang.org/x/sys/windows"
)

const (
	MaxBlob                = 2560
	IntegrityMedium uint32 = 0x2000
)

const (
	credTypeGeneric         = 1
	credPersistLocalMachine = 2
)

var (
	advapi32    = windows.NewLazySystemDLL("advapi32.dll")
	credReadW   = advapi32.NewProc("CredReadW")
	credWriteW  = advapi32.NewProc("CredWriteW")
	credDeleteW = advapi32.NewProc("CredDeleteW")
	credFree    = advapi32.NewProc("CredFree")
)

// credential mirrors the native CREDENTIALW layout on both 32- and 64-bit Windows.
type credential struct {
	Flags              uint32
	Type               uint32
	TargetName         *uint16
	Comment            *uint16
	LastWritten        windows.Filetime
	CredentialBlobSize uint32
	CredentialBlob     *byte
	Persist            uint32
	AttributeCount     uint32
	Attributes         unsafe.Pointer
	TargetAlias        *uint16
	UserName           *uint16
}

func wide(value string) *uint16 {
	encoded := append(utf16.Encode([]rune(value)), 0)
	return &encoded[0]
}

func Protect(plain []byte) ([]byte, error) {
	input := dpapiInput(plain)
	var output windows.DataBlob
	if err := windows.CryptProtectData(&input, nil, nil, 0, nil, 0, &output); err != nil {
		return nil, apperr.Win32(apperr.KindDPAPIProtect, "CryptProtectData", err)
	}
	return copyDPAPIOutput(output), nil
}

func Unprotect(enc []byte) ([]byte, error) {
	input := dpapiInput(enc)
	var output windows.DataBlob
	if err := windows.CryptUnprotectData(&input, nil, nil, 0, nil, 0, &output); err != nil {
		return nil, apperr.Win32(apperr.KindDPAPIUnprotect, "CryptUnprotectData", err)
	}
	return copyDPAPIOutput(output), nil
}

func dpapiInput(data []byte) windows.DataBlob {
	if len(data) == 0 {
		// DPAPI requires a non-null data pointer even for a zero-length blob.
		return windows.DataBlob{Data: new(byte)}
	}
	return windows.DataBlob{Size: uint32(len(data)), Data: unsafe.SliceData(data)}
}

func copyDPAPIOutput(output windows.DataBlob) []byte {
	defer windows.LocalFree(windows.Handle(unsafe.Pointer(output.Data)))
	result := make([]byte, output.Size)
	copy(result, unsafe.Slice(output.Data, output.Size))
	return result
}

func CredReadAt(target string) (blob []byte, lastWritten time.Time, found bool, err error) {
	var cred *credential
	ok, _, callErr := credReadW.Call(uintptr(unsafe.Pointer(wide(target))), credTypeGeneric, 0, uintptr(unsafe.Pointer(&cred)))
	if uint32(ok) == 0 {
		if callErr == windows.ERROR_NOT_FOUND {
			return nil, time.Time{}, false, nil
		}
		return nil, time.Time{}, false, apperr.Win32(apperr.KindCredRead, "CredReadW", callErr)
	}
	defer credFree.Call(uintptr(unsafe.Pointer(cred)))

	blob = []byte{}
	if cred.CredentialBlob != nil && cred.CredentialBlobSize != 0 {
		blob = make([]byte, cred.CredentialBlobSize)
		copy(blob, unsafe.Slice(cred.CredentialBlob, cred.CredentialBlobSize))
	}
	return blob, filetimeToTime(cred.LastWritten), true, nil
}

func filetimeToTime(ft windows.Filetime) time.Time {
	const unixEpoch = 116_444_736_000_000_000
	ticks := uint64(ft.HighDateTime)<<32 | uint64(ft.LowDateTime)
	if ticks < unixEpoch {
		return time.Unix(0, 0).UTC()
	}

	// Match the Rust conversion's saturating multiplication into nanoseconds.
	ticks -= unixEpoch
	nanoseconds := uint64(math.MaxUint64)
	if ticks <= math.MaxUint64/100 {
		nanoseconds = ticks * 100
	}
	return time.Unix(int64(nanoseconds/1e9), int64(nanoseconds%1e9)).UTC()
}

func CredWrite(target, user string, blob []byte) error {
	if len(blob) > MaxBlob {
		return fmt.Errorf("凭据长度 %d 字节，超过 Windows 单条凭据上限 2560 字节", len(blob))
	}
	cred := credential{
		Type:               credTypeGeneric,
		TargetName:         wide(target),
		UserName:           wide(user),
		CredentialBlobSize: uint32(len(blob)),
		CredentialBlob:     unsafe.SliceData(blob),
		Persist:            credPersistLocalMachine,
	}
	ok, _, err := credWriteW.Call(uintptr(unsafe.Pointer(&cred)), 0)
	if uint32(ok) == 0 {
		return apperr.Win32(apperr.KindCredWrite, "CredWriteW", err)
	}
	return nil
}

func CredDelete(target string) error {
	ok, _, err := credDeleteW.Call(uintptr(unsafe.Pointer(wide(target))), credTypeGeneric, 0)
	if uint32(ok) == 0 && err != windows.ERROR_NOT_FOUND {
		return apperr.Win32(apperr.KindCredDelete, "CredDeleteW", err)
	}
	return nil
}

func IsElevated() (bool, error) {
	var token windows.Token
	if err := windows.OpenProcessToken(windows.CurrentProcess(), windows.TOKEN_QUERY, &token); err != nil {
		return false, apperr.Win32(apperr.KindProcessPrivilege, "OpenProcessToken", err)
	}
	defer token.Close()

	var elevation, returned uint32
	if err := windows.GetTokenInformation(token, windows.TokenElevation, (*byte)(unsafe.Pointer(&elevation)), uint32(unsafe.Sizeof(elevation)), &returned); err != nil {
		return false, apperr.Win32(apperr.KindProcessPrivilege, "GetTokenInformation", err)
	}
	return elevation != 0, nil
}

func IntegrityLevel() (uint32, error) {
	var token windows.Token
	if err := windows.OpenProcessToken(windows.CurrentProcess(), windows.TOKEN_QUERY, &token); err != nil {
		return 0, apperr.Win32(apperr.KindProcessIntegrity, "OpenProcessToken", err)
	}
	defer token.Close()

	var needed uint32
	if err := windows.GetTokenInformation(token, windows.TokenIntegrityLevel, nil, 0, &needed); err != windows.ERROR_INSUFFICIENT_BUFFER {
		return 0, apperr.Win32(apperr.KindProcessIntegrity, "GetTokenInformation", err)
	}
	// Use pointer-sized words to align TOKEN_MANDATORY_LABEL and its SID pointer.
	wordSize := uint32(unsafe.Sizeof(uintptr(0)))
	buffer := make([]uintptr, (needed+wordSize-1)/wordSize)
	if err := windows.GetTokenInformation(token, windows.TokenIntegrityLevel, (*byte)(unsafe.Pointer(&buffer[0])), needed, &needed); err != nil {
		return 0, apperr.Win32(apperr.KindProcessIntegrity, "GetTokenInformation", err)
	}
	label := (*windows.Tokenmandatorylabel)(unsafe.Pointer(&buffer[0]))
	if count := label.Label.Sid.SubAuthorityCount(); count != 0 {
		return label.Label.Sid.SubAuthority(uint32(count - 1)), nil
	}
	return 0, errors.New("进程完整性 SID 无效")
}

func ShowError(msg string) {
	windows.MessageBox(0, wide(msg), wide("AGY Switch 启动错误"), windows.MB_OK|windows.MB_ICONERROR)
}
