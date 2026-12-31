//go:build windows

package winsec

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"agyswitch/internal/apperr"
	"golang.org/x/sys/windows"
)

func TestDPAPIRoundTrip(t *testing.T) {
	tests := []struct {
		name  string
		plain []byte
	}{
		{"binary", []byte("UTF-8 凭据\x00\xff\r\n")},
		{"empty", nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			enc, err := Protect(tt.plain)
			if err != nil {
				t.Fatal(err)
			}
			if len(enc) == 0 || bytes.Equal(enc, tt.plain) {
				t.Fatal("Protect returned no ciphertext")
			}
			got, err := Unprotect(enc)
			if err != nil || !bytes.Equal(got, tt.plain) {
				t.Fatalf("Unprotect() = %x, %v, want %x", got, err, tt.plain)
			}
		})
	}
}

func TestUnprotectInvalidBlob(t *testing.T) {
	got, err := Unprotect([]byte("invalid DPAPI data"))
	if got != nil || err == nil {
		t.Fatalf("Unprotect() = %x, %v; want nil, error", got, err)
	}
	if strings.Contains(err.Error(), "CryptUnprotectData") || regexp.MustCompile(`错误码\s*[0-9]+`).MatchString(err.Error()) {
		t.Fatalf("Unprotect() leaked raw Win32 details: %q", err.Error())
	}
	if !strings.Contains(err.Error(), "无法解密本地档案") {
		t.Fatalf("Unprotect() = %q; want localized Chinese recovery message", err.Error())
	}
	var appErr *apperr.Error
	if !errors.As(err, &appErr) || appErr.Op != "CryptUnprotectData" || !appErr.HasCode {
		t.Fatalf("Unprotect() typed error metadata = %+v, want Op=CryptUnprotectData with error code", appErr)
	}
}

func temporaryTarget(t *testing.T) string {
	t.Helper()
	target := fmt.Sprintf("agy-switch-test:%d:%d:凭据", os.Getpid(), time.Now().UnixNano())
	t.Cleanup(func() {
		if err := CredDelete(target); err != nil {
			t.Errorf("delete temporary credential: %v", err)
		}
	})
	return target
}

func TestCredentialRoundTrip(t *testing.T) {
	tests := []struct {
		name string
		blob []byte
	}{
		{"UTF-8 and raw bytes", []byte("测试凭据\x00\xff\n")},
		{"empty", nil},
		{"maximum length", bytes.Repeat([]byte{0xa5}, MaxBlob)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			target := temporaryTarget(t)
			before := time.Now().Add(-time.Second)
			if err := CredWrite(target, "临时用户", tt.blob); err != nil {
				t.Fatal(err)
			}
			blob, written, found, err := CredReadAt(target)
			if err != nil || !found || blob == nil || !bytes.Equal(blob, tt.blob) {
				t.Fatalf("CredReadAt() = %x, %v, %t, %v, want %x", blob, written, found, err, tt.blob)
			}
			if written.Before(before) || written.After(time.Now().Add(time.Second)) {
				t.Fatalf("credential write time %v is outside the write window", written)
			}
			if err := CredDelete(target); err != nil {
				t.Fatal(err)
			}
			blob, written, found, err = CredReadAt(target)
			if blob != nil || !written.IsZero() || found || err != nil {
				t.Fatalf("CredReadAt() after delete = %x, %v, %t, %v", blob, written, found, err)
			}
			if err := CredDelete(target); err != nil {
				t.Fatalf("CredDelete() on missing credential: %v", err)
			}
		})
	}
}

func TestCredentialBlobTooLarge(t *testing.T) {
	target := temporaryTarget(t)
	err := CredWrite(target, "临时用户", make([]byte, MaxBlob+1))
	if err == nil || err.Error() != "凭据长度 2561 字节，超过 Windows 单条凭据上限 2560 字节" {
		t.Fatalf("CredWrite() with oversized credential = %v", err)
	}
	blob, written, found, err := CredReadAt(target)
	if blob != nil || !written.IsZero() || found || err != nil {
		t.Fatalf("CredReadAt() after oversized write = %x, %v, %t, %v", blob, written, found, err)
	}
}

func TestFiletimeToTime(t *testing.T) {
	const unixEpoch = 116_444_736_000_000_000
	tests := []struct {
		name  string
		ticks uint64
		want  time.Time
	}{
		{"underflow", unixEpoch - 1, time.Unix(0, 0)},
		{"epoch", unixEpoch, time.Unix(0, 0)},
		{"fractional seconds", unixEpoch + 17_000_123_454_321_987, time.Unix(1_700_012_345, 432_198_700)},
		{"Rust saturation", ^uint64(0), time.Unix(18_446_744_073, 709_551_615)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ft := windows.Filetime{LowDateTime: uint32(tt.ticks), HighDateTime: uint32(tt.ticks >> 32)}
			if got := filetimeToTime(ft); !got.Equal(tt.want) {
				t.Fatalf("filetimeToTime(%d) = %v, want %v", tt.ticks, got, tt.want)
			}
		})
	}
}

func TestIsElevated(t *testing.T) {
	got, err := IsElevated()
	if want := windows.GetCurrentProcessToken().IsElevated(); err != nil || got != want {
		t.Fatalf("IsElevated() = %t, %v, want %t", got, err, want)
	}
}

func TestIntegrityLevel(t *testing.T) {
	level, err := IntegrityLevel()
	if err != nil {
		t.Fatal(err)
	}
	if level >= 0x8000 {
		t.Fatalf("IntegrityLevel() returned a RID outside the integrity range: %#x", level)
	}
	t.Logf("process integrity RID = %#x", level)
}
