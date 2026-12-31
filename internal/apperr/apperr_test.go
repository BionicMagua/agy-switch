package apperr

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"regexp"
	"strings"
	"syscall"
	"testing"
)

var (
	rawWin32Names = []string{
		"CryptProtectData",
		"CryptUnprotectData",
		"CredReadW",
		"CredWriteW",
		"CredDeleteW",
		"ProcessIdToSessionId",
		"CreateToolhelp32Snapshot",
		"Process32First",
		"Process32Next",
		"OpenProcessToken",
		"GetTokenInformation",
	}
	numericCodeRe = regexp.MustCompile(`错误码\s*[0-9]+|\([0-9]+\)|code=[0-9]+`)
)

func assertSafeUserMessage(t *testing.T, msg string) {
	t.Helper()
	if strings.TrimSpace(msg) == "" {
		t.Fatal("user message must not be empty")
	}
	for _, api := range rawWin32Names {
		if strings.Contains(msg, api) {
			t.Errorf("user message leaked Win32 API %q: %s", api, msg)
		}
	}
	if numericCodeRe.MatchString(msg) {
		t.Errorf("user message leaked numeric error code: %s", msg)
	}
	for _, forbidden := range []string{
		"stream did not contain valid UTF-8",
		"unknown variant",
		"invalid character",
		"permission denied",
		"access is denied",
		"no such file or directory",
		`C:\Users\`,
		`c:\users\`,
	} {
		if strings.Contains(strings.ToLower(msg), strings.ToLower(forbidden)) {
			t.Errorf("user message leaked %q: %s", forbidden, msg)
		}
	}
}

func TestWin32ErrorsTranslateAndPreserveDiagnostics(t *testing.T) {
	cases := []struct {
		kind Kind
		api  string
		err  error
		code uint32
	}{
		{KindDPAPIProtect, "CryptProtectData", syscall.Errno(13), 13},
		{KindDPAPIUnprotect, "CryptUnprotectData", syscall.Errno(87), 87},
		{KindCredRead, "CredReadW", syscall.Errno(5), 5},
		{KindCredWrite, "CredWriteW", syscall.Errno(1168), 1168},
		{KindCredDelete, "CredDeleteW", syscall.Errno(5), 5},
		{KindProcessEnum, "ProcessIdToSessionId", syscall.Errno(5), 5},
		{KindProcessEnum, "CreateToolhelp32Snapshot", syscall.Errno(8), 8},
		{KindProcessEnum, "Process32First", syscall.Errno(24), 24},
		{KindProcessEnum, "Process32Next", syscall.Errno(24), 24},
		{KindProcessPrivilege, "OpenProcessToken", syscall.Errno(5), 5},
		{KindProcessIntegrity, "GetTokenInformation", syscall.Errno(122), 122},
	}

	for _, tc := range cases {
		t.Run(tc.api, func(t *testing.T) {
			err := Win32(tc.kind, tc.api, tc.err)
			assertSafeUserMessage(t, err.Error())

			var appErr *Error
			if !errors.As(err, &appErr) {
				t.Fatalf("errors.As failed for %v", err)
			}
			if appErr.Kind != tc.kind || appErr.Op != tc.api || !appErr.HasCode || appErr.Code != tc.code {
				t.Fatalf("unexpected Error metadata: %+v", appErr)
			}
			if !errors.Is(err, tc.err) {
				t.Fatalf("errors.Is(%v, %v) = false", err, tc.err)
			}

			var loggedCtx, loggedDetail string
			translated := LogAndTranslate(func(ctx, detail string) {
				loggedCtx, loggedDetail = ctx, detail
			}, "test_cmd", err)
			assertSafeUserMessage(t, translated.Error())
			if loggedCtx != "test_cmd" {
				t.Fatalf("logged context = %q, want test_cmd", loggedCtx)
			}
			if !strings.Contains(loggedDetail, tc.api) || !strings.Contains(loggedDetail, fmt.Sprintf("code=%d", tc.code)) {
				t.Fatalf("diagnostic %q missing API %q or code=%d", loggedDetail, tc.api, tc.code)
			}
		})
	}
}

func TestLaunchConfigProfileCoreAndBridgeErrors(t *testing.T) {
	var syntaxErr *json.SyntaxError
	_ = json.Unmarshal([]byte("{bad"), &syntaxErr)
	rawJSONErr := json.Unmarshal([]byte("{bad"), new(map[string]any))

	permErr := &os.PathError{Op: "open", Path: `C:\Users\Alice\AppData\Local\agy-switch\profiles\work.bin`, Err: os.ErrPermission}
	notExistErr := &os.PathError{Op: "open", Path: `C:\Users\Alice\AppData\Local\agy-switch\profiles\missing.bin`, Err: os.ErrNotExist}
	busyErr := &os.PathError{Op: "rename", Path: `C:\Users\Alice\AppData\Local\agy-switch\launch.json`, Err: syscall.Errno(winErrSharingViolation)}
	diskFullErr := &os.PathError{Op: "write", Path: `C:\Users\Alice\AppData\Roaming\gcloud\application_default_credentials.json`, Err: syscall.Errno(winErrDiskFull)}

	tests := []struct {
		name     string
		err      error
		wantIs   error
		wantSub  string
		wantDiag string
	}{
		{
			name:     "invalid cli policy",
			err:      InvalidCliPolicy("weird"),
			wantIs:   ErrInvalidCliPolicy,
			wantSub:  "CLI",
			wantDiag: `invalid cliPolicy="weird"`,
		},
		{
			name:     "launch config utf8",
			err:      LaunchConfigUTF8(),
			wantIs:   ErrInvalidUTF8,
			wantSub:  "launch.json",
			wantDiag: "invalid UTF-8",
		},
		{
			name:     "launch config read permission",
			err:      LaunchConfigRead(permErr),
			wantIs:   os.ErrPermission,
			wantSub:  "权限",
			wantDiag: "launchconfig.ReadAt",
		},
		{
			name:     "launch config write busy",
			err:      LaunchConfigWrite(busyErr),
			wantIs:   syscall.Errno(winErrSharingViolation),
			wantSub:  "保存启动设置失败: ",
			wantDiag: "code=32",
		},
		{
			name:     "profile read missing",
			err:      ProfileRead(notExistErr),
			wantIs:   os.ErrNotExist,
			wantSub:  "读取档案失败: ",
			wantDiag: "profiles.loadFile",
		},
		{
			name:     "profile decode json error",
			err:      ProfileDecode(rawJSONErr),
			wantIs:   ErrProfileCorrupt,
			wantSub:  "档案损坏",
			wantDiag: "invalid character",
		},
		{
			name:     "profile write permission",
			err:      ProfileWrite(permErr),
			wantIs:   os.ErrPermission,
			wantSub:  "保存档案失败: ",
			wantDiag: "profiles.Store",
		},
		{
			name:     "profile list permission",
			err:      ProfileList(permErr),
			wantIs:   os.ErrPermission,
			wantSub:  "读取档案列表失败: ",
			wantDiag: "profiles.ReadAll",
		},
		{
			name:     "profile delete busy",
			err:      ProfileDelete(busyErr),
			wantIs:   syscall.Errno(winErrSharingViolation),
			wantSub:  "删除档案失败: ",
			wantDiag: "code=32",
		},
		{
			name:     "active write permission",
			err:      ActiveWrite(permErr),
			wantIs:   os.ErrPermission,
			wantSub:  "保存当前档案状态失败: ",
			wantDiag: "profiles.SetActive",
		},
		{
			name:     "adc write disk full",
			err:      ADCWrite(diskFullErr),
			wantIs:   syscall.Errno(winErrDiskFull),
			wantSub:  "磁盘空间不足",
			wantDiag: "code=112",
		},
		{
			name:     "app not found hides user path",
			err:      AppNotFound(`C:\Users\Alice\AppData\Local\Programs\antigravity\Antigravity.exe`),
			wantIs:   ErrAppNotFound,
			wantSub:  "未找到 Antigravity",
			wantDiag: `C:\Users\Alice\`,
		},
		{
			name:     "credentials remain",
			err:      CredentialsRemain(),
			wantIs:   ErrCredentialsRemain,
			wantSub:  "本地凭据未能清除，Antigravity 未重启",
			wantDiag: "core.LoginNew",
		},
		{
			name:     "invalid args json",
			err:      InvalidArgs("save_profile", rawJSONErr),
			wantIs:   ErrInvalidArgs,
			wantSub:  "save_profile 参数无效",
			wantDiag: "invalid character",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			assertSafeUserMessage(t, tc.err.Error())
			if !strings.Contains(tc.err.Error(), tc.wantSub) {
				t.Errorf("err.Error() = %q, want substring %q", tc.err.Error(), tc.wantSub)
			}
			if strings.Contains(tc.err.Error(), "Alice") {
				t.Errorf("username leaked into error message: %s", tc.err.Error())
			}
			if tc.wantIs != nil && !errors.Is(tc.err, tc.wantIs) {
				t.Errorf("errors.Is(%v, %v) = false", tc.err, tc.wantIs)
			}
			var logged string
			translated := LogAndTranslate(func(_, detail string) { logged = detail }, tc.name, tc.err)
			assertSafeUserMessage(t, translated.Error())
			if strings.Contains(translated.Error(), "Alice") {
				t.Errorf("username leaked into translated message: %s", translated.Error())
			}
			if !strings.Contains(logged, tc.wantDiag) {
				t.Errorf("logged diagnostic %q missing %q", logged, tc.wantDiag)
			}
		})
	}
}

func TestWrappedErrorsPreserveOuterContextAndSanitizeInternalPaths(t *testing.T) {
	path := `C:\Users\Alice\.gemini\jetski-standalone-oauth-token`
	fbErr := FallbackClean(path, syscall.Errno(winErrAccessDenied))
	if !strings.HasPrefix(fbErr.Error(), "删除 "+path+" 失败: ") {
		t.Fatalf("internal fallback error = %q", fbErr.Error())
	}
	wrapped := fmt.Errorf("%w。已重新打开 Antigravity", fbErr)
	var logged string
	translated := LogAndTranslate(func(_, detail string) { logged = detail }, "switch_profile", wrapped)
	if strings.Contains(translated.Error(), "Alice") || strings.Contains(translated.Error(), `C:\Users\`) {
		t.Fatalf("translated error leaked user path: %s", translated.Error())
	}
	if !strings.Contains(translated.Error(), "jetski-standalone-oauth-token") || !strings.Contains(translated.Error(), "已重新打开 Antigravity") {
		t.Fatalf("translated error lost context: %s", translated.Error())
	}
	if !strings.Contains(logged, "core.ClearFallback") || !strings.Contains(logged, "code=5") {
		t.Fatalf("diagnostic missing details: %s", logged)
	}
}

func TestTranslateFallbackForRawErrorsAndSanitizeEnvPaths(t *testing.T) {
	t.Setenv("USERPROFILE", `C:\Users\BobSecret`)
	rawPathErr := &os.PathError{Op: "open", Path: `C:\Users\BobSecret\file.bin`, Err: os.ErrPermission}
	translated := Translate(rawPathErr)
	assertSafeUserMessage(t, translated.Error())
	if strings.Contains(translated.Error(), "BobSecret") {
		t.Fatalf("username leaked: %s", translated.Error())
	}

	rawJSONErr := json.Unmarshal([]byte("["), new(map[string]any))
	translatedJSON := Translate(rawJSONErr)
	assertSafeUserMessage(t, translatedJSON.Error())
	if !strings.Contains(translatedJSON.Error(), "JSON") {
		t.Fatalf("unexpected JSON translation: %s", translatedJSON.Error())
	}

	sanitized := Sanitize(`访问 C:\Users\BobSecret\AppData\Local\agy-switch\launch.json 失败`)
	if strings.Contains(sanitized, "BobSecret") {
		t.Fatalf("Sanitize failed to strip username: %s", sanitized)
	}
}
