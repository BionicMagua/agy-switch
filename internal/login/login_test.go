package login

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"agyswitch/internal/stored"
)

func source(age int64, name, raw string) Candidate {
	return Candidate{At: time.Unix(age, 0), Source: name, Raw: raw}
}

func TestNewestCliLoginWinsWithoutKeyringMarkerAndLogoutIsAuthoritative(t *testing.T) {
	old := `{"id_token_email":"old@example.com","token":{"refresh_token":"old"}}`
	newer := `{"id_token_email":"new@example.com","token":{"refresh_token":"new"}}`
	live, err := SelectLive([]Candidate{
		source(1, "keyring", old),
		source(3, "cli", newer),
		source(2, "desktop", old),
	})
	if err != nil {
		t.Fatal(err)
	}
	if live.Source == nil || *live.Source != "cli" {
		t.Fatalf("source = %v", live.Source)
	}
	v, err := stored.Parse(*live.Raw, "t")
	if err != nil || stored.Identity(v) != "new@example.com" {
		t.Fatalf("identity mismatch: %v", err)
	}

	live, err = SelectLive([]Candidate{source(1, "keyring", old), source(3, "cli", `{"token":null}`)})
	if err != nil || live.Raw != nil {
		t.Fatalf("logout must win: %v %v", live.Raw, err)
	}
	if live.Source == nil || *live.Source != "cli" {
		t.Fatal("logout snapshot keeps its source")
	}
	live, err = SelectLive([]Candidate{source(4, "keyring", `{"token":null}`), source(3, "cli", newer)})
	if err != nil || live.Raw != nil {
		t.Fatalf("keyring logout must win: %v %v", live.Raw, err)
	}
}

func TestNewerCorruptionIsReportedInsteadOfReusingPreviousAccount(t *testing.T) {
	_, err := SelectLive([]Candidate{
		source(1, "keyring", `{"token":{"access_token":"old"}}`),
		source(2, "cli", "secret-invalid-json"),
	})
	if err == nil || !strings.Contains(err.Error(), "有效 JSON") || strings.Contains(err.Error(), "secret") {
		t.Fatalf("unexpected error: %v", err)
	}
	live, err := SelectLive([]Candidate{
		source(1, "cli", "broken"),
		source(2, "keyring", `{"token":{"access_token":"new"}}`),
	})
	if err != nil || live.Source == nil || *live.Source != "keyring" {
		t.Fatalf("keyring should win: %v %v", live.Source, err)
	}
}

func TestSelectLiveEdgeCases(t *testing.T) {
	live, err := SelectLive(nil)
	if err != nil || live.Raw != nil || live.Source != nil {
		t.Fatal("empty input yields empty snapshot")
	}
	// 时间相同保留靠前者（keyring 优先）
	live, _ = SelectLive([]Candidate{
		source(5, "keyring", `{"token":{"refresh_token":"k"}}`),
		source(5, "desktop", `{"token":{"refresh_token":"d"}}`),
	})
	if *live.Source != "keyring" {
		t.Fatalf("tie should keep first, got %s", *live.Source)
	}
	readErr := errors.New("读取降级凭据失败")
	_, err = SelectLive([]Candidate{source(1, "keyring", `{}`), {At: time.Unix(2, 0), Source: "cli", RawErr: readErr}})
	if err != readErr {
		t.Fatalf("raw error must propagate: %v", err)
	}
	bom := string(rune(0xFEFF))
	live, err = SelectLive([]Candidate{source(1, "cli", bom+`{"token":{"refresh_token":"r"}}`)})
	if err != nil || *live.Raw != `{"token":{"refresh_token":"r"}}` {
		t.Fatalf("BOM should be stripped: %v", err)
	}
}

func TestReadLiveSnapshotPrefersNewestFile(t *testing.T) {
	home := t.TempDir()
	t.Setenv("USERPROFILE", home)
	desktop := filepath.Join(home, ".gemini", "jetski-standalone-oauth-token")
	cli := filepath.Join(home, ".gemini", "antigravity-cli", "jetski-cli-oauth-token")
	for _, p := range []string{desktop, cli} {
		if err := os.MkdirAll(filepath.Dir(p), 0o777); err != nil {
			t.Fatal(err)
		}
	}
	far := time.Now().Add(100 * 365 * 24 * time.Hour) // 比任何真实 keyring 都新
	write := func(p, raw string, at time.Time) {
		if err := os.WriteFile(p, []byte(raw), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(p, at, at); err != nil {
			t.Fatal(err)
		}
	}
	write(desktop, `{"id_token_email":"d@x","token":{"refresh_token":"d"}}`, far)
	write(cli, `{"id_token_email":"c@x","token":{"refresh_token":"c"}}`, far.Add(time.Hour))
	snap, err := ReadLiveSnapshot()
	if err != nil {
		t.Fatal(err)
	}
	if snap.Source == nil || *snap.Source != cli || snap.Raw == nil {
		t.Fatalf("cli should win: %v", snap.Source)
	}
	write(desktop, string([]byte{0xff, 0xfe}), far.Add(2*time.Hour))
	if _, err := ReadLiveSnapshot(); err == nil || err.Error() != "读取降级凭据失败" {
		t.Fatalf("invalid UTF-8 must be reported: %v", err)
	}
}
