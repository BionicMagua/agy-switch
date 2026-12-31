//go:build windows

// Package core 实现界面命令、登录状态查询和账号切换流程。
package core

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"golang.org/x/sys/windows"

	"agyswitch/internal/applog"
	"agyswitch/internal/launchconfig"
	"agyswitch/internal/login"
	"agyswitch/internal/paths"
	"agyswitch/internal/procs"
	"agyswitch/internal/profiles"
	"agyswitch/internal/stored"
	"agyswitch/internal/winsec"
)

// bom 是 UTF-8 BOM（U+FEFF）。
const bom = string(rune(0xFEFF))

// ProfileInfo 是界面展示的单个档案。
type ProfileInfo struct {
	Name    string         `json:"name"`
	SavedAt uint64         `json:"saved_at"`
	Summary stored.Summary `json:"summary"`
	HasADC  bool           `json:"has_adc"`
	Active  bool           `json:"active"`
}

// State 是 get_state 返回给界面的整体状态。
type State struct {
	Current        *stored.Summary `json:"current"`
	CurrentSource  *string         `json:"current_source"`
	Profiles       []ProfileInfo   `json:"profiles"`
	Active         *string         `json:"active"`
	DesktopRunning bool            `json:"desktop_running"`
	CliCount       int             `json:"cli_count"`
	LockedDesktop  bool            `json:"locked_desktop"`
	LockedCli      bool            `json:"locked_cli"`
	ProcessError   *string         `json:"process_error"`
	CurrentError   *string         `json:"current_error"`
	ProfileErrors  []string        `json:"profile_errors"`
}

// SwitchResult 是切换/登录新账号的结果。
type SwitchResult struct {
	BackupName       *string `json:"backup_name"`
	Warning          *string `json:"warning"`
	RestartedDesktop bool    `json:"restarted_desktop"`
	ClosedCli        int     `json:"closed_cli"`
}

// SaveResult 是保存档案的结果。
type SaveResult struct {
	Warning *string `json:"warning"`
}

// opMu：命令在后台线程执行，改动凭据或档案的操作一次只跑一个。
// GetState 与 GetLaunchSettings 不加锁（SwitchProfile 内部会调用 GetState）。
var opMu sync.Mutex

func ptr[T any](v T) *T { return &v }

// unwrapPath 去掉 *fs.PathError 的操作与路径前缀，与 Rust io::Error 的展示一致。
func unwrapPath(err error) error {
	var pe *fs.PathError
	if errors.As(err, &pe) {
		return pe.Err
	}
	return err
}

// removeFile 等价于 Rust fs::remove_file：只删除文件，不删除目录。
func removeFile(path string) error {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	return windows.DeleteFile(p)
}

// readString 等价于 fs::read_to_string(p).ok()：读取失败或不是 UTF-8 时为 nil。
func readString(path string) *string {
	data, err := os.ReadFile(path)
	if err != nil || !utf8.Valid(data) {
		return nil
	}
	return ptr(string(data))
}

// readOptionalADC 读取可选的 ADC 凭据文件；缺失、不可读或非有效 UTF-8 时返回 nil 与非阻塞警告。
func readOptionalADC(path string) (*string, *string) {
	data, err := os.ReadFile(path)
	if err != nil {
		redacted := paths.RedactPath(path)
		if errors.Is(err, fs.ErrNotExist) {
			return nil, ptr(fmt.Sprintf("未找到 ADC 文件（%s），本次保存未包含 ADC 凭据", redacted))
		}
		return nil, ptr(fmt.Sprintf("无法读取 ADC 文件（%s），本次保存未包含 ADC 凭据: %v", redacted, unwrapPath(err)))
	}
	if !utf8.Valid(data) {
		return nil, ptr(fmt.Sprintf("ADC 文件（%s）不是有效 UTF-8，本次保存未包含 ADC 凭据", paths.RedactPath(path)))
	}
	return ptr(string(data)), nil
}

// ---------- 状态 ----------

