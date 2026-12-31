//go:build windows

package core

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"agyswitch/internal/apperr"
	"agyswitch/internal/launchconfig"
	"agyswitch/internal/procs"
	"agyswitch/internal/profiles"
	"agyswitch/internal/stored"
)

func personal(t *testing.T, email, refresh string) string {
	t.Helper()
	b, err := json.Marshal(map[string]any{
		"id_token_email": email,
		"auth_method":    "consumer",
		"token":          map[string]any{"access_token": "test-access", "refresh_token": refresh},
	})
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func savedPersonal(t *testing.T) profiles.Profile {
	return profiles.Profile{
		Name:      "saved-account",
		SavedAt:   1,
		TokenJSON: personal(t, "test@example.com", "test-refresh"),
	}
}

func strp(s string) *string { return &s }

func TestProcessQueryFailureDoesNotHideSavedAccounts(t *testing.T) {
	profile := savedPersonal(t)
	live := profile.TokenJSON
	state := BuildState(&live, nil, []profiles.Loaded{{Profile: profile}}, "", false,
		procs.AppProcs{}, errors.New("query failed"))
	if len(state.Profiles) != 1 {
		t.Fatalf("profiles = %d", len(state.Profiles))
	}
	if state.Active == nil || *state.Active != "saved-account" {
		t.Fatalf("active = %v", state.Active)
	}
	if state.ProcessError == nil || *state.ProcessError != "query failed" {
		t.Fatalf("process_error = %v", state.ProcessError)
	}
	if state.DesktopRunning || state.CliCount != 0 || state.LockedDesktop || state.LockedCli {
		t.Fatalf("process fields must be zero: %+v", state)
	}
}

func TestUnreadableCurrentLoginKeepsArchivesVisibleAndBlocksSwitch(t *testing.T) {
	state := BuildState(nil, errors.New("credential unavailable"),
		[]profiles.Loaded{{Profile: savedPersonal(t)}}, "", false, procs.AppProcs{}, nil)
	if len(state.Profiles) != 1 {
		t.Fatalf("profiles = %d", len(state.Profiles))
	}
	if state.Current != nil {
		t.Fatal("current must be nil")
	}
	err := CheckSwitch(state, false)
	if err == nil || !strings.Contains(err.Error(), "强制切换") {
		t.Fatalf("CheckSwitch = %v", err)
	}
	if want := "无法读取当前登录: credential unavailable。可点击「强制切换」忽略当前登录"; err.Error() != want {
		t.Fatalf("CheckSwitch = %q", err)
	}
}

func TestDamagedArchiveDoesNotHideOtherAccounts(t *testing.T) {
	broken := savedPersonal(t)
	broken.TokenJSON = "not-json"
	state := BuildState(nil, nil, []profiles.Loaded{
		{Profile: savedPersonal(t)},
		{Profile: broken},
		{Err: errors.New("cannot decrypt")},
	}, "", false, procs.AppProcs{}, nil)
	if len(state.Profiles) != 1 {
		t.Fatalf("profiles = %d", len(state.Profiles))
	}
	want := []string{
		"档案「saved-account」读取失败: 档案 中的登录凭据不是有效 JSON",
		"cannot decrypt",
	}
	if len(state.ProfileErrors) != 2 || state.ProfileErrors[0] != want[0] || state.ProfileErrors[1] != want[1] {
		t.Fatalf("profile_errors = %q", state.ProfileErrors)
	}
	if strings.Contains(strings.Join(state.ProfileErrors, ""), "not-json") {
		t.Fatal("credential text leaked into errors")
	}
}

func TestStoppedAppRestartsEvenIfCredentialUpdateFails(t *testing.T) {
	launched := false
	err := FinishRestart(errors.New("write failed"), true, func() error {
		launched = true
		return nil
	})
	if !launched {
		t.Fatal("launch not called")
	}
	if err == nil || !strings.Contains(err.Error(), "write failed") || !strings.Contains(err.Error(), "已重新打开") {
		t.Fatalf("err = %v", err)
	}
	if err := FinishRestart(nil, true, func() error { return errors.New("start failed") }); err == nil || err.Error() != "start failed" {
		t.Fatalf("err = %v", err)
	}
	if err := FinishRestart(nil, false, func() error { panic("restart disabled") }); err != nil {
		t.Fatalf("err = %v", err)
	}
	err = FinishRestart(errors.New("write failed"), true, func() error { return errors.New("start failed") })
	if err == nil || err.Error() != "write failed。重新打开也失败: start failed" {
		t.Fatalf("err = %v", err)
	}
	if err := FinishRestart(errors.New("x"), false, func() error { panic("restart disabled") }); err == nil || err.Error() != "x" {
		t.Fatalf("err = %v", err)
	}
}

func TestLiveAccountOverridesLastSelectedAndUnknownLoginCanSwitch(t *testing.T) {
	live := personal(t, "manual@example.com", "manual-refresh")
	state := BuildState(&live, nil, []profiles.Loaded{{Profile: savedPersonal(t)}},
		"saved-account", true, procs.AppProcs{}, nil)
	if state.Current == nil || state.Current.Email != "manual@example.com" {
		t.Fatalf("current = %+v", state.Current)
	}
	if state.Active != nil {
		t.Fatalf("active = %q", *state.Active)
	}
	if state.Profiles[0].Active {
		t.Fatal("profile must not be active")
	}
	if err := CheckSwitch(state, false); err != nil {
		t.Fatal(err)
	}
	unreadable := BuildState(nil, errors.New("unreadable"), nil, "", false, procs.AppProcs{}, nil)
	if CheckSwitch(unreadable, false) == nil {
		t.Fatal("unreadable login must block switch")
	}
	if err := CheckSwitch(unreadable, true); err != nil {
		t.Fatal(err)
	}
}

func TestAccessTokenOnlyLoginNeverBlocks(t *testing.T) {
	login, _ := stored.Parse(`{"auth_method": "gcp", "token": {"access_token": "at-1"}}`, "t")
	sum := stored.Summarize(login)
	st := State{Current: &sum}
	if err := CheckSwitch(st, false); err != nil {
		t.Fatal(err)
	}
}

func TestADCEnvValues(t *testing.T) {
	for _, v := range []string{"1", "true", "yes"} {
		if !Truthy(v) {
			t.Fatalf("Truthy(%q) = false", v)
		}
	}
	for _, v := range []string{"", "0", "FALSE", " ", "no", "Off", " off\t"} {
		if Truthy(v) {
			t.Fatalf("Truthy(%q) = true", v)
		}
	}
	// eq_ignore_ascii_case：非 ASCII 的 ſ 不等同于 s。
	if !Truthy("falſe") {
		t.Fatal("Truthy must use ASCII-only case folding")
	}
}

func TestStateJSONUsesEmptyArraysAndNulls(t *testing.T) {
	for _, s := range []State{
		BuildState(nil, nil, nil, "", false, procs.AppProcs{}, nil),
		BuildState(nil, nil, []profiles.Loaded{}, "x", true, procs.AppProcs{}, nil),
	} {
		b, err := json.Marshal(s)
		if err != nil {
			t.Fatal(err)
		}
		want := `{"current":null,"current_source":null,"profiles":[],"active":null,"desktop_running":false,"cli_count":0,"locked_desktop":false,"locked_cli":false,"process_error":null,"current_error":null,"profile_errors":[]}`
		if string(b) != want {
			t.Fatalf("json = %s", b)
		}
	}
}

func TestStateJSONWithProfile(t *testing.T) {
	adc := "{}"
	p := savedPersonal(t)
	p.ADC = &adc
	live := p.TokenJSON
	s := BuildState(&live, nil, []profiles.Loaded{{Profile: p}}, "", false,
		procs.AppProcs{DesktopPIDs: []uint32{1}, CliPIDs: []uint32{2}, LockedCliCount: 1}, nil)
	s.CurrentSource = strp("gemini:antigravity")
	b, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	want := `{"current":{"email":"test@example.com","auth_method":"consumer","project_id":"","region":"","user_tier":"","tier_display_name":"","expiry":""},` +
		`"current_source":"gemini:antigravity",` +
		`"profiles":[{"name":"saved-account","saved_at":1,"summary":{"email":"test@example.com","auth_method":"consumer","project_id":"","region":"","user_tier":"","tier_display_name":"","expiry":""},"has_adc":true,"active":true}],` +
		`"active":"saved-account","desktop_running":true,"cli_count":2,"locked_desktop":false,"locked_cli":true,"process_error":null,"current_error":null,"profile_errors":[]}`
	if string(b) != want {
		t.Fatalf("json =\n%s\nwant\n%s", b, want)
	}
}

func TestSwitchResultJSON(t *testing.T) {
	b, _ := json.Marshal(SwitchResult{})
	if want := `{"backup_name":null,"warning":null,"restarted_desktop":false,"closed_cli":0}`; string(b) != want {
		t.Fatalf("json = %s", b)
	}
}

func TestUnparsableLiveLoginIsCurrentError(t *testing.T) {
	live := "secret-token-not-json"
	s := BuildState(&live, nil, nil, "", false, procs.AppProcs{}, nil)
	if s.Current != nil || s.CurrentError == nil || *s.CurrentError != "当前登录 中的登录凭据不是有效 JSON" {
		t.Fatalf("state = %+v", s)
	}
}

func TestProfilesSortedCaseInsensitivelyAndStable(t *testing.T) {
	mk := func(name, email string) profiles.Loaded {
		return profiles.Loaded{Profile: profiles.Profile{Name: name, TokenJSON: personal(t, email, "r-"+name)}}
	}
	s := BuildState(nil, nil, []profiles.Loaded{
		mk("beta", "b@x.com"), mk("Alpha", "a@x.com"), mk("ALPHA2", "c@x.com"), mk("alpha", "d@x.com"),
	}, "", false, procs.AppProcs{}, nil)
	var got []string
	for _, p := range s.Profiles {
		got = append(got, p.Name)
	}
	if strings.Join(got, ",") != "Alpha,alpha,ALPHA2,beta" {
		t.Fatalf("order = %v", got)
	}
}

func TestActivePrefersLastSelectedAmongMatches(t *testing.T) {
	live := personal(t, "same@example.com", "r")
	mk := func(name string) profiles.Loaded {
		return profiles.Loaded{Profile: profiles.Profile{Name: name, TokenJSON: personal(t, "SAME@example.com", "other")}}
	}
	saved := []profiles.Loaded{mk("b"), mk("a"), mk("c")}

	s := BuildState(&live, nil, saved, "c", true, procs.AppProcs{}, nil)
	if s.Active == nil || *s.Active != "c" {
		t.Fatalf("active = %v", s.Active)
	}
	for _, p := range s.Profiles {
		if p.Active != (p.Name == "c") {
			t.Fatalf("profile %s active = %v", p.Name, p.Active)
		}
	}

	// 上次选择不匹配当前登录时，取排序后首个匹配者。
	s = BuildState(&live, nil, append(saved, profiles.Loaded{Profile: profiles.Profile{Name: "z", TokenJSON: personal(t, "z@x.com", "z")}}),
		"z", true, procs.AppProcs{}, nil)
	if s.Active == nil || *s.Active != "a" {
		t.Fatalf("active = %v", s.Active)
	}
	n := 0
	for _, p := range s.Profiles {
		if p.Active {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("active count = %d", n)
	}

	// hasLast=false 时忽略 lastActive。
	s = BuildState(&live, nil, saved, "c", false, procs.AppProcs{}, nil)
	if s.Active == nil || *s.Active != "a" {
		t.Fatalf("active = %v", s.Active)
	}
}

func TestCliKeepWarning(t *testing.T) {
	want := "新开的 CLI 和桌面端会直接使用新账号；仍在运行的 3 个 CLI 会话未关闭，它们刷新 token 时可能写回旧账号，必要时请重开这些会话。"
	if got := CliKeepWarning(3); got != want {
		t.Fatalf("got %q", got)
	}
}

func TestADCEnabledFromEnvAndConfig(t *testing.T) {
	home := t.TempDir()
	t.Setenv("USERPROFILE", home)
	t.Setenv("AGY_ADC_AUTH", "")
	t.Setenv("AGY_CDE_SEAMLESS_AUTH", "off")
	if ADCEnabled() {
		t.Fatal("no config: ADC must be off")
	}
	t.Setenv("AGY_CDE_SEAMLESS_AUTH", "yes")
	if !ADCEnabled() {
		t.Fatal("env must enable ADC")
	}
	t.Setenv("AGY_CDE_SEAMLESS_AUTH", "0")

	cfg := filepath.Join(home, ".gemini", "config", "config.json")
	if err := os.MkdirAll(filepath.Dir(cfg), 0o777); err != nil {
		t.Fatal(err)
	}
	for content, want := range map[string]bool{
		"\uFEFF{\"user_settings\":{\"enable_adc\":true}}": true,
		`{"user_settings":{"enable_adc":false}}`:          false,
		`{"user_settings":{"enable_adc":"true"}}`:         false,
		`{"user_settings":{"enable_adc":true}} x`:         false,
		`[1]`:      false,
		`not json`: false,
	} {
		if err := os.WriteFile(cfg, []byte(content), 0o666); err != nil {
			t.Fatal(err)
		}
		if got := ADCEnabled(); got != want {
			t.Fatalf("ADCEnabled(%q) = %v", content, got)
		}
	}
	if err := os.WriteFile(cfg, []byte("{\"user_settings\":{\"enable_adc\":true},\"x\":\"\xff\"}"), 0o666); err != nil {
		t.Fatal(err)
	}
	if ADCEnabled() {
		t.Fatal("non-UTF-8 config must be ignored")
	}
}

func TestClearFallbackRemovesFilesButNotDirectories(t *testing.T) {
	home := t.TempDir()
	t.Setenv("USERPROFILE", home)
	gemini := filepath.Join(home, ".gemini")
	files := []string{
		filepath.Join(gemini, "jetski-standalone-oauth-token"),
		filepath.Join(gemini, "antigravity-cli", "jetski-cli-oauth-token"),
		filepath.Join(gemini, "cache", "antigravity-keyring-unavailable"),
		filepath.Join(gemini, "antigravity-cli", "cache", "antigravity-keyring-unavailable"),
	}
	if err := ClearFallback(); err != nil {
		t.Fatalf("missing files must be fine: %v", err)
	}
	for _, f := range files {
		if err := os.MkdirAll(filepath.Dir(f), 0o777); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(f, []byte("x"), 0o666); err != nil {
			t.Fatal(err)
		}
	}
	if err := ClearFallback(); err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		if _, err := os.Stat(f); !os.IsNotExist(err) {
			t.Fatalf("%s still exists", f)
		}
	}
	if err := os.Mkdir(files[0], 0o777); err != nil {
		t.Fatal(err)
	}
	err := ClearFallback()
	if err == nil || !strings.HasPrefix(err.Error(), "删除 "+files[0]+" 失败: ") {
		t.Fatalf("err = %v", err)
	}
	if _, statErr := os.Stat(files[0]); statErr != nil {
		t.Fatal("directory must not be removed")
	}
}

func TestLoginNewSkipsLaunchAppWhenCredentialsRemain(t *testing.T) {
	origADC := loginNewADCEnabled
	origCurrent := loginNewCurrent
	origRequire := loginNewRequireApp
	origLoad := loginNewLoadConfig
	origStop := loginNewStopPids
	origBackup := loginNewBackupLive
	origDelete := loginNewCredDelete
	origClear := loginNewClearFall
	origRead := loginNewReadLive
	origActive := loginNewActiveFile
	origRemove := loginNewRemoveFile
	origLaunch := loginNewLaunchApp
	t.Cleanup(func() {
		loginNewADCEnabled = origADC
		loginNewCurrent = origCurrent
		loginNewRequireApp = origRequire
		loginNewLoadConfig = origLoad
		loginNewStopPids = origStop
		loginNewBackupLive = origBackup
		loginNewCredDelete = origDelete
		loginNewClearFall = origClear
		loginNewReadLive = origRead
		loginNewActiveFile = origActive
		loginNewRemoveFile = origRemove
		loginNewLaunchApp = origLaunch
	})

	loginNewADCEnabled = func() bool { return false }
	loginNewCurrent = func() (procs.AppProcs, error) { return procs.AppProcs{}, nil }
	loginNewRequireApp = func() (string, error) { return `C:\Apps\Antigravity.exe`, nil }
	loginNewLoadConfig = func() (launchconfig.LaunchSettings, error) { return launchconfig.LaunchSettings{}, nil }
	loginNewStopPids = func([]uint32) error { return nil }
	loginNewBackupLive = func() (*profiles.Profile, error) { return nil, nil }
	loginNewCredDelete = func(string) error { return nil }
	loginNewClearFall = func() error { return nil }
	remaining := `{"token":{"refresh_token":"still-there"}}`
	loginNewReadLive = func() (*string, error) { return &remaining, nil }
	loginNewActiveFile = func() (string, error) { return filepath.Join(t.TempDir(), "active.txt"), nil }
	loginNewRemoveFile = func(string) error { return nil }

	launched := false
	loginNewLaunchApp = func() error {
		launched = true
		return nil
	}

	_, err := LoginNew(procs.Keep)
	if launched {
		t.Fatal("LaunchApp must not be called when credentials remain after clearing")
	}
	if err == nil {
		t.Fatal("expected error when credentials remain")
	}
	if !errors.Is(err, apperr.ErrCredentialsRemain) {
		t.Fatalf("errors.Is(err, ErrCredentialsRemain) = false for %v", err)
	}
	if !strings.Contains(err.Error(), "本地凭据未能清除，Antigravity 未重启") {
		t.Fatalf("unexpected error message: %q", err.Error())
	}
	if strings.Contains(err.Error(), "已重新打开 Antigravity") {
		t.Fatalf("contradictory restart message must not appear: %q", err.Error())
	}
	if !strings.Contains(err.Error(), "Windows 凭据管理器") {
		t.Fatalf("error message should include manual recovery guidance: %q", err.Error())
	}
}

func TestLoginNewRestartsWhenCredDeleteFails(t *testing.T) {
	origADC := loginNewADCEnabled
	origCurrent := loginNewCurrent
	origRequire := loginNewRequireApp
	origLoad := loginNewLoadConfig
	origStop := loginNewStopPids
	origBackup := loginNewBackupLive
	origDelete := loginNewCredDelete
	origLaunch := loginNewLaunchApp
	t.Cleanup(func() {
		loginNewADCEnabled = origADC
		loginNewCurrent = origCurrent
		loginNewRequireApp = origRequire
		loginNewLoadConfig = origLoad
		loginNewStopPids = origStop
		loginNewBackupLive = origBackup
		loginNewCredDelete = origDelete
		loginNewLaunchApp = origLaunch
	})

	loginNewADCEnabled = func() bool { return false }
	loginNewCurrent = func() (procs.AppProcs, error) { return procs.AppProcs{}, nil }
	loginNewRequireApp = func() (string, error) { return `C:\Apps\Antigravity.exe`, nil }
	loginNewLoadConfig = func() (launchconfig.LaunchSettings, error) { return launchconfig.LaunchSettings{}, nil }
	loginNewStopPids = func([]uint32) error { return nil }
	loginNewBackupLive = func() (*profiles.Profile, error) { return nil, nil }
	loginNewCredDelete = func(string) error { return apperr.Win32(apperr.KindCredDelete, "CredDeleteW", os.ErrPermission) }

	launched := false
	loginNewLaunchApp = func() error {
		launched = true
		return nil
	}

	_, err := LoginNew(procs.Keep)
	if !launched {
		t.Fatal("LaunchApp should still be called when CredDelete fails before live verification")
	}
	if err == nil || !strings.Contains(err.Error(), "已重新打开 Antigravity") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestDeleteProfileReturnsLocalizedError(t *testing.T) {
	t.Setenv("LOCALAPPDATA", t.TempDir())
	err := DeleteProfile("missing-profile")
	if err == nil {
		t.Fatal("expected error deleting missing profile")
	}
	if !strings.HasPrefix(err.Error(), "删除档案失败: ") {
		t.Fatalf("unexpected delete error: %q", err.Error())
	}
	var appErr *apperr.Error
	if !errors.As(err, &appErr) || appErr.Kind != apperr.KindProfileDelete {
		t.Fatalf("expected apperr.Error(KindProfileDelete), got %v", err)
	}
}
