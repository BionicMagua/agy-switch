// Package apperr provides centralized, user-friendly Simplified Chinese error
// translation and diagnostic formatting for AGY Switch backend packages.
package apperr

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
)

// Kind identifies the semantic category of a backend error.
type Kind string

const (
	KindDPAPIProtect      Kind = "dpapi_protect"
	KindDPAPIUnprotect    Kind = "dpapi_unprotect"
	KindCredRead          Kind = "cred_read"
	KindCredWrite         Kind = "cred_write"
	KindCredDelete        Kind = "cred_delete"
	KindProcessPrivilege  Kind = "process_privilege"
	KindProcessIntegrity  Kind = "process_integrity"
	KindInvalidCliPolicy  Kind = "invalid_cli_policy"
	KindProcessEnum       Kind = "process_enum"
	KindProcessStop       Kind = "process_stop"
	KindAppNotFound       Kind = "app_not_found"
	KindLaunchConfigRead  Kind = "launch_config_read"
	KindLaunchConfigUTF8  Kind = "launch_config_utf8"
	KindLaunchConfigWrite Kind = "launch_config_write"
	KindProfileRead       Kind = "profile_read"
	KindProfileDecode     Kind = "profile_decode"
	KindProfileEncode     Kind = "profile_encode"
	KindProfileWrite      Kind = "profile_write"
	KindProfileList       Kind = "profile_list"
	KindProfileDelete     Kind = "profile_delete"
	KindActiveWrite       Kind = "active_write"
	KindProfileDirCreate  Kind = "profile_dir_create"
	KindADCWrite          Kind = "adc_write"
	KindFallbackClean     Kind = "fallback_clean"
	KindLoginFileStat     Kind = "login_file_stat"
	KindLaunchApp         Kind = "launch_app"
	KindCredentialsRemain Kind = "credentials_remain"
	KindInvalidArgs       Kind = "invalid_args"
	KindOS                Kind = "os"
	KindJSON              Kind = "json"
)

// Sentinel errors for callers and unit tests using errors.Is.
var (
	ErrInvalidCliPolicy  = errors.New("invalid cli policy")
	ErrInvalidUTF8       = errors.New("invalid utf-8")
	ErrProfileCorrupt    = errors.New("profile corrupt")
	ErrCredentialsRemain = errors.New("credentials remain after clear")
	ErrAppNotFound       = errors.New("app not found")
	ErrInvalidArgs       = errors.New("invalid args")
)

// Common Windows error codes checked across platforms.
const (
	winErrFileNotFound     uint32 = 2
	winErrPathNotFound     uint32 = 3
	winErrAccessDenied     uint32 = 5
	winErrSharingViolation uint32 = 32
	winErrLockViolation    uint32 = 33
	winErrDiskFull         uint32 = 112
)

// Error is a typed backend error that carries both a user-facing Simplified
// Chinese recovery message and technical diagnostic details for application logs.
type Error struct {
	Kind        Kind
	Op          string
	Code        uint32
	HasCode     bool
	Err         error
	UserMsg     string
	InternalMsg string
	Detail      string
}

func (e *Error) Error() string {
	if e.InternalMsg != "" {
		return e.InternalMsg
	}
	return e.UserMsg
}

// UserMessage returns the UI-safe Simplified Chinese message without raw API
// names, numeric error codes, English OS errors, or user directory paths.
func (e *Error) UserMessage() string {
	return e.UserMsg
}

func (e *Error) Unwrap() error {
	return e.Err
}

// Diagnostic formats the underlying technical error details for applog.
func (e *Error) Diagnostic() string {
	var parts []string
	if e.Op != "" {
		parts = append(parts, e.Op)
	} else if e.Kind != "" {
		parts = append(parts, string(e.Kind))
	}
	if e.HasCode {
		parts = append(parts, fmt.Sprintf("code=%d", e.Code))
	}
	if e.Detail != "" {
		parts = append(parts, e.Detail)
	}
	if e.Err != nil {
		parts = append(parts, e.Err.Error())
	}
	if len(parts) == 0 {
		return e.UserMsg
	}
	return strings.Join(parts, ": ")
}

