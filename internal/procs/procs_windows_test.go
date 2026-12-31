package procs

import (
	"errors"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"agyswitch/internal/apperr"
	"agyswitch/internal/paths"
)

func TestMissingAppProcessIsANormalStoppedState(t *testing.T) {
	root := filepath.Join(t.TempDir(), "missing")
	procs, err := AppProcsAt(root)
	if err != nil {
		t.Fatalf("enumerating without a matching process: %v", err)
	}
	if procs.DesktopRunning() {
		t.Fatalf("unexpected desktop process for %q: %+v", root, procs)
	}
}

func TestClassifyMatchesPathsCaseInsensitivelyAndDetectsLockedProcesses(t *testing.T) {
	root := `C:\Apps\Antigravity`
	cliPaths := []string{`C:\Users\Me\AppData\Local\agy\bin\agy.exe`}
	for _, tt := range []struct {
		name    string
		image   string
		hasPath bool
		want    Kind
	}{
		{"antigravity.exe", `c:/apps/antigravity/Antigravity.EXE`, true, Desktop},
		{"language_server.exe", `C:\apps\antigravity\resources\bin\language_server.exe`, true, Desktop},
		{"agy.EXE", `c:\users\me\appdata\local\agy\bin\agy.exe`, true, Cli},
		{"agy.exe", `D:\other\agy.exe`, true, KindNone},
		{"Antigravity.exe", "", false, LockedDesktop},
		{"agy.EXE", "", false, LockedCli},
		{"language_server.exe", "", false, KindNone},
		{"other.exe", `C:\Apps\Antigravity\other.exe`, true, KindNone},
		{"Antigravİty.exe", "", false, KindNone},
	} {
		if got := Classify(tt.name, tt.image, tt.hasPath, root, cliPaths); got != tt.want {
			t.Errorf("Classify(%q, %q, %t) = %v, want %v", tt.name, tt.image, tt.hasPath, got, tt.want)
		}
	}
}

func TestPlanStopHandlesAllProcessStatesAndLocks(t *testing.T) {
	none := AppProcs{}
	desktopOnly := AppProcs{DesktopPIDs: []uint32{10, 11}}
	cliOnly := AppProcs{CliPIDs: []uint32{20, 21}}
	both := AppProcs{DesktopPIDs: []uint32{10}, CliPIDs: []uint32{20}}
	lockedDesktop := AppProcs{LockedDesktop: true}
	lockedCli := AppProcs{DesktopPIDs: []uint32{10}, CliPIDs: []uint32{20}, LockedCliCount: 2}
	if cliOnly.CliCount() != 2 || !lockedDesktop.DesktopRunning() || !lockedCli.CliRunning() || lockedCli.CliCount() != 3 {
		t.Fatal("unexpected process state or count")
	}

	const desktopError = "检测到无权关闭的 Antigravity 桌面端进程，请先手动退出桌面端后重试"
	const cliError = "检测到无权关闭的 agy CLI 进程，请手动退出，或选择「不关闭 CLI」"
	for _, tt := range []struct {
		name       string
		procs      AppProcs
		policy     CliPolicy
		pids       []uint32
		wasDesktop bool
		closeCli   bool
		wantError  string
	}{
		{"stopped/keep", none, Keep, nil, false, false, ""},
		{"stopped/close", none, Close, nil, false, false, ""},
		{"desktop/keep", desktopOnly, Keep, []uint32{10, 11}, true, false, ""},
		{"desktop/close", desktopOnly, Close, []uint32{10, 11}, true, false, ""},
		{"cli/keep", cliOnly, Keep, nil, false, false, ""},
		{"cli/close", cliOnly, Close, []uint32{20, 21}, false, true, ""},
		{"both/keep", both, Keep, []uint32{10}, true, false, ""},
		{"both/close", both, Close, []uint32{10, 20}, true, true, ""},
		{"locked desktop/keep", lockedDesktop, Keep, nil, false, false, desktopError},
		{"locked desktop/close", lockedDesktop, Close, nil, false, false, desktopError},
		{"locked cli/keep", lockedCli, Keep, []uint32{10}, true, false, ""},
		{"locked cli/close", lockedCli, Close, nil, false, false, cliError},
	} {
		t.Run(tt.name, func(t *testing.T) {
			pids, wasDesktop, closeCli, err := PlanStop(tt.procs, tt.policy)
			if tt.wantError != "" {
				if err == nil || err.Error() != tt.wantError {
					t.Fatalf("got error %v, want %q", err, tt.wantError)
				}
				return
			}
			if err != nil || !slices.Equal(pids, tt.pids) || wasDesktop != tt.wasDesktop || closeCli != tt.closeCli {
				t.Fatalf("got (%v, %t, %t, %v), want (%v, %t, %t, nil)", pids, wasDesktop, closeCli, err, tt.pids, tt.wasDesktop, tt.closeCli)
			}
		})
	}
}

