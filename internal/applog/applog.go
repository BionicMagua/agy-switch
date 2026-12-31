//go:build windows

package applog

import (
	"fmt"
	"os"
	"path/filepath"
	"time"

	"agyswitch/internal/paths"
)

func Startup(msg string) {
	line := fmt.Sprintf("%d %s\n", Now(), msg)
	if len(os.Args) >= 3 && os.Args[1] == "--startup-log" && os.Args[2] != "" {
		appendLine(os.Args[2], line)
	}
	path, err := paths.StartupLogFile()
	if err == nil && os.MkdirAll(filepath.Dir(path), 0o777) == nil {
		appendLine(path, line)
	}
}

func Error(context, detail string) {
	if detail == "" {
		return
	}
	if context == "" {
		Startup("error: " + detail)
		return
	}
	Startup(fmt.Sprintf("error [%s]: %s", context, detail))
}

func appendLine(path, line string) {
	file, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o666)
	if err != nil {
		return
	}
	defer file.Close()
	file.WriteString(line)
}

func Now() uint64 {
	seconds := time.Now().Unix()
	if seconds < 0 {
		return 0
	}
	return uint64(seconds)
}
