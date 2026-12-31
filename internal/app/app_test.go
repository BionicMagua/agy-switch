package app

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"agyswitch/internal/launchconfig"
)

func TestBusyWebviewRecoversWhenOldBrowserExits(t *testing.T) {
	t.Setenv("LOCALAPPDATA", t.TempDir())
	attempts, waits := 0, 0
	result, err := RetryWebview(func() (string, error) {
		attempts++
		if attempts < 3 {
			return "", errors.New("HRESULT(0x800700AA)")
		}
		return "window", nil
	}, func() { waits++ })
	if err != nil || result != "window" {
		t.Fatalf("RetryWebview() = %q, %v; want window, nil", result, err)
	}
	if attempts != 3 || waits != 2 {
		t.Fatalf("attempts = %d, waits = %d; want 3 and 2", attempts, waits)
	}
}

func TestBusyWebviewRetriesAreBoundedAndOtherErrorsFailImmediately(t *testing.T) {
	t.Setenv("LOCALAPPDATA", t.TempDir())
	for _, tc := range []struct {
		message  string
		attempts int
	}{
		{message: "HRESULT(0x800700aa)", attempts: 4},
		{message: "Access denied 0x80070005", attempts: 1},
	} {
		t.Run(tc.message, func(t *testing.T) {
			attempts, waits := 0, 0
			wantErr := errors.New(tc.message)
			_, err := RetryWebview(func() (struct{}, error) {
				attempts++
				return struct{}{}, wantErr
			}, func() { waits++ })
			if err != wantErr {
				t.Fatalf("RetryWebview() error = %v; want %v", err, wantErr)
			}
			if attempts != tc.attempts || waits != tc.attempts-1 {
				t.Fatalf("attempts = %d, waits = %d; want %d and %d", attempts, waits, tc.attempts, tc.attempts-1)
			}
		})
	}
	message := WebviewError("cache", "HRESULT(0x800700AA)")
	if !strings.Contains(message, "仍被占用") || strings.Contains(message, "安装") {
		t.Fatalf("unexpected busy error message: %s", message)
	}
}

func TestWebviewError(t *testing.T) {
	const cache = `C:\agy-switch\webview-user`
	for _, tc := range []struct {
		message string
		hint    string
	}{
		{
			message: "HRESULT(0x800700aA)",
			hint:    "WebView2 界面缓存仍被占用，等待重试后仍未释放。请完全退出 AGY Switch 后重开；如果仍失败，请重启 Windows。",
		},
		{
			message: "WebView2 Runtime 不可用",
			hint:    "请查看启动日志中的具体错误。如果确实未安装 Microsoft Edge WebView2 Runtime，可从微软官网安装：https://go.microsoft.com/fwlink/p/?LinkId=2124703",
		},
	} {
		want := "创建界面失败，缓存目录 " + cache + ": " + tc.message + "\n\n" + tc.hint
		if got := WebviewError(cache, tc.message); got != want {
			t.Errorf("WebviewError(%q, %q) = %q; want %q", cache, tc.message, got, want)
		}
	}
}

func TestBridgeUnknownCommand(t *testing.T) {
	result, err := (Bridge{}).Invoke(context.Background(), "unknown", nil)
	if result != nil || err == nil || err.Error() != "未知命令: unknown" {
		t.Fatalf("Invoke(unknown) = %v, %v; want nil and the unknown command error", result, err)
	}
}

func TestBridgeRejectsInvalidCliPolicy(t *testing.T) {
	for _, tc := range []struct {
		cmd  string
		args json.RawMessage
	}{
		{cmd: "switch_profile", args: json.RawMessage(`{"name":"work","cliPolicy":"invalid","force":false}`)},
		{cmd: "login_new", args: json.RawMessage(`{"cliPolicy":"invalid"}`)},
	} {
		t.Run(tc.cmd, func(t *testing.T) {
			t.Setenv("LOCALAPPDATA", t.TempDir())
			result, err := (Bridge{}).Invoke(context.Background(), tc.cmd, tc.args)
			if result != nil || err == nil {
				t.Fatalf("Invoke(%q) = %v, %v; want nil and error", tc.cmd, result, err)
			}
			if strings.Contains(err.Error(), "unknown variant") || !strings.Contains(err.Error(), "CLI") {
				t.Fatalf("Invoke(%q) error = %q; want localized Chinese CLI policy hint", tc.cmd, err.Error())
			}
		})
	}
}

func TestBridgeRejectsInvalidArgs(t *testing.T) {
	for _, cmd := range []string{"save_profile", "delete_profile", "switch_profile", "login_new", "set_debug_mode"} {
		t.Run(cmd, func(t *testing.T) {
			for _, args := range []json.RawMessage{nil, json.RawMessage(`null`), json.RawMessage(`{}`), json.RawMessage(`{`), json.RawMessage(`[]`)} {
				result, err := (Bridge{}).Invoke(context.Background(), cmd, args)
				if result != nil || err == nil || !strings.Contains(err.Error(), cmd+" 参数无效") {
					t.Errorf("Invoke(%q, %q) = %v, %v; want nil and an argument error", cmd, args, result, err)
				}
			}
		})
	}
}

func TestBridgeLaunchSettings(t *testing.T) {
	t.Setenv("LOCALAPPDATA", t.TempDir())
	bridge := Bridge{}
	for _, tc := range []struct {
		args      json.RawMessage
		debugMode bool
	}{
		{args: json.RawMessage(`{"enabled":true}`), debugMode: true},
		{args: json.RawMessage(`{"enabled":false}`), debugMode: false},
	} {
		want := launchconfig.LaunchSettings{DebugMode: tc.debugMode}
		result, err := bridge.Invoke(context.Background(), "set_debug_mode", tc.args)
		if err != nil || result != want {
			t.Fatalf("Invoke(set_debug_mode, %s) = %v, %v; want %v, nil", tc.args, result, err, want)
		}
		for _, args := range []json.RawMessage{nil, json.RawMessage(`null`), json.RawMessage(`{}`)} {
			result, err := bridge.Invoke(context.Background(), "get_launch_settings", args)
			if err != nil || result != want {
				t.Errorf("Invoke(get_launch_settings, %q) = %v, %v; want %v, nil", args, result, err, want)
			}
		}
	}
}

func TestBridgeLogsDiagnosticsAndHidesEnglishJSONErrors(t *testing.T) {
	local := t.TempDir()
	t.Setenv("LOCALAPPDATA", local)
	_, err := (Bridge{}).Invoke(context.Background(), "save_profile", json.RawMessage(`{bad`))
	if err == nil {
		t.Fatal("expected JSON argument error")
	}
	if strings.Contains(err.Error(), "invalid character") || !strings.Contains(err.Error(), "save_profile 参数无效") {
		t.Fatalf("unexpected error: %q", err.Error())
	}
	logData, readErr := os.ReadFile(filepath.Join(local, "agy-switch", "startup.log"))
	if readErr != nil {
		t.Fatalf("expected diagnostic log to be written: %v", readErr)
	}
	if !strings.Contains(string(logData), "error [save_profile]:") || !strings.Contains(string(logData), "invalid character") {
		t.Fatalf("startup.log missing raw diagnostic details: %s", logData)
	}
}
