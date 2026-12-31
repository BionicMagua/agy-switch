package procs

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"

	"agyswitch/internal/paths"
	"golang.org/x/sys/windows/registry"
)

const desktopExe = "Antigravity.exe"

var antigravityDisplayName = regexp.MustCompile(`(?i)^Antigravity( [0-9]|$)`)

var installedAppRoot struct {
	sync.Mutex
	path string
}

func IconExe(icon string) (string, bool) {
	icon = strings.TrimSpace(icon)
	if head := strings.LastIndexByte(icon, ','); head >= 0 {
		if _, err := strconv.ParseInt(strings.TrimSpace(icon[head+1:]), 10, 32); err == nil {
			icon = icon[:head]
		}
	}
	icon = strings.TrimSpace(strings.Trim(strings.TrimSpace(icon), `"`))
	return icon, icon != ""
}

func AppRoot() (string, error) {
	root, err := paths.DefaultAppRoot()
	if err != nil {
		return "", err
	}
	if isFile(joinRelative(root, desktopExe)) {
		return root, nil
	}

	installedAppRoot.Lock()
	defer installedAppRoot.Unlock()
	if installedAppRoot.path != "" {
		return installedAppRoot.path, nil
	}

	const uninstall = `SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall`
	const wowUninstall = `SOFTWARE\WOW6432Node\Microsoft\Windows\CurrentVersion\Uninstall`
	for _, location := range []struct {
		hive registry.Key
		key  string
	}{
		{registry.CURRENT_USER, uninstall},
		{registry.LOCAL_MACHINE, uninstall},
		{registry.LOCAL_MACHINE, wowUninstall},
	} {
		if found := uninstallAppRoot(location.hive, location.key); found != "" {
			installedAppRoot.path = found
			return found, nil
		}
	}
	return root, nil
}

func uninstallAppRoot(hive registry.Key, key string) string {
	uninstall, err := registry.OpenKey(hive, key, registry.ENUMERATE_SUB_KEYS)
	if err != nil {
		return ""
	}
	defer uninstall.Close()

	names, _ := uninstall.ReadSubKeyNames(-1)
	for _, name := range names {
		entry, err := registry.OpenKey(uninstall, name, registry.QUERY_VALUE)
		if err != nil {
			continue
		}
		publisher := registryString(entry, "Publisher")
		displayName := registryString(entry, "DisplayName")
		displayIcon := registryString(entry, "DisplayIcon")
		entry.Close()

		if !strings.EqualFold(publisher, "Google") || !antigravityDisplayName.MatchString(displayName) {
			continue
		}
		exe, ok := IconExe(displayIcon)
		if ok && equalFoldASCII(filepath.Base(exe), desktopExe) && isFile(exe) {
			return filepath.Dir(exe)
		}
	}
	return ""
}

func registryString(key registry.Key, name string) string {
	value, kind, err := key.GetStringValue(name)
	if err != nil {
		return ""
	}
	if kind == registry.EXPAND_SZ {
		value, err = registry.ExpandString(value)
		if err != nil {
			return ""
		}
	}
	return value
}

func AppExe() (string, error) {
	root, err := AppRoot()
	if err != nil {
		return "", err
	}
	return joinRelative(root, desktopExe), nil
}

func RequireApp() (string, error) {
	exe, err := AppExe()
	if err != nil {
		return "", err
	}
	if !isFile(exe) {
		return "", fmt.Errorf("未找到 Antigravity（%s）。请确认已安装 Antigravity 桌面版", paths.RedactPath(exe))
	}
	return exe, nil
}

func isFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}

// Appending a relative path preserves the spelling of its base for process matching.
func joinRelative(base, relative string) string {
	if base == "" || os.IsPathSeparator(base[len(base)-1]) ||
		(len(base) == 2 && filepath.VolumeName(base) == base) {
		return base + relative
	}
	return base + `\` + relative
}

func equalFoldASCII(a, b string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := 0; i < len(a); i++ {
		x, y := a[i], b[i]
		if x >= 'A' && x <= 'Z' {
			x += 'a' - 'A'
		}
		if y >= 'A' && y <= 'Z' {
			y += 'a' - 'A'
		}
		if x != y {
			return false
		}
	}
	return true
}