// Win32 wraps a Win32 API failure with a localized Chinese recovery message
// while preserving the API name, numeric error code, and underlying error.
func Win32(kind Kind, apiName string, err error) *Error {
	code, hasCode := extractErrno(err)
	return &Error{
		Kind:    kind,
		Op:      apiName,
		Code:    code,
		HasCode: hasCode,
		Err:     err,
		UserMsg: win32UserMessage(kind, code, hasCode),
	}
}

func win32UserMessage(kind Kind, code uint32, hasCode bool) string {
	switch kind {
	case KindDPAPIProtect:
		return "无法使用 Windows 安全存储加密档案数据，请确认当前 Windows 用户会话正常，必要时注销重新登录或重启电脑后重试"
	case KindDPAPIUnprotect:
		return "无法解密本地档案，可能是档案文件已损坏，或该档案由其他 Windows 用户或设备加密。请重新登录对应账号并重新保存档案"
	case KindCredRead:
		if hasCode && code == winErrAccessDenied {
			return "没有权限读取 Windows 凭据管理器中的登录信息，请确认以当前登录用户运行并检查安全软件拦截后重试"
		}
		return "无法读取 Windows 凭据管理器中的登录信息，请确认 Windows 凭据管理器服务正常运行，或重新登录后重试"
	case KindCredWrite:
		if hasCode && code == winErrAccessDenied {
			return "没有权限将登录凭据写入 Windows 凭据管理器，请检查安全软件拦截或以当前登录用户重新打开应用后重试"
		}
		return "无法将登录凭据写入 Windows 凭据管理器，请关闭可能占用凭据的程序或检查 Windows 凭据管理器服务状态后重试"
	case KindCredDelete:
		if hasCode && code == winErrAccessDenied {
			return "没有权限清除 Windows 凭据管理器中的旧登录信息，请关闭相关进程或前往 Windows 凭据管理器手动删除后重试"
		}
		return "无法清除 Windows 凭据管理器中的旧登录信息，请关闭 Antigravity 相关进程，或前往 Windows 凭据管理器手动删除后重试"
	case KindProcessPrivilege:
		return "无法检查当前进程权限，请尝试以普通用户权限重新打开 AGY Switch"
	case KindProcessIntegrity:
		return "无法检查当前进程安全级别，请尝试重新打开 AGY Switch"
	case KindProcessEnum:
		return "无法检查 Antigravity 运行状态，请确认未被安全软件拦截，稍后重试或重新打开 AGY Switch"
	default:
		return "Windows 系统操作失败，请稍后重试或重新打开 AGY Switch"
	}
}

// InvalidCliPolicy returns a localized error for unsupported cliPolicy values.
func InvalidCliPolicy(value string) *Error {
	return &Error{
		Kind:    KindInvalidCliPolicy,
		Op:      "procs.ParseCliPolicy",
		Err:     ErrInvalidCliPolicy,
		Detail:  fmt.Sprintf("invalid cliPolicy=%q", value),
		UserMsg: "无效的 CLI 处理策略，请选择「保留 CLI」或「关闭 CLI」后重试",
	}
}

// AppNotFound returns a localized error when Antigravity.exe cannot be located.
func AppNotFound(exePath string) *Error {
	return &Error{
		Kind:    KindAppNotFound,
		Op:      "procs.RequireApp",
		Err:     ErrAppNotFound,
		Detail:  "missing " + exePath,
		UserMsg: "未找到 Antigravity 桌面版，请确认已安装 Antigravity 后重试",
	}
}

// ProcessStop wraps a failure invoking taskkill to stop Antigravity processes.
func ProcessStop(err error) *Error {
	code, hasCode := extractErrno(err)
	return &Error{
		Kind:    KindProcessStop,
		Op:      "procs.StopPids",
		Code:    code,
		HasCode: hasCode,
		Err:     err,
		UserMsg: "无法关闭 Antigravity 相关进程，请手动退出 Antigravity 和 agy CLI 后重试",
	}
}