// GetState 读取当前登录、档案列表与进程状态。不加 opMu。
func GetState() (State, error) {
	snap, liveErr := login.ReadLiveSnapshot()
	var live, source *string
	if liveErr == nil {
		live, source = snap.Raw, snap.Source
	}
	saved, err := profiles.ReadAll()
	if err != nil {
		return State{}, err
	}
	last, hasLast := profiles.GetActive()
	p, pErr := procs.Current()
	state := BuildState(live, liveErr, saved, last, hasLast, p, pErr)
	state.CurrentSource = source
	return state, nil
}

// BuildState 汇总状态：当前登录、档案或进程查询任一失败都不隐藏其他信息。
func BuildState(live *string, liveErr error, saved []profiles.Loaded, lastActive string, hasLast bool, p procs.AppProcs, pErr error) State {
	var liveValue any
	hasLive := false
	var currentError *string
	if liveErr != nil {
		currentError = ptr(liveErr.Error())
	} else if live != nil {
		v, err := stored.Parse(*live, "当前登录")
		if err != nil {
			currentError = ptr(err.Error())
		} else {
			liveValue, hasLive = v, true
		}
	}
	var current *stored.Summary
	if hasLive {
		current = ptr(stored.Summarize(liveValue))
	}

	profileList := []ProfileInfo{}
	profileErrors := []string{}
	for _, l := range saved {
		if l.Err != nil {
			profileErrors = append(profileErrors, l.Err.Error())
			continue
		}
		prof := l.Profile
		v, err := stored.Parse(prof.TokenJSON, "档案")
		if err != nil {
			profileErrors = append(profileErrors, fmt.Sprintf("档案「%s」读取失败: %s", prof.Name, err))
			continue
		}
		profileList = append(profileList, ProfileInfo{
			Active:  hasLive && stored.SameLogin(liveValue, v),
			Name:    prof.Name,
			SavedAt: prof.SavedAt,
			Summary: stored.Summarize(v),
			HasADC:  prof.ADC != nil,
		})
	}
	sort.SliceStable(profileList, func(i, j int) bool {
		return strings.ToLower(profileList[i].Name) < strings.ToLower(profileList[j].Name)
	})

	var active *string
	if hasLast {
		for _, pi := range profileList {
			if pi.Active && pi.Name == lastActive {
				active = ptr(pi.Name)
				break
			}
		}
	}
	if active == nil {
		for _, pi := range profileList {
			if pi.Active {
				active = ptr(pi.Name)
				break
			}
		}
	}
	for i := range profileList {
		profileList[i].Active = active != nil && *active == profileList[i].Name
	}

	state := State{
		Current:       current,
		Profiles:      profileList,
		Active:        active,
		CurrentError:  currentError,
		ProfileErrors: profileErrors,
	}
	if pErr != nil {
		state.ProcessError = ptr(pErr.Error())
	} else {
		state.DesktopRunning = p.DesktopRunning()
		state.CliCount = p.CliCount()
		state.LockedDesktop = p.LockedDesktop
		state.LockedCli = p.LockedCli()
	}
	return state
}

// CheckSwitch：当前登录读不出来时，不强制就不切换（否则可能丢失未保存的登录）。
func CheckSwitch(s State, force bool) error {
	if !force && s.CurrentError != nil {
		return fmt.Errorf("无法读取当前登录: %s。可点击「强制切换」忽略当前登录", *s.CurrentError)
	}
	return nil
}

// CliKeepWarning 提示保留的 CLI 会话可能写回旧账号。
func CliKeepWarning(n int) string {
	return fmt.Sprintf("新开的 CLI 和桌面端会直接使用新账号；仍在运行的 %d 个 CLI 会话未关闭，它们刷新 token 时可能写回旧账号，必要时请重开这些会话。", n)
}

// ---------- 进程管理 ----------

