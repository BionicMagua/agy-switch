package app

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"

	"agyswitch/internal/applog"
	"agyswitch/internal/paths"
	"agyswitch/internal/winsec"
	"github.com/egoist/mygo"
)

type focusableWindow interface {
	IsDestroyed() bool
	Restore()
	Show()
	Focus()
}

type windowFocusCoordinator struct {
	mu           sync.Mutex
	win          focusableWindow
	pendingFocus bool
}

func (c *windowFocusCoordinator) RequestFocus() {
	c.mu.Lock()
	w := c.win
	if w == nil {
		c.pendingFocus = true
		c.mu.Unlock()
		return
	}
	c.mu.Unlock()
	focusWindow(w)
}

func (c *windowFocusCoordinator) SetWindow(w focusableWindow) {
	c.mu.Lock()
	c.win = w
	shouldFocus := c.pendingFocus && w != nil
	c.pendingFocus = false
	c.mu.Unlock()
	if shouldFocus {
		focusWindow(w)
	}
}

func (c *windowFocusCoordinator) ClearPending() {
	c.mu.Lock()
	c.pendingFocus = false
	c.mu.Unlock()
}

func focusWindow(w focusableWindow) {
	if w == nil || w.IsDestroyed() {
		return
	}
	w.Restore()
	w.Show()
	w.Focus()
}

// Run starts AGY Switch or generates the bridge bindings when MYGO_GENERATE is set.
func Run() error {
	if os.Getenv("MYGO_GENERATE") != "" {
		mygo.BindAs("Bridge", Bridge{})
		return mygo.App.Run()
	}
	if !mygo.App.RequestSingleInstanceLock() {
		return nil
	}

	var focus windowFocusCoordinator
	mygo.App.OnSecondInstance(func(_ []string, _ string) {
		applog.Startup("duplicate launch: focusing existing window")
		focus.RequestFocus()
	})
	mygo.BindAs("Bridge", Bridge{})

	var cacheDir string
	var startupErr error
	mygo.App.WhenReady(func() {
		var mainWindow *mygo.Window
		cacheDir, startupErr = prepareWebviewCache()
		if startupErr == nil {
			mainWindow, startupErr = openMainWindow(cacheDir)
		}
		if startupErr != nil {
			focus.ClearPending()
			reportStartupError(startupErr.Error())
			mygo.App.Quit()
			return
		}
		if mainWindow != nil {
			focus.SetWindow(mainWindow)
		} else {
			focus.ClearPending()
		}
		applog.Startup("window ready")
	})

	// MyGo quits by default when its last window closes.
	if err := mygo.App.Run(); err != nil {
		reportStartupError(WebviewError(cacheDir, err.Error()))
		return err
	}
	return startupErr
}

func prepareWebviewCache() (string, error) {
	elevated, err := winsec.IsElevated()
	if err != nil {
		return "", err
	}
	cacheDir, err := paths.WebviewCacheDir(elevated)
	if err != nil {
		return "", err
	}
	applog.Startup(fmt.Sprintf("starting elevated=%t cache=%s", elevated, cacheDir))
	if err := os.MkdirAll(cacheDir, 0o755); err != nil {
		return cacheDir, fmt.Errorf("无法创建界面缓存 %s: %v", cacheDir, err)
	}
	applog.Startup("cache directory ready")
	if err := os.Setenv("WEBVIEW2_USER_DATA_FOLDER", cacheDir); err != nil {
		return cacheDir, fmt.Errorf("无法设置界面缓存 %s: %w", cacheDir, err)
	}
	return cacheDir, nil
}

func openMainWindow(cacheDir string) (*mygo.Window, error) {
	if !mygo.WebViewAvailable() {
		return nil, errors.New(WebviewError(cacheDir, "WebView2 Runtime 不可用"))
	}
	window, err := RetryWebview(createMainWindow, func() { time.Sleep(time.Second) })
	if err != nil {
		return nil, errors.New(WebviewError(cacheDir, err.Error()))
	}
	return window, nil
}

func createMainWindow() (window *mygo.Window, err error) {
	// MyGo v1.0.0-beta.6 panics with this prefix on native creation errors.
	defer func() {
		if failure := recover(); failure != nil {
			message, ok := failure.(string)
			if !ok || !strings.HasPrefix(message, "mygo: cannot create window: ") {
				panic(failure)
			}
			err = errors.New(message)
		}
	}()
	return mygo.NewWindow(mygo.WindowOptions{
		Title:             "AGY Switch",
		URL:               "/",
		Width:             760,
		Height:            600,
		UseContentSize:    true,
		MinWidth:          560,
		MinHeight:         420,
		TitleBarStyle:     mygo.TitleBarHidden,
		HideWindowButtons: true,
		BackgroundColor:   "light-dark(#f4f4f6, #1a1a1e)",
	}), nil
}

func reportStartupError(message string) {
	applog.Startup(message)
	winsec.ShowError(message)
}
