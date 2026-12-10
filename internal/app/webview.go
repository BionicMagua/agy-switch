package app

import (
	"fmt"
	"strings"

	"agyswitch/internal/applog"
)

// WebviewBusy reports whether err contains the Windows ERROR_BUSY HRESULT.
func WebviewBusy(err string) bool {
	return strings.Contains(strings.ToLower(err), "0x800700aa")
}

// RetryWebview makes up to four attempts while creation fails with ERROR_BUSY.
func RetryWebview[T any](create func() (T, error), wait func()) (T, error) {
	for attempt := 1; ; attempt++ {
		value, err := create()
		if err == nil || attempt == 4 || !WebviewBusy(err.Error()) {
			return value, err
		}
		applog.Startup(fmt.Sprintf("webview busy attempt=%d; waiting before retry", attempt))
		wait()
	}
}

// WebviewError formats the startup error and its recovery instructions.
func WebviewError(cache, err string) string {
	hint := "请查看启动日志中的具体错误。如果确实未安装 Microsoft Edge WebView2 Runtime，可从微软官网安装：https://go.microsoft.com/fwlink/p/?LinkId=2124703"
	if WebviewBusy(err) {
		hint = "WebView2 界面缓存仍被占用，等待重试后仍未释放。请完全退出 AGY Switch 后重开；如果仍失败，请重启 Windows。"
	}
	return fmt.Sprintf("创建界面失败，缓存目录 %s: %s\n\n%s", cache, err, hint)
}