// LaunchApp 启动 Antigravity，并确认它持续运行。
func LaunchApp() error {
	exe, err := procs.RequireApp()
	if err != nil {
		return err
	}
	settings, err := launchconfig.Load()
	if err != nil {
		return err
	}
	elevated, err := winsec.IsElevated()
	if err != nil {
		return err
	}
	cmd, err := launchconfig.Command(exe, settings, elevated)
	if err != nil {
		return err
	}
	if elevated {
		if _, err := cmd.Output(); err != nil {
			var exitErr *exec.ExitError
			if errors.As(err, &exitErr) {
				return errors.New("无法经桌面启动 Antigravity，请用普通权限运行 AGY Switch 后重试")
			}
			return fmt.Errorf("无法经桌面启动 Antigravity: %v", err)
		}
	} else {
		if err := cmd.Start(); err != nil {
			return fmt.Errorf("无法启动 Antigravity: %v", err)
		}
		_ = cmd.Process.Release()
	}
	// 创建启动进程不等于应用已经运行，避免失败时仍提示“已切换”。
	for i := 0; i < 30; i++ {
		p, err := procs.Current()
		if err != nil {
			return err
		}
		if p.DesktopRunning() {
			time.Sleep(300 * time.Millisecond)
			p, err := procs.Current()
			if err != nil {
				return err
			}
			if p.DesktopRunning() {
				return nil
			}
		}
		time.Sleep(200 * time.Millisecond)
	}
	return errors.New("已发出启动请求，但未检测到 Antigravity 持续运行。账号档案仍保留，请手动打开 Antigravity 后重试")
}

// FinishRestart：应用已关闭后，后续写入失败也要尝试重新打开，保留原始错误。
func FinishRestart(op error, restart bool, launch func() error) error {
	if !restart {
		return op
	}
	launched := launch()
	switch {
	case op == nil:
		return launched
	case launched == nil:
		return fmt.Errorf("%s。已重新打开 Antigravity", op)
	default:
		return fmt.Errorf("%s。重新打开也失败: %s", op, launched)
	}
}

// ---------- 凭据清理与 ADC ----------

func removeIfExists(path string) error {
	if err := removeFile(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("删除 %s 失败: %v", paths.RedactPath(path), err)
	}
	return nil
}

// ClearFallback 清理降级文件与 Keyring 超时标记，保证只有凭据管理器一个数据源。
func ClearFallback() error {
	for _, f := range []func() (string, error){
		paths.DesktopFallbackFile,
		paths.CliFallbackFile,
		paths.KeyringMarker,
		paths.CliKeyringMarker,
	} {
		p, err := f()
		if err != nil {
			return err
		}
		if err := removeIfExists(p); err != nil {
			return err
		}
	}
	return nil
}

// equalFoldASCII 等价于 Rust 的 str::eq_ignore_ascii_case。
func equalFoldASCII(a, b string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := 0; i < len(a); i++ {
		x, y := a[i], b[i]
		if 'A' <= x && x <= 'Z' {
			x += 'a' - 'A'
		}
		if 'A' <= y && y <= 'Z' {
			y += 'a' - 'A'
		}
		if x != y {
			return false
		}
	}
	return true
}

// Truthy：ADC 模式在启动时优先于 Keyring，开启时清空凭据也会被 ADC 账号自动登录。
func Truthy(v string) bool {
	v = strings.TrimSpace(v)
	if v == "" {
		return false
	}
	for _, x := range []string{"0", "false", "no", "off"} {
		if equalFoldASCII(v, x) {
			return false
		}
	}
	return true
}

// ADCEnabled 检查环境变量与 Antigravity 配置中的 ADC 开关。
func ADCEnabled() bool {
	for _, k := range []string{"AGY_ADC_AUTH", "AGY_CDE_SEAMLESS_AUTH"} {
		if v, ok := os.LookupEnv(k); ok && utf8.ValidString(v) && Truthy(v) {
			return true
		}
	}
	dir, err := paths.GeminiDir()
	if err != nil {
		return false
	}
	s := readString(filepath.Join(dir, "config", "config.json"))
	if s == nil {
		return false
	}
	v, err := stored.Parse(strings.TrimLeft(*s, bom), "Antigravity 配置")
	if err != nil {
		return false
	}
	// 等价于 v["user_settings"]["enable_adc"].as_bool()：任一层不是 object 都视为未开启。
	root, _ := v.(map[string]any)
	settings, _ := root["user_settings"].(map[string]any)
	enabled, _ := settings["enable_adc"].(bool)
	return enabled
}

