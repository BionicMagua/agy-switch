//go:build windows

package main

import (
	"encoding/json"
	"fmt"
	"os"

	"agyswitch/internal/app"
	"agyswitch/internal/applog"
	"agyswitch/internal/core"
	"agyswitch/internal/paths"
	"agyswitch/internal/winsec"
)

const lowIntegrityMessage = "当前 AGY Switch 以低完整性级别运行，无法初始化 WebView2 或访问正常用户数据。\n\n请运行已发布的 %LOCALAPPDATA%\\Programs\\agy-switch\\agy-switch.exe；开发构建请在普通 PowerShell 中运行 scripts\\publish.ps1。分享版请将 ZIP 解压到新文件夹后运行。"

func main() {
	if os.Getenv("MYGO_GENERATE") != "" {
		if err := app.Run(); err != nil {
			os.Exit(1)
		}
		return
	}

	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "--check-integrity":
			level, err := winsec.IntegrityLevel()
			if err != nil || level < winsec.IntegrityMedium {
				os.Exit(1)
			}
			os.Exit(0)
		case "--diagnose":
			if len(os.Args) > 2 {
				if err := writeDiagnostic(os.Args[2]); err != nil {
					os.Exit(1)
				}
			}
			return
		}
	}

	defer func() {
		if failure := recover(); failure != nil {
			logPath, err := paths.StartupLogFile()
			if err != nil {
				logPath = `%LOCALAPPDATA%\agy-switch\startup.log`
			}
			message := fmt.Sprintf("%v\n\n日志：%s", failure, logPath)
			applog.Startup(message)
			winsec.ShowError(message)
			os.Exit(1)
		}
	}()

	il, err := winsec.IntegrityLevel()
	if err != nil {
		applog.Startup(err.Error())
		winsec.ShowError(err.Error())
		os.Exit(1)
	}
	applog.Startup(fmt.Sprintf("starting pid=%d integrity=0x%X", os.Getpid(), il))
	if il < winsec.IntegrityMedium {
		applog.Startup(lowIntegrityMessage)
		winsec.ShowError(lowIntegrityMessage)
		os.Exit(1)
	}
	if err := app.Run(); err != nil {
		os.Exit(1)
	}
}

type diagnosticReport struct {
	*diagnosticState
	Error          string  `json:"error,omitempty"`
	LocalAppData   *string `json:"local_app_data"`
	Elevated       *bool   `json:"elevated"`
	IntegrityLevel *uint32 `json:"integrity_level"`
}

type diagnosticState struct {
	CredentialTarget  string  `json:"credential_target"`
	HasLogin          bool    `json:"has_login"`
	EmailPresent      bool    `json:"email_present"`
	AuthMethod        *string `json:"auth_method"`
	ProfileCount      int     `json:"profile_count"`
	MatchedProfile    bool    `json:"matched_profile"`
	DesktopRunning    bool    `json:"desktop_running"`
	CliCount          int     `json:"cli_count"`
	ProcessError      *string `json:"process_error"`
	CurrentError      *string `json:"current_error"`
	ProfileErrorCount int     `json:"profile_error_count"`
}

func buildDiagnosticReport(state core.State, stateErr error, localAppData *string, elevated *bool, integrityLevel *uint32) diagnosticReport {
	report := diagnosticReport{
		LocalAppData:   localAppData,
		Elevated:       elevated,
		IntegrityLevel: integrityLevel,
	}
	// 状态错误可能包含用户路径，认证类型也可能是凭据中的任意文本。
	// 诊断报告只保留固定错误提示和已知认证类型。
	if stateErr != nil {
		report.Error = "读取档案列表失败"
		return report
	}
	summary := &diagnosticState{
		CredentialTarget:  paths.CredTarget,
		HasLogin:          state.Current != nil,
		ProfileCount:      len(state.Profiles),
		MatchedProfile:    state.Active != nil,
		DesktopRunning:    state.DesktopRunning,
		CliCount:          state.CliCount,
		ProfileErrorCount: len(state.ProfileErrors),
	}
	if state.Current != nil {
		summary.EmailPresent = state.Current.Email != ""
		method := state.Current.AuthMethod
		switch method {
		case "", "consumer", "gcp", "adc":
			summary.AuthMethod = &method
		}
	}
	if state.ProcessError != nil {
		message := "查询 Antigravity 进程失败"
		summary.ProcessError = &message
	}
	if state.CurrentError != nil {
		message := "读取当前登录失败"
		summary.CurrentError = &message
	}
	report.diagnosticState = summary
	return report
}

func writeDiagnostic(path string) error {
	state, stateErr := core.GetState()
	var localAppData *string
	if value, ok := os.LookupEnv("LOCALAPPDATA"); ok {
		localAppData = &value
	}
	var elevated *bool
	if value, err := winsec.IsElevated(); err == nil {
		elevated = &value
	}
	var integrityLevel *uint32
	if value, err := winsec.IntegrityLevel(); err == nil {
		integrityLevel = &value
	}
	report := buildDiagnosticReport(state, stateErr, localAppData, elevated, integrityLevel)
	data, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o666)
}
