//go:build windows

package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"agyswitch/internal/core"
	"agyswitch/internal/stored"
)

func TestDiagnosticReport(t *testing.T) {
	const email = "private@example.test"
	const token = "private-token-value"
	tokenName := token
	sensitiveError := email + " " + token
	localAppData := `C:\LocalAppData`
	elevated := false
	integrity := uint32(0x2000)
	state := core.State{
		Current:        &stored.Summary{Email: email, AuthMethod: "gcp"},
		Profiles:       []core.ProfileInfo{{Name: token, Summary: stored.Summary{Email: email}}},
		Active:         &tokenName,
		DesktopRunning: true,
		CliCount:       2,
		ProcessError:   &sensitiveError,
		CurrentError:   &sensitiveError,
		ProfileErrors:  []string{sensitiveError},
	}
	want := map[string]any{
		"credential_target":   "gemini:antigravity",
		"has_login":           true,
		"email_present":       true,
		"auth_method":         "gcp",
		"profile_count":       float64(1),
		"matched_profile":     true,
		"desktop_running":     true,
		"cli_count":           float64(2),
		"process_error":       "查询 Antigravity 进程失败",
		"current_error":       "读取当前登录失败",
		"profile_error_count": float64(1),
		"local_app_data":      localAppData,
		"elevated":            elevated,
		"integrity_level":     float64(integrity),
	}
	checkDiagnosticJSON(t, buildDiagnosticReport(state, nil, &localAppData, &elevated, &integrity), want, email, token)

	state.Current.AuthMethod = token
	want["auth_method"] = nil
	checkDiagnosticJSON(t, buildDiagnosticReport(state, nil, &localAppData, &elevated, &integrity), want, email, token)

	state.Current = nil
	state.Active = nil
	state.ProcessError = nil
	state.CurrentError = nil
	want["has_login"] = false
	want["email_present"] = false
	want["matched_profile"] = false
	want["process_error"] = nil
	want["current_error"] = nil
	checkDiagnosticJSON(t, buildDiagnosticReport(state, nil, &localAppData, &elevated, &integrity), want, email, token)
}

func TestDiagnosticReportStateFailure(t *testing.T) {
	const sensitive = "private@example.test private-token-value"
	localAppData := `C:\LocalAppData`
	elevated := true
	integrity := uint32(0x3000)
	state := core.State{DesktopRunning: true, Active: &localAppData}
	stateErr := errors.New(sensitive)
	want := map[string]any{
		"error":           "读取档案列表失败",
		"local_app_data":  localAppData,
		"elevated":        true,
		"integrity_level": float64(integrity),
	}
	checkDiagnosticJSON(t, buildDiagnosticReport(state, stateErr, &localAppData, &elevated, &integrity), want, "private@example.test", "private-token-value")

	want["local_app_data"] = nil
	want["elevated"] = nil
	want["integrity_level"] = nil
	checkDiagnosticJSON(t, buildDiagnosticReport(state, stateErr, nil, nil, nil), want, "private@example.test", "private-token-value")
}

func TestWriteDiagnosticDoesNotCreateAppData(t *testing.T) {
	dir := t.TempDir()
	localAppData := filepath.Join(dir, "LocalAppData")
	t.Setenv("LOCALAPPDATA", localAppData)
	t.Setenv("USERPROFILE", dir)

	reportPath := filepath.Join(dir, "diagnostic.json")
	if err := writeDiagnostic(reportPath); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(reportPath)
	if err != nil {
		t.Fatal(err)
	}
	var report map[string]any
	if err := json.Unmarshal(data, &report); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "\n  ") || report["profile_count"] != float64(0) || report["profile_error_count"] != float64(0) {
		t.Fatal("expected an indented report with an empty profile list")
	}
	if _, err := os.Stat(localAppData); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("diagnosis changed LocalAppData or it could not be checked: %v", err)
	}
}

func checkDiagnosticJSON(t *testing.T, report diagnosticReport, want map[string]any, secrets ...string) {
	t.Helper()
	data, err := json.Marshal(report)
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range secrets {
		if strings.Contains(string(data), secret) {
			t.Fatal("diagnostic report contains sensitive data")
		}
	}
	var got map[string]any
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("report = %#v, want %#v", got, want)
	}
}
