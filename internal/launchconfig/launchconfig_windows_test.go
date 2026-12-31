package launchconfig

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"agyswitch/internal/apperr"
	"agyswitch/internal/paths"
)

func TestDebugStartIsLoopbackOnlyAndNormalStartHasNoExtraArgs(t *testing.T) {
	const exe = `C:\Apps With Spaces\Antigravity.exe`
	t.Setenv("eLeCtRoN_rUn_As_NoDe", "1")
	t.Setenv("AGY_TEST_INHERITED", "value")
	for _, enabled := range []bool{false, true} {
		cmd, err := Command(exe, LaunchSettings{DebugMode: enabled}, false)
		if err != nil {
			t.Fatal(err)
		}
		wantArgs := []string{exe}
		if enabled {
			wantArgs = append(wantArgs, "--remote-debugging-port=0", "--remote-debugging-address=127.0.0.1")
		}
		if cmd.Path != exe || cmd.Dir != filepath.Dir(exe) || !slices.Equal(cmd.Args, wantArgs) {
			t.Fatalf("unexpected command: %q, args %q, dir %q", cmd.Path, cmd.Args, cmd.Dir)
		}
		if cmd.SysProcAttr == nil || cmd.SysProcAttr.CreationFlags != paths.DetachedProcess {
			t.Fatalf("unexpected process attributes: %+v", cmd.SysProcAttr)
		}
		for _, entry := range cmd.Env {
			if key, _, _ := strings.Cut(entry, "="); strings.EqualFold(key, "ELECTRON_RUN_AS_NODE") {
				t.Fatalf("unexpected inherited variable: %q", entry)
			}
		}
		if !slices.Contains(cmd.Env, "AGY_TEST_INHERITED=value") {
			t.Fatal("environment variable was dropped")
		}
	}
}

func TestElevatedStartForwardsArgumentsAsDataToDesktopShell(t *testing.T) {
	const exe = `C:\Apps With Spaces & More\Antigravity.exe`
	t.Setenv("agy_launch_exe", "stale")
	t.Setenv("agy_launch_args", "stale")
	t.Setenv("agy_launch_dir", "stale")
	for _, enabled := range []bool{false, true} {
		cmd, err := Command(exe, LaunchSettings{DebugMode: enabled}, true)
		if err != nil {
			t.Fatal(err)
		}
		args := ""
		if enabled {
			args = strings.Join(DebugArgs, " ")
		}
		for key, want := range map[string]string{
			"AGY_LAUNCH_EXE":  exe,
			"AGY_LAUNCH_ARGS": args,
			"AGY_LAUNCH_DIR":  filepath.Dir(exe),
		} {
			var values []string
			for _, entry := range cmd.Env {
				if name, value, _ := strings.Cut(entry, "="); strings.EqualFold(name, key) {
					values = append(values, value)
				}
			}
			if !slices.Equal(values, []string{want}) {
				t.Errorf("%s = %q, want %q", key, values, want)
			}
		}
		if cmd.Dir != filepath.Dir(exe) || cmd.SysProcAttr == nil || cmd.SysProcAttr.CreationFlags != paths.CreateNoWindow {
			t.Fatalf("unexpected directory or process attributes: %q, %+v", cmd.Dir, cmd.SysProcAttr)
		}
		script := cmd.Args[len(cmd.Args)-1]
		if !strings.Contains(script, `.FindWindowSW(0, 0, 8, [ref]$desktopHwnd, 1)`) ||
			!strings.Contains(script, `.ShellExecute($env:AGY_LAUNCH_EXE, $env:AGY_LAUNCH_ARGS, $env:AGY_LAUNCH_DIR, 'open', 1)`) ||
			strings.Contains(script, exe) || strings.Contains(script, DebugArgs[0]) {
			t.Fatalf("unexpected PowerShell command: %s", script)
		}
	}
}

func TestSettingsDefaultOffPersistBothValuesAndRejectCorruption(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings", "launch.json")
	if got, err := ReadAt(path); err != nil || got != (LaunchSettings{}) {
		t.Fatalf("missing settings: got %+v, %v", got, err)
	}
	for _, enabled := range []bool{true, false} {
		settings := LaunchSettings{DebugMode: enabled}
		if err := WriteAt(path, settings); err != nil {
			t.Fatal(err)
		}
		if got, err := ReadAt(path); err != nil || got != settings {
			t.Fatalf("persisted settings: got %+v, %v, want %+v", got, err, settings)
		}
		want := fmt.Sprintf("{\n  \"debug_mode\": %t\n}", enabled)
		if data, err := os.ReadFile(path); err != nil || string(data) != want {
			t.Fatalf("settings bytes: got %q, %v, want %q", data, err, want)
		}
	}
	for _, raw := range []string{"invalid", "null", "true", "[]", `{"debug_mode":null}`, `{"debug_mode":"true"}`, `{"debug_mode":true,"debug_mode":false}`, "{} {}"} {
		if err := os.WriteFile(path, []byte(raw), 0o666); err != nil {
			t.Fatal(err)
		}
		if _, err := ReadAt(path); err == nil || err.Error() != "启动设置不是有效 JSON，请检查 launch.json" {
			t.Errorf("ReadAt with content %q: unexpected error %v", raw, err)
		}
	}
	for _, tt := range []struct {
		raw  string
		want bool
	}{
		{"{}", false},
		{`{"DEBUG_MODE":true,"future":null}`, false},
		{"\uFEFF\uFEFF{\"debug_mode\":true}", true},
	} {
		if err := os.WriteFile(path, []byte(tt.raw), 0o666); err != nil {
			t.Fatal(err)
		}
		if got, err := ReadAt(path); err != nil || got.DebugMode != tt.want {
			t.Errorf("ReadAt with content %q: got %+v, %v, want DebugMode %t", tt.raw, got, err, tt.want)
		}
	}
}

func TestWriteAtRemovesTemporaryFileOnRenameFailure(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "launch.json")
	if err := os.Mkdir(path, 0o777); err != nil {
		t.Fatal(err)
	}
	if err := WriteAt(path, LaunchSettings{DebugMode: true}); err == nil || !strings.HasPrefix(err.Error(), "保存启动设置失败: ") {
		t.Fatalf("unexpected write error: %v", err)
	}
	temporary := filepath.Join(dir, fmt.Sprintf("launch.%d.tmp", os.Getpid()))
	if _, err := os.Stat(temporary); !os.IsNotExist(err) {
		t.Fatalf("temporary file cleanup: %v", err)
	}
}

func TestReadAtRejectsInvalidUTF8WithLocalizedHint(t *testing.T) {
	path := filepath.Join(t.TempDir(), "launch.json")
	if err := os.WriteFile(path, []byte{0xff, 0xfe, 0x00}, 0o666); err != nil {
		t.Fatal(err)
	}
	_, err := ReadAt(path)
	if err == nil {
		t.Fatal("expected UTF-8 error")
	}
	if !errors.Is(err, apperr.ErrInvalidUTF8) {
		t.Fatalf("errors.Is(err, ErrInvalidUTF8) = false for %v", err)
	}
	if strings.Contains(err.Error(), "stream did not contain valid UTF-8") {
		t.Fatalf("ReadAt leaked English UTF-8 error: %q", err.Error())
	}
	if !strings.Contains(err.Error(), "launch.json") {
		t.Fatalf("ReadAt error should guide checking/resetting launch.json: %q", err.Error())
	}
}
