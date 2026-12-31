package procs

import (
	"errors"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unicode/utf16"
	"unsafe"

	"agyswitch/internal/apperr"
	"agyswitch/internal/paths"
	"golang.org/x/sys/windows"
	"golang.org/x/text/cases"
	"golang.org/x/text/language"
)

type CliPolicy string

const (
	Keep  CliPolicy = "keep"
	Close CliPolicy = "close"
)

func ParseCliPolicy(s string) (CliPolicy, error) {
	switch policy := CliPolicy(s); policy {
	case Keep, Close:
		return policy, nil
	default:
		return "", apperr.InvalidCliPolicy(s)
	}
}

type Kind int

const (
	KindNone Kind = iota
	Desktop
	Cli
	LockedDesktop
	LockedCli
)

type AppProcs struct {
	DesktopPIDs    []uint32
	CliPIDs        []uint32
	LockedDesktop  bool
	LockedCliCount int
}

func (p AppProcs) LockedCli() bool {
	return p.LockedCliCount > 0
}

func (p AppProcs) DesktopRunning() bool {
	return len(p.DesktopPIDs) != 0 || p.LockedDesktop
}

func (p AppProcs) CliRunning() bool {
	return len(p.CliPIDs) != 0 || p.LockedCli()
}

func (p AppProcs) CliCount() int {
	return len(p.CliPIDs) + p.LockedCliCount
}

const (
	cliExe            = "agy.exe"
	languageServerExe = "language_server.exe"
	languageServerRel = `resources\bin\` + languageServerExe
)

func NormPath(p string) string {
	return cases.Lower(language.Und).String(strings.ReplaceAll(p, "/", `\`))
}

func CliCandidates(root string) ([]string, error) {
	local, err := paths.Env("LOCALAPPDATA")
	if err != nil {
		return nil, err
	}
	gemini, err := paths.GeminiDir()
	if err != nil {
		return nil, err
	}
	candidates := []string{
		NormPath(joinRelative(local, `agy\bin\`+cliExe)),
		NormPath(joinRelative(gemini, `antigravity-cli\bin\`+cliExe)),
		NormPath(joinRelative(root, `resources\bin\`+cliExe)),
	}
	for _, dir := range strings.Split(os.Getenv("PATH"), ";") {
		dir = strings.TrimSpace(strings.Trim(strings.TrimSpace(dir), `"`))
		if dir == "" {
			continue
		}
		candidate := joinRelative(dir, cliExe)
		if isFile(candidate) {
			normalized := NormPath(candidate)
			if !slices.Contains(candidates, normalized) {
				candidates = append(candidates, normalized)
			}
		}
	}
	return candidates, nil
}

func matchedProcessName(name string) string {
	switch {
	case equalFoldASCII(name, desktopExe):
		return desktopExe
	case equalFoldASCII(name, cliExe):
		return cliExe
	case equalFoldASCII(name, languageServerExe):
		return languageServerExe
	default:
		return ""
	}
}

func Classify(name string, path string, hasPath bool, root string, cliPaths []string) Kind {
	return classify(matchedProcessName(name), path, hasPath, root, cliPaths)
}

func classify(name string, path string, hasPath bool, root string, cliPaths []string) Kind {
	if name == "" {
		return KindNone
	}
	if !hasPath {
		switch name {
		case desktopExe:
			return LockedDesktop
		case cliExe:
			return LockedCli
		default:
			return KindNone
		}
	}
	normalized := NormPath(path)
	if name == cliExe {
		for _, candidate := range cliPaths {
			if NormPath(candidate) == normalized {
				return Cli
			}
		}
		return KindNone
	}
	if normalized == NormPath(joinRelative(root, desktopExe)) ||
		normalized == NormPath(joinRelative(root, languageServerRel)) {
		return Desktop
	}
	return KindNone
}

