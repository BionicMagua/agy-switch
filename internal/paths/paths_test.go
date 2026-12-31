//go:build windows

package paths

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func unsetEnv(t *testing.T, key string) {
	t.Helper()
	t.Setenv(key, "")
	if err := os.Unsetenv(key); err != nil {
		t.Fatal(err)
	}
}

func TestEnv(t *testing.T) {
	const key = "AGY_SWITCH_TEST_PATH"
	t.Setenv(key, "目录 with spaces")
	if got, err := Env(key); err != nil || got != "目录 with spaces" {
		t.Fatalf("Env(%q) = %q, %v", key, got, err)
	}

	t.Setenv(key, "")
	if got, err := Env(key); err != nil || got != "" {
		t.Fatalf("Env(%q) with empty value = %q, %v", key, got, err)
	}

	unsetEnv(t, key)
	if got, err := Env(key); err == nil || err.Error() != "环境变量 "+key+" 未设置" || got != "" {
		t.Fatalf("Env(%q) with missing value = %q, %v", key, got, err)
	}
}

func TestPaths(t *testing.T) {
	root := t.TempDir()
	t.Setenv("USERPROFILE", filepath.Join(root, "Profile Dir"))
	t.Setenv("APPDATA", filepath.Join(root, "Roaming"))
	t.Setenv("LOCALAPPDATA", filepath.Join(root, "Local"))

	tests := []struct {
		name string
		get  func() (string, error)
		want string
	}{
		{"GeminiDir", GeminiDir, `Profile Dir\.gemini`},
		{"DesktopFallbackFile", DesktopFallbackFile, `Profile Dir\.gemini\jetski-standalone-oauth-token`},
		{"CliFallbackFile", CliFallbackFile, `Profile Dir\.gemini\antigravity-cli\jetski-cli-oauth-token`},
		{"KeyringMarker", KeyringMarker, `Profile Dir\.gemini\cache\antigravity-keyring-unavailable`},
		{"CliKeyringMarker", CliKeyringMarker, `Profile Dir\.gemini\antigravity-cli\cache\antigravity-keyring-unavailable`},
		{"ADCFile", ADCFile, `Roaming\gcloud\application_default_credentials.json`},
		{"GeminiConfigFile", GeminiConfigFile, `Profile Dir\.gemini\config\config.json`},
		{"DataDir", DataDir, `Local\agy-switch`},
		{"LaunchSettingsFile", LaunchSettingsFile, `Local\agy-switch\launch.json`},
		{"StartupLogFile", StartupLogFile, `Local\agy-switch\startup.log`},
		{"WebviewCacheDir user", func() (string, error) { return WebviewCacheDir(false) }, `Local\agy-switch\webview-user`},
		{"WebviewCacheDir admin", func() (string, error) { return WebviewCacheDir(true) }, `Local\agy-switch\webview-admin`},
		{"DefaultAppRoot", DefaultAppRoot, `Local\Programs\antigravity`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			want := filepath.Join(root, tt.want)
			if got, err := tt.get(); err != nil || got != want {
				t.Fatalf("got %q, %v, want %q", got, err, want)
			}
		})
	}
	if entries, err := os.ReadDir(root); err != nil || len(entries) != 0 {
		t.Fatalf("path lookups modified %s: %v, %v", root, entries, err)
	}
}

func TestPathsPropagateMissingEnvironment(t *testing.T) {
	tests := []struct {
		key string
		get func() (string, error)
	}{
		{"USERPROFILE", CliFallbackFile},
		{"APPDATA", ADCFile},
		{"LOCALAPPDATA", ActiveFile},
	}
	for _, tt := range tests {
		t.Run(tt.key, func(t *testing.T) {
			unsetEnv(t, tt.key)
			if got, err := tt.get(); got != "" || err == nil || err.Error() != "环境变量 "+tt.key+" 未设置" {
				t.Fatalf("got %q, %v after unsetting %s", got, err, tt.key)
			}
		})
	}
}

func TestProfilesAndActiveFile(t *testing.T) {
	root := t.TempDir()
	t.Setenv("LOCALAPPDATA", root)
	wantProfiles := filepath.Join(root, "agy-switch", "profiles")
	wantActive := filepath.Join(root, "agy-switch", "active.txt")

	for range 2 {
		if got, err := ProfilesDir(); err != nil || got != wantProfiles {
			t.Fatalf("ProfilesDir() = %q, %v, want %q", got, err, wantProfiles)
		}
		if err := os.Remove(wantProfiles); err != nil {
			t.Fatalf("remove newly created profiles directory: %v", err)
		}
	}
	if got, err := ActiveFile(); err != nil || got != wantActive {
		t.Fatalf("ActiveFile() = %q, %v, want %q", got, err, wantActive)
	}
	if info, err := os.Stat(wantProfiles); err != nil || !info.IsDir() {
		t.Fatalf("ActiveFile() did not create profiles directory: %v, %v", info, err)
	}
	if _, err := os.Stat(wantActive); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("ActiveFile() created the file or made it inaccessible: %v", err)
	}
}