// ---------- 回存 ----------

// BackupLive 把当前实际登录（含刷新/轮换后的 token）回存到与之身份一致的档案。
// 未匹配的登录另建档案，绝不按 active.txt 覆盖上次选择的账号。
func BackupLive() (*profiles.Profile, error) {
	live, err := login.ReadLive()
	if err != nil {
		return nil, err
	}
	if live == nil {
		return nil, nil
	}
	liveValue, err := stored.Parse(*live, "当前登录")
	if err != nil {
		return nil, err
	}
	// 用同一份快照匹配和回存，避免两次读取之间 CLI 完成手动登录。
	saved, err := profiles.ReadAll()
	if err != nil {
		return nil, err
	}
	last, hasLast := profiles.GetActive()
	state := BuildState(live, nil, saved, last, hasLast, procs.AppProcs{}, nil)
	var old profiles.Profile
	if state.Active != nil {
		old, err = profiles.Load(*state.Active)
		if err != nil {
			return nil, err
		}
	} else {
		email := stored.Summarize(liveValue).Email
		name, err := profiles.BackupName(email, profiles.Exists)
		if err != nil {
			return nil, err
		}
		old = profiles.Profile{Name: name, SavedAt: applog.Now()}
		if ADCEnabled() {
			p, err := paths.ADCFile()
			if err != nil {
				return nil, err
			}
			old.ADC = readString(p)
		}
	}
	old.TokenJSON = *live
	old.SavedAt = applog.Now()
	if old.ADC != nil {
		p, err := paths.ADCFile()
		if err != nil {
			return nil, err
		}
		if s := readString(p); s != nil {
			old.ADC = s
		}
	}
	if err := profiles.Store(old); err != nil {
		return nil, err
	}
	return &old, nil
}

// ---------- 命令 ----------

// SaveProfile 把当前登录保存为档案。
func SaveProfile(name string, includeADC bool) (SaveResult, error) {
	opMu.Lock()
	defer opMu.Unlock()
	if err := profiles.ValidName(name); err != nil {
		return SaveResult{}, err
	}
	live, err := login.ReadLive()
	if err != nil {
		return SaveResult{}, err
	}
	if live == nil {
		return SaveResult{}, errors.New("当前没有有效登录：请先在 Antigravity 中登录，再保存")
	}
	tokenJSON := *live
	exists, err := profiles.Exists(name)
	if err != nil {
		return SaveResult{}, err
	}
	if exists {
		old, err := profiles.Load(name)
		if err != nil {
			return SaveResult{}, err
		}
		a, err := stored.Parse(old.TokenJSON, "档案")
		if err != nil {
			return SaveResult{}, err
		}
		b, err := stored.Parse(tokenJSON, "当前登录")
		if err != nil {
			return SaveResult{}, err
		}
		if !stored.SameLogin(a, b) {
			return SaveResult{}, errors.New("此名称已用于其他账号或项目，请给新账号使用不同的档案名")
		}
	}
	var adc *string
	var warning *string
	if includeADC {
		p, err := paths.ADCFile()
		if err != nil {
			return SaveResult{}, err
		}
		adc, warning = readOptionalADC(p)
	}
	if err := profiles.Store(profiles.Profile{
		Name:      name,
		SavedAt:   applog.Now(),
		TokenJSON: tokenJSON,
		ADC:       adc,
	}); err != nil {
		return SaveResult{}, err
	}
	if err := profiles.SetActive(name); err != nil {
		return SaveResult{}, err
	}
	return SaveResult{Warning: warning}, nil
}