// LaunchConfigRead wraps an OS error reading launch.json.
func LaunchConfigRead(err error) *Error {
	code, hasCode := extractErrno(err)
	return &Error{
		Kind:    KindLaunchConfigRead,
		Op:      "launchconfig.ReadAt",
		Code:    code,
		HasCode: hasCode,
		Err:     err,
		UserMsg: "读取启动设置失败：" + osReason(err, code, hasCode, "无法访问 launch.json，请检查文件权限、关闭占用程序，或删除 launch.json 以重置默认设置"),
	}
}

// LaunchConfigUTF8 returns a localized error when launch.json contains invalid UTF-8.
func LaunchConfigUTF8() *Error {
	return &Error{
		Kind:    KindLaunchConfigUTF8,
		Op:      "launchconfig.ReadAt",
		Err:     ErrInvalidUTF8,
		Detail:  "launch.json contains invalid UTF-8 bytes",
		UserMsg: "读取启动设置失败：launch.json 编码无效（不是有效的 UTF-8 文件），请检查文件内容或删除 launch.json 以重置默认设置",
	}
}

// LaunchConfigWrite wraps an OS or serialization error saving launch.json.
func LaunchConfigWrite(err error) *Error {
	code, hasCode := extractErrno(err)
	return &Error{
		Kind:    KindLaunchConfigWrite,
		Op:      "launchconfig.WriteAt",
		Code:    code,
		HasCode: hasCode,
		Err:     err,
		UserMsg: "保存启动设置失败: " + osReason(err, code, hasCode, "无法写入 launch.json，请检查目录权限、磁盘空间或关闭占用该文件的程序后重试"),
	}
}

// ProfileRead wraps an OS error reading a profile file.
func ProfileRead(err error) *Error {
	code, hasCode := extractErrno(err)
	return &Error{
		Kind:    KindProfileRead,
		Op:      "profiles.loadFile",
		Code:    code,
		HasCode: hasCode,
		Err:     err,
		UserMsg: "读取档案失败: " + osReasonForProfileRead(err, code, hasCode),
	}
}

// ProfileDecode wraps a JSON/UTF-8 decode error when loading a profile.
func ProfileDecode(err error) *Error {
	return &Error{
		Kind:    KindProfileDecode,
		Op:      "profiles.decode",
		Err:     fmt.Errorf("%w: %w", ErrProfileCorrupt, err),
		UserMsg: "档案损坏：档案内容格式无效，请删除该档案后重新登录并保存",
	}
}

// ProfileEncode wraps a JSON serialization error when storing a profile.
func ProfileEncode(err error) *Error {
	return &Error{
		Kind:    KindProfileEncode,
		Op:      "profiles.encode",
		Err:     err,
		UserMsg: "保存档案失败: 档案数据格式化失败，请重试",
	}
}

// ProfileWrite wraps an OS error writing or renaming a profile file.
func ProfileWrite(err error) *Error {
	code, hasCode := extractErrno(err)
	return &Error{
		Kind:    KindProfileWrite,
		Op:      "profiles.Store",
		Code:    code,
		HasCode: hasCode,
		Err:     err,
		UserMsg: "保存档案失败: " + osReason(err, code, hasCode, "无法写入档案文件，请检查目录权限、磁盘空间或关闭占用程序后重试"),
	}
}

// ProfileList wraps an OS error listing the profiles directory.
func ProfileList(err error) *Error {
	code, hasCode := extractErrno(err)
	return &Error{
		Kind:    KindProfileList,
		Op:      "profiles.ReadAll",
		Code:    code,
		HasCode: hasCode,
		Err:     err,
		UserMsg: "读取档案列表失败: " + osReason(err, code, hasCode, "无法访问档案目录，请检查目录权限或安全软件拦截后重试"),
	}
}

// ProfileDelete wraps an OS error deleting a profile file.
func ProfileDelete(err error) *Error {
	code, hasCode := extractErrno(err)
	return &Error{
		Kind:    KindProfileDelete,
		Op:      "core.DeleteProfile",
		Code:    code,
		HasCode: hasCode,
		Err:     err,
		UserMsg: "删除档案失败: " + osReasonForDelete(err, code, hasCode),
	}
}

