//go:build windows

package applog

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func setArgs(t *testing.T, args ...string) {
	t.Helper()
	previous := os.Args
	os.Args = append([]string{"agy-switch"}, args...)
	t.Cleanup(func() { os.Args = previous })
}

func TestNow(t *testing.T) {
	before := uint64(time.Now().Unix())
	got := Now()
	after := uint64(time.Now().Unix())
	if got < before || got > after {
		t.Fatalf("Now() = %d, want Unix seconds in [%d, %d]", got, before, after)
	}
}

func TestStartupAppendsToBothLogs(t *testing.T) {
	root := t.TempDir()
	t.Setenv("LOCALAPPDATA", filepath.Join(root, "Local"))
	explicit := filepath.Join(root, "explicit log.txt")
	setArgs(t, "--startup-log", explicit)
	if err := os.WriteFile(explicit, []byte("previous entry\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	before := uint64(time.Now().Unix())
	Startup("first message")
	Startup("启动完成")
	after := uint64(time.Now().Unix())

	path := filepath.Join(root, "Local", "agy-switch", "startup.log")
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(string(got), "\n")
	if len(lines) != 3 || lines[2] != "" {
		t.Fatalf("default log = %q, want two newline-terminated lines", got)
	}
	for i, want := range []string{"first message", "启动完成"} {
		stamp, msg, _ := strings.Cut(lines[i], " ")
		seconds, err := strconv.ParseUint(stamp, 10, 64)
		if err != nil || seconds < before || seconds > after || msg != want {
			t.Fatalf("line %d = %q, want Unix seconds in [%d, %d] and message %q", i+1, lines[i], before, after, want)
		}
	}
	other, err := os.ReadFile(explicit)
	if err != nil || string(other) != "previous entry\n"+string(got) {
		t.Fatalf("explicit log = %q, %v", other, err)
	}
}

func TestStartupArgumentPosition(t *testing.T) {
	for _, name := range []string{"no args", "missing path", "empty path", "flag after first arg"} {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			t.Setenv("LOCALAPPDATA", root)
			explicit := filepath.Join(root, "ignored.log")
			switch name {
			case "no args":
				setArgs(t)
			case "missing path":
				setArgs(t, "--startup-log")
			case "empty path":
				setArgs(t, "--startup-log", "", explicit)
			case "flag after first arg":
				setArgs(t, "other", "--startup-log", explicit)
			}
			Startup("default only")
			got, err := os.ReadFile(filepath.Join(root, "agy-switch", "startup.log"))
			if err != nil || !strings.HasSuffix(string(got), " default only\n") {
				t.Fatalf("default log = %q, %v", got, err)
			}
			if _, err := os.Stat(explicit); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("explicit log should be absent: %v", err)
			}
		})
	}
}

func TestStartupContinuesAfterLogFailure(t *testing.T) {
	t.Run("default directory unavailable", func(t *testing.T) {
		root := t.TempDir()
		blocked := filepath.Join(root, "file")
		if err := os.WriteFile(blocked, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		t.Setenv("LOCALAPPDATA", blocked)
		explicit := filepath.Join(root, "explicit.log")
		setArgs(t, "--startup-log", explicit)
		Startup("explicit entry")
		got, err := os.ReadFile(explicit)
		if err != nil || !strings.HasSuffix(string(got), " explicit entry\n") {
			t.Fatalf("explicit log = %q, %v", got, err)
		}
	})

	t.Run("explicit path unavailable", func(t *testing.T) {
		root := t.TempDir()
		t.Setenv("LOCALAPPDATA", root)
		explicit := filepath.Join(root, "missing parent", "explicit.log")
		setArgs(t, "--startup-log", explicit)
		Startup("default entry")
		got, err := os.ReadFile(filepath.Join(root, "agy-switch", "startup.log"))
		if err != nil || !strings.HasSuffix(string(got), " default entry\n") {
			t.Fatalf("default log = %q, %v", got, err)
		}
		if _, err := os.Stat(explicit); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("explicit log should be absent: %v", err)
		}
	})
}

func TestErrorAppendsDiagnosticLine(t *testing.T) {
	root := t.TempDir()
	t.Setenv("LOCALAPPDATA", root)
	setArgs(t)
	Error("switch_profile", "CredWriteW: code=5: access is denied")
	got, err := os.ReadFile(filepath.Join(root, "agy-switch", "startup.log"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(got), "error [switch_profile]: CredWriteW: code=5: access is denied\n") {
		t.Fatalf("startup.log = %q", got)
	}
}
