package launchconfig

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"unicode/utf8"

	"agyswitch/internal/apperr"
	"agyswitch/internal/paths"
)

var DebugArgs = []string{"--remote-debugging-port=0", "--remote-debugging-address=127.0.0.1"}

type LaunchSettings struct {
	DebugMode bool `json:"debug_mode"`
}

var settingsFileMu sync.Mutex

func ReadAt(path string) (LaunchSettings, error) {
	// Windows cannot replace a settings file while os.ReadFile has it open.
	settingsFileMu.Lock()
	data, err := os.ReadFile(path)
	settingsFileMu.Unlock()
	if errors.Is(err, os.ErrNotExist) {
		return LaunchSettings{}, nil
	}
	if err != nil {
		return LaunchSettings{}, apperr.LaunchConfigRead(err)
	}
	if !utf8.Valid(data) {
		return LaunchSettings{}, apperr.LaunchConfigUTF8()
	}
	const bom = "\uFEFF"
	for bytes.HasPrefix(data, []byte(bom)) {
		data = data[len(bom):]
	}
	settings, ok := decodeSettings(data)
	if !ok {
		return LaunchSettings{}, errors.New("启动设置不是有效 JSON，请检查 launch.json")
	}
	return settings, nil
}

func decodeSettings(data []byte) (LaunchSettings, bool) {
	decoder := json.NewDecoder(bytes.NewReader(data))
	if token, err := decoder.Token(); err != nil || token != json.Delim('{') {
		return LaunchSettings{}, false
	}
	var settings LaunchSettings
	seenDebugMode := false
	for decoder.More() {
		key, err := decoder.Token()
		if err != nil {
			return LaunchSettings{}, false
		}
		var value json.RawMessage
		if err := decoder.Decode(&value); err != nil {
			return LaunchSettings{}, false
		}
		if key != "debug_mode" {
			continue
		}
		if seenDebugMode {
			return LaunchSettings{}, false
		}
		seenDebugMode = true
		switch string(value) {
		case "true":
			settings.DebugMode = true
		case "false":
		default:
			return LaunchSettings{}, false
		}
	}
	if _, err := decoder.Token(); err != nil {
		return LaunchSettings{}, false
	}
	if _, err := decoder.Token(); err != io.EOF {
		return LaunchSettings{}, false
	}
	return settings, true
}

func WriteAt(path string, s LaunchSettings) error {
	if strings.Trim(path[len(filepath.VolumeName(path)):], `/\`) == "" {
		return errors.New("启动设置路径无效")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o777); err != nil {
		return apperr.LaunchConfigWrite(err)
	}
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return apperr.LaunchConfigWrite(err)
	}
	ext := filepath.Ext(path)
	if ext == filepath.Base(path) {
		ext = ""
	}
	temporary := fmt.Sprintf("%s.%d.tmp", strings.TrimSuffix(path, ext), os.Getpid())

	// A process shares the same temporary filename across calls for this path.
	settingsFileMu.Lock()
	defer settingsFileMu.Unlock()
	if err = os.WriteFile(temporary, data, 0o666); err == nil {
		err = os.Rename(temporary, path)
	}
	if err != nil {
		_ = os.Remove(temporary)
		return apperr.LaunchConfigWrite(err)
	}
	return nil
}

func Load() (LaunchSettings, error) {
	path, err := paths.LaunchSettingsFile()
	if err != nil {
		return LaunchSettings{}, err
	}
	return ReadAt(path)
}

func Save(s LaunchSettings) error {
	path, err := paths.LaunchSettingsFile()
	if err != nil {
		return err
	}
	return WriteAt(path, s)
}

const desktopLaunchScript = `$ErrorActionPreference = 'Stop'; $shell = New-Object -ComObject Shell.Application; $desktopHwnd = 0; $desktop = $shell.Windows().FindWindowSW(0, 0, 8, [ref]$desktopHwnd, 1); if (-not $desktop) { throw 'Desktop shell unavailable' }; $desktop.Document.Application.ShellExecute($env:AGY_LAUNCH_EXE, $env:AGY_LAUNCH_ARGS, $env:AGY_LAUNCH_DIR, 'open', 1)`

func Command(exe string, s LaunchSettings, elevated bool) (*exec.Cmd, error) {
	if strings.Trim(exe[len(filepath.VolumeName(exe)):], `/\`) == "" {
		return nil, errors.New("Antigravity 安装路径无效")
	}
	dir := filepath.Dir(exe)
	var args []string
	if s.DebugMode {
		args = DebugArgs
	}
	var cmd *exec.Cmd
	if elevated {
		cmd = paths.PowerShell(desktopLaunchScript)
	} else {
		cmd = exec.Command(exe, args...)
		if dir != "." && !filepath.IsAbs(exe) {
			// Windows resolves the command path against cmd.Dir in os/exec.
			absolute, err := filepath.Abs(exe)
			if err != nil {
				return nil, apperr.LaunchConfigRead(err)
			}
			cmd.Path = absolute
		}
		cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: paths.DetachedProcess}
	}
	cmd.Dir = dir
	env := os.Environ()
	cmd.Env = make([]string, 0, len(env)+3)
	for _, entry := range env {
		key, _, _ := strings.Cut(entry, "=")
		if strings.EqualFold(key, "ELECTRON_RUN_AS_NODE") {
			continue
		}
		if elevated && (strings.EqualFold(key, "AGY_LAUNCH_EXE") ||
			strings.EqualFold(key, "AGY_LAUNCH_ARGS") || strings.EqualFold(key, "AGY_LAUNCH_DIR")) {
			continue
		}
		cmd.Env = append(cmd.Env, entry)
	}
	if elevated {
		cmd.Env = append(cmd.Env,
			"AGY_LAUNCH_EXE="+exe,
			"AGY_LAUNCH_ARGS="+strings.Join(args, " "),
			"AGY_LAUNCH_DIR="+dir,
		)
	}
	return cmd, nil
}