// ActiveWrite wraps an OS error updating active.txt.
func ActiveWrite(err error) *Error {
	code, hasCode := extractErrno(err)
	return &Error{
		Kind:    KindActiveWrite,
		Op:      "profiles.SetActive",
		Code:    code,
		HasCode: hasCode,
		Err:     err,
		UserMsg: "保存当前档案状态失败: " + osReason(err, code, hasCode, "无法写入状态文件，请检查目录权限或关闭占用程序后重试"),
	}
}

// ProfileDirCreate wraps an OS error creating the profiles storage directory.
func ProfileDirCreate(err error) *Error {
	code, hasCode := extractErrno(err)
	return &Error{
		Kind:    KindProfileDirCreate,
		Op:      "paths.ProfilesDir",
		Code:    code,
		HasCode: hasCode,
		Err:     err,
		UserMsg: "创建档案目录失败: " + osReason(err, code, hasCode, "无法创建本地档案目录，请检查目录权限或磁盘空间后重试"),
	}
}

// ADCWrite wraps an OS error creating the ADC directory or writing the ADC file.
func ADCWrite(err error) *Error {
	code, hasCode := extractErrno(err)
	return &Error{
		Kind:    KindADCWrite,
		Op:      "core.SwitchProfile.ADC",
		Code:    code,
		HasCode: hasCode,
		Err:     err,
		UserMsg: "写入 ADC 凭据失败: " + osReason(err, code, hasCode, "无法写入 ADC 凭据文件，请检查目录权限、磁盘空间或关闭占用程序后重试"),
	}
}

// FallbackClean wraps an OS error removing a fallback token/marker file.
// InternalMsg preserves the legacy path-prefixed format for internal tests,
// while UserMessage strips the full user path for frontend display.
func FallbackClean(path string, err error) *Error {
	code, hasCode := extractErrno(err)
	reason := osReasonForDelete(err, code, hasCode)
	base := baseName(path)
	return &Error{
		Kind:        KindFallbackClean,
		Op:          "core.ClearFallback",
		Code:        code,
		HasCode:     hasCode,
		Err:         err,
		Detail:      path,
		InternalMsg: fmt.Sprintf("删除 %s 失败: %s", path, reason),
		UserMsg:     fmt.Sprintf("清理本地登录缓存文件（%s）失败：%s", base, reason),
	}
}