func AppProcsAt(root string) (AppProcs, error) {
	cliPaths, err := CliCandidates(root)
	if err != nil {
		return AppProcs{}, err
	}
	var currentSession uint32
	if err := windows.ProcessIdToSessionId(windows.GetCurrentProcessId(), &currentSession); err != nil {
		return AppProcs{}, apperr.Win32(apperr.KindProcessEnum, "ProcessIdToSessionId", err)
	}
	snapshot, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if snapshot == 0 && err == nil {
		err = windows.GetLastError()
		if err == nil {
			err = syscall.Errno(0)
		}
	}
	if err != nil {
		return AppProcs{}, apperr.Win32(apperr.KindProcessEnum, "CreateToolhelp32Snapshot", err)
	}
	defer windows.CloseHandle(snapshot)

	var entry windows.ProcessEntry32
	entry.Size = uint32(unsafe.Sizeof(entry))
	if err := windows.Process32First(snapshot, &entry); err != nil {
		if err == windows.ERROR_NO_MORE_FILES {
			return AppProcs{}, nil
		}
		return AppProcs{}, apperr.Win32(apperr.KindProcessEnum, "Process32First", err)
	}

	var procs AppProcs
	for {
		name := matchedProcessName(windows.UTF16ToString(entry.ExeFile[:]))
		if name != "" {
			var session uint32
			if err := windows.ProcessIdToSessionId(entry.ProcessID, &session); err == nil && session == currentSession {
				path, ok := queryProcessImage(entry.ProcessID)
				switch classify(name, path, ok, root, cliPaths) {
				case Desktop:
					procs.DesktopPIDs = append(procs.DesktopPIDs, entry.ProcessID)
				case Cli:
					procs.CliPIDs = append(procs.CliPIDs, entry.ProcessID)
				case LockedDesktop:
					procs.LockedDesktop = true
				case LockedCli:
					procs.LockedCliCount++
				}
			}
		}

		entry.Size = uint32(unsafe.Sizeof(entry))
		err := windows.Process32Next(snapshot, &entry)
		if err == windows.ERROR_NO_MORE_FILES {
			return procs, nil
		}
		if err != nil {
			return AppProcs{}, apperr.Win32(apperr.KindProcessEnum, "Process32Next", err)
		}
	}
}

func queryProcessImage(pid uint32) (string, bool) {
	process, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil || process == 0 || process == windows.InvalidHandle {
		return "", false
	}
	defer windows.CloseHandle(process)
	for size := 1024; size <= 32768; size *= 2 {
		buffer := make([]uint16, size)
		length := uint32(size)
		err := windows.QueryFullProcessImageName(process, 0, &buffer[0], &length)
		if err == nil {
			return string(utf16.Decode(buffer[:length])), true
		}
		if err != windows.ERROR_INSUFFICIENT_BUFFER {
			break
		}
	}
	return "", false
}

func Current() (AppProcs, error) {
	root, err := AppRoot()
	if err != nil {
		return AppProcs{}, err
	}
	return AppProcsAt(root)
}

func PlanStop(p AppProcs, policy CliPolicy) (pids []uint32, wasDesktop, closeCli bool, err error) {
	if p.LockedDesktop {
		return nil, false, false, errors.New("检测到无权关闭的 Antigravity 桌面端进程，请先手动退出桌面端后重试")
	}
	wasDesktop = p.DesktopRunning()
	closeCli = policy == Close && p.CliRunning()
	if closeCli && p.LockedCli() {
		return nil, false, false, errors.New("检测到无权关闭的 agy CLI 进程，请手动退出，或选择「不关闭 CLI」")
	}
	pids = slices.Clone(p.DesktopPIDs)
	if closeCli {
		pids = append(pids, p.CliPIDs...)
	}
	return pids, wasDesktop, closeCli, nil
}

var (
	stopSleep  = time.Sleep
	stopEnum   = Current
	stopOutput = (*exec.Cmd).Output
)

func StopPids(pids []uint32) error {
	if len(pids) == 0 {
		return nil
	}
	for _, pid := range pids {
		cmd := exec.Command(paths.SystemExe("taskkill.exe"), "/F", "/T", "/PID", strconv.FormatUint(uint64(pid), 10))
		cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: paths.CreateNoWindow}
		var exitErr *exec.ExitError
		if _, err := stopOutput(cmd); err != nil && !errors.As(err, &exitErr) {
			return apperr.ProcessStop(err)
		}
	}

	for attempt := 0; ; attempt++ {
		procs, err := stopEnum()
		if err != nil {
			return err
		}
		stillRunning := slices.ContainsFunc(pids, func(pid uint32) bool {
			return slices.Contains(procs.DesktopPIDs, pid) || slices.Contains(procs.CliPIDs, pid)
		})
		if !stillRunning {
			break
		}
		if attempt == 20 {
			return errors.New("目标进程仍在运行，未写入凭据。请先手动关闭后重试")
		}
		stopSleep(300 * time.Millisecond)
	}
	stopSleep(500 * time.Millisecond)
	return nil
}