// DeleteProfile 删除档案；若它是上次选择的档案，同时清除 active.txt。
func DeleteProfile(name string) error {
	opMu.Lock()
	defer opMu.Unlock()
	path, err := profiles.Path(name)
	if err != nil {
		return err
	}
	if err := removeFile(path); err != nil {
		return err
	}
	if last, ok := profiles.GetActive(); ok && last == name {
		af, err := paths.ActiveFile()
		if err != nil {
			return err
		}
		_ = removeFile(af)
	}
	return nil
}

// SwitchProfile 切换到指定档案：停止进程、回存当前登录、写入目标凭据并重启桌面端。
func SwitchProfile(name string, policy procs.CliPolicy, force bool) (SwitchResult, error) {
	opMu.Lock()
	defer opMu.Unlock()
	target, err := profiles.Load(name)
	if err != nil {
		return SwitchResult{}, err
	}
	tv, err := stored.Parse(target.TokenJSON, "目标档案")
	if err != nil {
		return SwitchResult{}, err
	}
	if !stored.HasValidToken(tv) {
		return SwitchResult{}, errors.New("目标档案没有登录凭据，请重新登录并保存")
	}
	if winsec.MaxBlob < len(target.TokenJSON) {
		return SwitchResult{}, errors.New("档案凭据超过 Windows 单条凭据长度上限")
	}

	if !force {
		s, err := GetState()
		if err != nil {
			return SwitchResult{}, err
		}
		if err := CheckSwitch(s, false); err != nil {
			return SwitchResult{}, err
		}
	}
	if ADCEnabled() && target.ADC == nil {
		return SwitchResult{}, errors.New("Antigravity 已开启 ADC 登录，启动时会优先用 ADC 账号，切换到不含 ADC 的档案不会生效。请先在 Antigravity 中关闭 ADC 再切换")
	}

	// 1. 停止进程，避免旧进程把刷新后的 token 回写覆盖
	p, err := procs.Current()
	if err != nil {
		return SwitchResult{}, err
	}
	pids, wasDesktop, closeCli, err := procs.PlanStop(p, policy)
	if err != nil {
		return SwitchResult{}, err
	}
	if wasDesktop {
		if _, err := procs.RequireApp(); err != nil {
			return SwitchResult{}, err
		}
		if _, err := launchconfig.Load(); err != nil {
			return SwitchResult{}, err
		}
	}
	if len(pids) != 0 {
		applog.Startup("switch: stopping processes")
	}
	if err := procs.StopPids(pids); err != nil {
		return SwitchResult{}, err
	}

	outcome := SwitchResult{RestartedDesktop: wasDesktop}
	if closeCli {
		outcome.ClosedCli = len(p.CliPIDs)
	}
	result := func() error {
		// 2. 根据实际登录身份回存，绝不把手动登录的 B 账号覆盖进 A 档案。
		old, err := BackupLive()
		switch {
		case err == nil && old != nil:
			outcome.BackupName = ptr(old.Name)
			if old.Name == name {
				target = *old
			}
		case err == nil:
		case force:
			outcome.Warning = ptr(fmt.Sprintf("已强制切换；当前登录未能备份: %s", err))
		default:
			return err
		}

		// 3. 写入目标凭据，并清理会造成"双数据源"的残留
		if err := winsec.CredWrite(paths.CredTarget, paths.CredUser, []byte(target.TokenJSON)); err != nil {
			return err
		}
		if err := ClearFallback(); err != nil {
			return err
		}
		if target.ADC != nil {
			adcPath, err := paths.ADCFile()
			if err != nil {
				return err
			}
			if err := os.MkdirAll(filepath.Dir(adcPath), 0o777); err != nil {
				return unwrapPath(err)
			}
			if err := os.WriteFile(adcPath, []byte(*target.ADC), 0o666); err != nil {
				return unwrapPath(err)
			}
		}
		return profiles.SetActive(name)
	}()
	applog.Startup("switch: credential update finished; completing restart")
	if err := FinishRestart(result, wasDesktop, LaunchApp); err != nil {
		return SwitchResult{}, err
	}
	if policy == procs.Keep && p.CliCount() > 0 {
		cliWarn := CliKeepWarning(p.CliCount())
		if outcome.Warning != nil {
			outcome.Warning = ptr(*outcome.Warning + "；" + cliWarn)
		} else {
			outcome.Warning = ptr(cliWarn)
		}
	}
	return outcome, nil
}