func TestProfilesDirectoryCreationError(t *testing.T) {
	root := t.TempDir()
	t.Setenv("LOCALAPPDATA", root)
	if err := os.WriteFile(filepath.Join(root, "agy-switch"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if got, err := ProfilesDir(); err == nil || got != "" {
		t.Fatalf("ProfilesDir() with blocked parent = %q, %v", got, err)
	}
	if got, err := ActiveFile(); err == nil || got != "" {
		t.Fatalf("ActiveFile() with blocked parent = %q, %v", got, err)
	}
}

func TestSystemExeAndPowerShell(t *testing.T) {
	unsetEnv(t, "SystemRoot")
	if got := SystemExe("cmd.exe"); got != `C:\Windows\System32\cmd.exe` {
		t.Fatalf("SystemExe() with missing SystemRoot = %q", got)
	}

	t.Setenv("SystemRoot", `D:\Windows Test`)
	if got := SystemExe("cmd.exe"); got != `D:\Windows Test\System32\cmd.exe` {
		t.Fatalf("SystemExe() with custom SystemRoot = %q", got)
	}
	const script = `Write-Output 'hello world'`
	const exe = `D:\Windows Test\System32\WindowsPowerShell\v1.0\powershell.exe`
	cmd := PowerShell(script)
	wantArgs := []string{exe, "-NoProfile", "-NonInteractive", "-Command", script}
	if cmd.Path != exe || !reflect.DeepEqual(cmd.Args, wantArgs) {
		t.Fatalf("PowerShell() path = %q, args = %q", cmd.Path, cmd.Args)
	}
	if cmd.SysProcAttr == nil || cmd.SysProcAttr.CreationFlags != 0x08000000 {
		t.Fatalf("PowerShell() process attributes = %+v", cmd.SysProcAttr)
	}
}

func TestRedactPath(t *testing.T) {
	t.Setenv("USERPROFILE", `C:\Users\Alice\`)
	t.Setenv("LOCALAPPDATA", `C:\Users\Alice\AppData\Local`)
	t.Setenv("APPDATA", `C:\Users\Alice\AppData\Roaming`)

	tests := []struct {
		name string
		in   string
		want string
	}{
		{
			name: "userprofile exact",
			in:   `C:\Users\Alice`,
			want: `%USERPROFILE%`,
		},
		{
			name: "userprofile child",
			in:   `C:\Users\Alice\.gemini\jetski-standalone-oauth-token`,
			want: `%USERPROFILE%\.gemini\jetski-standalone-oauth-token`,
		},
		{
			name: "localappdata preferred over userprofile with mixed separators and case",
			in:   `c:/users/alice/appdata/local/Programs/antigravity/Antigravity.exe`,
			want: `%LOCALAPPDATA%/Programs/antigravity/Antigravity.exe`,
		},
		{
			name: "appdata preferred over userprofile",
			in:   `C:\USERS\ALICE\APPDATA\ROAMING\gcloud\application_default_credentials.json`,
			want: `%APPDATA%\gcloud\application_default_credentials.json`,
		},
		{
			name: "partial username prefix must not match",
			in:   `C:\Users\Alice2\.gemini\token`,
			want: `C:\Users\Alice2\.gemini\token`,
		},
		{
			name: "non-user path unchanged",
			in:   `D:\Apps\Antigravity\Antigravity.exe`,
			want: `D:\Apps\Antigravity\Antigravity.exe`,
		},
		{
			name: "empty path unchanged",
			in:   "",
			want: "",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := RedactPath(tt.in); got != tt.want {
				t.Fatalf("RedactPath(%q) = %q, want %q", tt.in, got, tt.want)
			}
		})
	}

	t.Run("empty or unset env falls back safely", func(t *testing.T) {
		t.Setenv("USERPROFILE", "")
		unsetEnv(t, "LOCALAPPDATA")
		unsetEnv(t, "APPDATA")
		const p = `C:\Users\Alice\.gemini\token`
		if got := RedactPath(p); got != p {
			t.Fatalf("RedactPath(%q) with empty env = %q, want unchanged", p, got)
		}
	})
}
