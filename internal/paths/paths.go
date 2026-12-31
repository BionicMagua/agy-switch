//go:build windows

package paths

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"

	"agyswitch/internal/apperr"
)

const (
	CredTarget      = "gemini:antigravity"
	CredUser        = "antigravity"
	CreateNoWindow  = 0x08000000
	DetachedProcess = 0x00000008
)

func Env(key string) (string, error) {
	value, ok := os.LookupEnv(key)
	if !ok {
		return "", fmt.Errorf("环境变量 %s 未设置", key)
	}
	return value, nil
}

func joinBase(base func() (string, error), parts ...string) (string, error) {
	dir, err := base()
	if err != nil {
		return "", err
	}
	return filepath.Join(append([]string{dir}, parts...)...), nil
}

func GeminiDir() (string, error) {
	return joinBase(func() (string, error) { return Env("USERPROFILE") }, ".gemini")
}

func DesktopFallbackFile() (string, error) {
	return joinBase(GeminiDir, "jetski-standalone-oauth-token")
}

func CliFallbackFile() (string, error) {
	return joinBase(GeminiDir, "antigravity-cli", "jetski-cli-oauth-token")
}

func KeyringMarker() (string, error) {
	return joinBase(GeminiDir, "cache", "antigravity-keyring-unavailable")
}

func CliKeyringMarker() (string, error) {
	return joinBase(GeminiDir, "antigravity-cli", "cache", "antigravity-keyring-unavailable")
}

func ADCFile() (string, error) {
	return joinBase(func() (string, error) { return Env("APPDATA") }, "gcloud", "application_default_credentials.json")
}

func GeminiConfigFile() (string, error) {
	return joinBase(GeminiDir, "config", "config.json")
}

func DataDir() (string, error) {
	return joinBase(localAppData, "agy-switch")
}

func localAppData() (string, error) {
	return Env("LOCALAPPDATA")
}

func ProfilesDirPath() (string, error) {
	return joinBase(DataDir, "profiles")
}

func ProfilesDir() (string, error) {
	dir, err := ProfilesDirPath()
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(dir, 0o777); err != nil {
		return "", apperr.ProfileDirCreate(err)
	}
	return dir, nil
}

func ActiveFilePath() (string, error) {
	return joinBase(DataDir, "active.txt")
}

func ActiveFile() (string, error) {
	if _, err := ProfilesDir(); err != nil {
		return "", err
	}
	return ActiveFilePath()
}

func LaunchSettingsFile() (string, error) {
	return joinBase(DataDir, "launch.json")
}

func StartupLogFile() (string, error) {
	return joinBase(DataDir, "startup.log")
}

func WebviewCacheDir(elevated bool) (string, error) {
	if elevated {
		return joinBase(DataDir, "webview-admin")
	}
	return joinBase(DataDir, "webview-user")
}

func DefaultAppRoot() (string, error) {
	return joinBase(localAppData, "Programs", "antigravity")
}

func SystemExe(rel string) string {
	root, ok := os.LookupEnv("SystemRoot")
	if !ok {
		root = `C:\Windows`
	}
	return filepath.Join(root, "System32", rel)
}

func PowerShell(script string) *exec.Cmd {
	cmd := exec.Command(SystemExe(`WindowsPowerShell\v1.0\powershell.exe`), "-NoProfile", "-NonInteractive", "-Command", script)
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: CreateNoWindow}
	return cmd
}