// LoginNew 登录新账号：回存当前账号后只清除本机凭据并重启 Antigravity。
// 不调用 Antigravity 的退出登录，因此不会吊销已保存档案里的 token。
func LoginNew(policy procs.CliPolicy) (SwitchResult, error) {
	opMu.Lock()
	defer opMu.Unlock()
	if ADCEnabled() {
		return SwitchResult{}, errors.New("Antigravity 已开启 ADC 登录，清除凭据后仍会自动用 ADC 账号登录。请先在 Antigravity 中关闭 ADC 再试")
	}
	p, err := procs.Current()
	if err != nil {
		return SwitchResult{}, err
	}
	pids, _, closeCli, err := procs.PlanStop(p, policy)
	if err != nil {
		return SwitchResult{}, err
	}
	if _, err := procs.RequireApp(); err != nil {
		return SwitchResult{}, err
	}
	if _, err := launchconfig.Load(); err != nil {
		return SwitchResult{}, err
	}

	if err := procs.StopPids(pids); err != nil {
		return SwitchResult{}, err
	}
	outcome := SwitchResult{RestartedDesktop: true}
	if closeCli {
		outcome.ClosedCli = len(p.CliPIDs)
	}
	result := func() error {
		// 进程退出后再回存一次，拿到最后刷新的 token。
		old, err := BackupLive()
		if err != nil {
			return err
		}
		if old != nil {
			outcome.BackupName = ptr(old.Name)
		}
		if err := winsec.CredDelete(paths.CredTarget); err != nil {
			return err
		}
		if err := ClearFallback(); err != nil {
			return err
		}
		live, err := login.ReadLive()
		if err != nil {
			return err
		}
		if live != nil {
			return errors.New("本地凭据未能清除，Antigravity 未重启")
		}
		af, err := paths.ActiveFile()
		if err != nil {
			return err
		}
		_ = removeFile(af)
		return nil
	}()
	if err := FinishRestart(result, true, LaunchApp); err != nil {
		return SwitchResult{}, err
	}
	if policy == procs.Keep && p.CliCount() > 0 {
		outcome.Warning = ptr(CliKeepWarning(p.CliCount()))
	}
	return outcome, nil
}

// Launch 打开 Antigravity。
func Launch() error {
	opMu.Lock()
	defer opMu.Unlock()
	return LaunchApp()
}

// GetLaunchSettings 读取启动设置。不加 opMu。
func GetLaunchSettings() (launchconfig.LaunchSettings, error) {
	return launchconfig.Load()
}

// SetDebugMode 保存调试模式开关。
func SetDebugMode(enabled bool) (launchconfig.LaunchSettings, error) {
	opMu.Lock()
	defer opMu.Unlock()
	settings := launchconfig.LaunchSettings{DebugMode: enabled}
	if err := launchconfig.Save(settings); err != nil {
		return launchconfig.LaunchSettings{}, err
	}
	return settings, nil
}

// RestartApp 重启桌面端（保留 CLI）。
func RestartApp() error {
	opMu.Lock()
	defer opMu.Unlock()
	p, err := procs.Current()
	if err != nil {
		return err
	}
	pids, _, _, err := procs.PlanStop(p, procs.Keep)
	if err != nil {
		return err
	}
	if _, err := procs.RequireApp(); err != nil {
		return err
	}
	if _, err := launchconfig.Load(); err != nil {
		return err
	}
	if err := procs.StopPids(pids); err != nil {
		return err
	}
	return LaunchApp()
}