func baseName(path string) string {
	idx := strings.LastIndexAny(path, `/\`)
	if idx >= 0 && idx+1 < len(path) {
		return path[idx+1:]
	}
	return filepath.Base(path)
}

// LoginFileStat wraps an OS error checking a fallback login file.
func LoginFileStat(path string, err error) *Error {
	code, hasCode := extractErrno(err)
	return &Error{
		Kind:    KindLoginFileStat,
		Op:      "login.ReadLiveSnapshot",
		Code:    code,
		HasCode: hasCode,
		Err:     err,
		Detail:  path,
		UserMsg: "无法检查本地登录文件状态：" + osReason(err, code, hasCode, "请检查文件权限或关闭占用程序后重试"),
	}
}

// LaunchAppDesktop wraps an error launching Antigravity through the desktop shell.
func LaunchAppDesktop(err error) *Error {
	code, hasCode := extractErrno(err)
	return &Error{
		Kind:    KindLaunchApp,
		Op:      "core.LaunchApp.elevated",
		Code:    code,
		HasCode: hasCode,
		Err:     err,
		UserMsg: "无法经桌面启动 Antigravity，请用普通权限运行 AGY Switch，或手动打开 Antigravity 后重试",
	}
}

// LaunchAppStart wraps an error starting Antigravity directly.
func LaunchAppStart(err error) *Error {
	code, hasCode := extractErrno(err)
	return &Error{
		Kind:    KindLaunchApp,
		Op:      "core.LaunchApp.start",
		Code:    code,
		HasCode: hasCode,
		Err:     err,
		UserMsg: "无法启动 Antigravity，请确认已正确安装且未被安全软件拦截，或手动打开 Antigravity 后重试",
	}
}

// CredentialsRemain returns the error used by LoginNew when credentials still
// exist after clearing; Antigravity is intentionally not restarted.
func CredentialsRemain() *Error {
	return &Error{
		Kind:    KindCredentialsRemain,
		Op:      "core.LoginNew",
		Err:     ErrCredentialsRemain,
		UserMsg: "本地凭据未能清除，Antigravity 未重启。请关闭可能仍在运行的相关进程，或前往 Windows 凭据管理器手动删除凭据后重试",
	}
}

// InvalidArgs wraps a frontend command JSON argument decoding error.
func InvalidArgs(cmd string, err error) *Error {
	return &Error{
		Kind:    KindInvalidArgs,
		Op:      "bridge.decodeArgs:" + cmd,
		Err:     fmt.Errorf("%w: %w", ErrInvalidArgs, err),
		UserMsg: fmt.Sprintf("%s 参数无效: 请求数据不是有效的 JSON 格式，请重试", cmd),
	}
}

func osReasonForProfileRead(err error, code uint32, hasCode bool) string {
	if errors.Is(err, os.ErrNotExist) || (hasCode && (code == winErrFileNotFound || code == winErrPathNotFound)) {
		return "档案文件不存在，可能已被删除或移动，请刷新列表后重试"
	}
	return osReason(err, code, hasCode, "档案文件无法访问或正被其他程序占用，请关闭占用程序后重试")
}

func osReasonForDelete(err error, code uint32, hasCode bool) string {
	if errors.Is(err, os.ErrNotExist) || (hasCode && (code == winErrFileNotFound || code == winErrPathNotFound)) {
		return "文件不存在，可能已被删除，请刷新后重试"
	}
	if errors.Is(err, os.ErrPermission) || (hasCode && code == winErrAccessDenied) {
		return "没有权限删除文件，请检查文件权限或安全软件拦截后重试"
	}
	if hasCode && (code == winErrSharingViolation || code == winErrLockViolation) {
		return "文件正被其他程序占用，请关闭 Antigravity 或相关进程后重试"
	}
	return "无法删除文件，可能正被其他程序占用或权限不足，请关闭相关进程后重试"
}

func osReason(err error, code uint32, hasCode bool, fallback string) string {
	if errors.Is(err, os.ErrPermission) || (hasCode && code == winErrAccessDenied) {
		return "没有访问权限，请检查文件或目录权限及安全软件拦截后重试"
	}
	if hasCode && (code == winErrSharingViolation || code == winErrLockViolation) {
		return "文件正被其他程序占用，请关闭相关程序后重试"
	}
	if hasCode && code == winErrDiskFull {
		return "磁盘空间不足，请清理磁盘空间后重试"
	}
	if errors.Is(err, os.ErrNotExist) || (hasCode && (code == winErrFileNotFound || code == winErrPathNotFound)) {
		return "目标文件或目录不存在，请确认路径有效后重试"
	}
	return fallback
}

// Diagnostic extracts technical diagnostic details from err (walking any
// wrapped errors) for writing to the application log.
func Diagnostic(err error) string {
	if err == nil {
		return ""
	}
	var parts []string
	collectDiagnostics(err, &parts)
	if len(parts) > 0 {
		return strings.Join(parts, " | ")
	}
	return err.Error()
}

func collectDiagnostics(err error, parts *[]string) {
	if err == nil {
		return
	}
	if ae, ok := err.(*Error); ok {
		*parts = append(*parts, ae.Diagnostic())
		return
	}
	type multiUnwrap interface{ Unwrap() []error }
	if mu, ok := err.(multiUnwrap); ok {
		for _, child := range mu.Unwrap() {
			collectDiagnostics(child, parts)
		}
		return
	}
	if inner := errors.Unwrap(err); inner != nil {
		collectDiagnostics(inner, parts)
	}
}

// Translate converts err into a sanitized, user-facing Simplified Chinese error
// suitable for returning across the frontend boundary.
func Translate(err error) error {
	if err == nil {
		return nil
	}
	if ae, ok := err.(*Error); ok {
		return errors.New(Sanitize(ae.UserMessage()))
	}
	// If err wraps one or more *Error values (e.g. fmt.Errorf("档案「x」读取失败: %w", ae)
	// or FinishRestart), preserve the outer Chinese context while swapping any
	// InternalMsg with its UI-safe UserMessage and sanitizing user paths.
	if hasAppError(err) {
		msg := replaceInternalMessages(err, err.Error())
		return errors.New(Sanitize(msg))
	}
	// Fallback translation for any raw system, JSON, or exec error that bypassed
	// a package-level constructor.
	var syntaxErr *json.SyntaxError
	var typeErr *json.UnmarshalTypeError
	if errors.As(err, &syntaxErr) || errors.As(err, &typeErr) {
		return errors.New("数据格式无效（JSON 解析失败），请检查相关文件或重试")
	}
	var execErr *exec.Error
	if errors.As(err, &execErr) {
		return errors.New("无法启动所需系统程序，请检查系统环境或安全软件设置后重试")
	}
	var pathErr *os.PathError
	var linkErr *os.LinkError
	var errno syscall.Errno
	code, hasCode := extractErrno(err)
	if errors.As(err, &pathErr) || errors.As(err, &linkErr) || errors.As(err, &errno) || hasCode {
		return errors.New("系统文件操作失败：" + osReason(err, code, hasCode, "请检查文件权限、占用情况或磁盘空间后重试"))
	}
	return errors.New(Sanitize(err.Error()))
}

// LogAndTranslate records technical diagnostic details via logFn (if non-nil)
// and returns the translated user-facing error.
func LogAndTranslate(logFn func(context, detail string), context string, err error) error {
	if err == nil {
		return nil
	}
	if logFn != nil {
		logFn(context, Diagnostic(err))
	}
	return Translate(err)
}

func hasAppError(err error) bool {
	var ae *Error
	return errors.As(err, &ae)
}

func replaceInternalMessages(err error, msg string) string {
	if err == nil {
		return msg
	}
	if ae, ok := err.(*Error); ok {
		if ae.InternalMsg != "" && ae.UserMsg != "" {
			msg = strings.ReplaceAll(msg, ae.InternalMsg, ae.UserMsg)
		}
		return msg
	}
	type multiUnwrap interface{ Unwrap() []error }
	if mu, ok := err.(multiUnwrap); ok {
		for _, child := range mu.Unwrap() {
			msg = replaceInternalMessages(child, msg)
		}
		return msg
	}
	if inner := errors.Unwrap(err); inner != nil {
		return replaceInternalMessages(inner, msg)
	}
	return msg
}

var windowsUserPathRe = regexp.MustCompile(`(?i)[A-Za-z]:[\\/]Users[\\/][^\\/\s"'<>|：:，,。；;）)]+(?:[\\/][^\\/\s"'<>|：:，,。；;）)]+)*`)

// Sanitize strips Windows user directory paths and usernames from a message
// before returning it to the UI.
func Sanitize(msg string) string {
	if msg == "" {
		return msg
	}
	// Replace known Windows user-scoped environment directory values first.
	for _, key := range []string{"LOCALAPPDATA", "APPDATA", "USERPROFILE"} {
		if val := strings.TrimSpace(os.Getenv(key)); len(val) >= 4 {
			msg = replaceCaseInsensitive(msg, val, "<用户目录>")
			if slash := strings.ReplaceAll(val, `\`, `/`); slash != val {
				msg = replaceCaseInsensitive(msg, slash, "<用户目录>")
			}
		}
	}
	msg = windowsUserPathRe.ReplaceAllString(msg, "<用户目录>")
	return msg
}

func replaceCaseInsensitive(s, old, replacement string) string {
	if old == "" {
		return s
	}
	re, err := regexp.Compile("(?i)" + regexp.QuoteMeta(old))
	if err != nil {
		return s
	}
	return re.ReplaceAllString(s, replacement)
}