func TestDisplayIconParsesToExePath(t *testing.T) {
	for _, tt := range []struct {
		icon string
		want string
	}{
		{`"D:\Apps\antigravity\Antigravity.exe",0`, `D:\Apps\antigravity\Antigravity.exe`},
		{`C:\Users\x\AppData\Local\Programs\antigravity\Antigravity.exe,0`, `C:\Users\x\AppData\Local\Programs\antigravity\Antigravity.exe`},
		{`D:\a,b\Antigravity.exe`, `D:\a,b\Antigravity.exe`},
		{` " D:\app\Antigravity.exe " , -2147483648 `, `D:\app\Antigravity.exe`},
		{`D:\Antigravity.exe,2147483648`, `D:\Antigravity.exe,2147483648`},
		{`  `, ""},
	} {
		if got, ok := IconExe(tt.icon); got != tt.want || ok != (tt.want != "") {
			t.Errorf("IconExe(%q) = (%q, %t), want %q", tt.icon, got, ok, tt.want)
		}
	}
}

func TestStopPidsChecksAgainAfterTwentyPolls(t *testing.T) {
	originalSleep, originalEnum, originalOutput := stopSleep, stopEnum, stopOutput
	t.Cleanup(func() { stopSleep, stopEnum, stopOutput = originalSleep, originalEnum, originalOutput })

	for _, stillRunning := range []bool{false, true} {
		var killed []string
		stopOutput = func(cmd *exec.Cmd) ([]byte, error) {
			if cmd.Path != paths.SystemExe("taskkill.exe") || len(cmd.Args) != 5 ||
				!slices.Equal(cmd.Args[1:4], []string{"/F", "/T", "/PID"}) ||
				cmd.SysProcAttr == nil || cmd.SysProcAttr.CreationFlags != paths.CreateNoWindow {
				t.Fatalf("unexpected taskkill command: %q, args %q, attributes %+v", cmd.Path, cmd.Args, cmd.SysProcAttr)
			}
			killed = append(killed, cmd.Args[4])
			return nil, &exec.ExitError{}
		}
		var sleeps []time.Duration
		stopSleep = func(d time.Duration) { sleeps = append(sleeps, d) }
		enumerations := 0
		stopEnum = func() (AppProcs, error) {
			enumerations++
			if enumerations <= 20 || stillRunning {
				return AppProcs{CliPIDs: []uint32{20}}, nil
			}
			return AppProcs{DesktopPIDs: []uint32{30}, LockedDesktop: true, LockedCliCount: 1}, nil
		}

		err := StopPids([]uint32{10, 20})
		if !slices.Equal(killed, []string{"10", "20"}) || enumerations != 21 {
			t.Fatalf("killed %v, enumerated %d times", killed, enumerations)
		}
		wantSleeps := make([]time.Duration, 20)
		for i := range wantSleeps {
			wantSleeps[i] = 300 * time.Millisecond
		}
		if stillRunning {
			if err == nil || err.Error() != "目标进程仍在运行，未写入凭据。请先手动关闭后重试" {
				t.Fatalf("unexpected timeout error: %v", err)
			}
		} else {
			if err != nil {
				t.Fatal(err)
			}
			wantSleeps = append(wantSleeps, 500*time.Millisecond)
		}
		if !slices.Equal(sleeps, wantSleeps) {
			t.Fatalf("slept %v, want %v", sleeps, wantSleeps)
		}
	}
}

func TestParseCliPolicyReturnsLocalizedError(t *testing.T) {
	if p, err := ParseCliPolicy("keep"); err != nil || p != Keep {
		t.Fatalf("ParseCliPolicy(keep) = %q, %v", p, err)
	}
	if p, err := ParseCliPolicy("close"); err != nil || p != Close {
		t.Fatalf("ParseCliPolicy(close) = %q, %v", p, err)
	}
	_, err := ParseCliPolicy("invalid")
	if err == nil {
		t.Fatal("expected error for invalid cliPolicy")
	}
	if !errors.Is(err, apperr.ErrInvalidCliPolicy) {
		t.Fatalf("errors.Is(err, ErrInvalidCliPolicy) = false for %v", err)
	}
	if strings.Contains(err.Error(), "unknown variant") || !strings.Contains(err.Error(), "CLI") {
		t.Fatalf("unexpected ParseCliPolicy error: %q", err.Error())
	}
}
