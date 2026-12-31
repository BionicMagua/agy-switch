package profiles

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"agyswitch/internal/apperr"
	"agyswitch/internal/winsec"
)

func noneExist(string) (bool, error) { return false, nil }

func TestAutoBackupNamingSanitizesTruncatesAndDeduplicates(t *testing.T) {
	check := func(email string, exists func(string) (bool, error), want string) {
		t.Helper()
		got, err := BackupName(email, exists)
		if err != nil || got != want {
			t.Fatalf("BackupName(%q) = %q, %v; want %q", email, got, err, want)
		}
	}
	check("first.last@gmail.com", noneExist, "自动备份-first-last")
	check("  .. \t@example.com", noneExist, "自动备份-未知账号")
	check("", noneExist, "自动备份-未知账号")
	longCJK := strings.Repeat("测", 30) + "@example.com"
	truncated, err := BackupName(longCJK, noneExist)
	if err != nil || ValidName(truncated) != nil {
		t.Fatalf("truncated name invalid: %q %v", truncated, err)
	}
	if want := "自动备份-" + strings.Repeat("测", 20); truncated != want {
		t.Fatalf("got %q want %q", truncated, want)
	}
	check("first.last@gmail.com", func(n string) (bool, error) { return n == "自动备份-first-last", nil }, "自动备份-first-last-2")
	if _, err := BackupName("a@example.com", func(string) (bool, error) { return false, errors.New("storage unavailable") }); err == nil {
		t.Fatal("exists error must propagate")
	}
}

func TestBackupNameMoreCases(t *testing.T) {
	cases := map[string]string{
		"--a--b--@x":                    "自动备份-a-b",
		"a<b>c@x":                       "自动备份-a-b-c",
		"x@y@z":                         "自动备份-x",
		strings.Repeat("a", 19) + ".bc": "自动备份-" + strings.Repeat("a", 19),
	}
	for email, want := range cases {
		if got, err := BackupName(email, noneExist); err != nil || got != want {
			t.Errorf("BackupName(%q) = %q, %v; want %q", email, got, err, want)
		}
	}
	got, err := BackupName("a@x", func(n string) (bool, error) { return n != "自动备份-a-999", nil })
	if err != nil || got != "自动备份-a-999" {
		t.Fatalf("got %q %v", got, err)
	}
	_, err = BackupName("a@x", func(string) (bool, error) { return true, nil })
	if err == nil || err.Error() != "自动备份名称已用完，请先保存当前登录" {
		t.Fatalf("unexpected: %v", err)
	}
}

func TestValidName(t *testing.T) {
	const lengthErr = "名称需为 1~50 个字符"
	const charErr = `名称不能包含 \ / : * ? " < > | . 等字符，且首尾不能有空格`
	cases := map[string]string{
		"ok":                    "",
		"中文 名称":                 "",
		strings.Repeat("测", 50): "",
		strings.Repeat("测", 51): lengthErr,
		"":                      lengthErr,
		"   ":                   lengthErr,
		" a":                    charErr,
		"a ":                    charErr,
		"a.b":                   charErr,
		"a\\b":                  charErr,
		"a/b":                   charErr,
		"a\x01b":                charErr,
		"a\u007fb":              charErr,
		"a|b":                   charErr,
	}
	for name, want := range cases {
		err := ValidName(name)
		got := ""
		if err != nil {
			got = err.Error()
		}
		if got != want {
			t.Errorf("ValidName(%q) = %q; want %q", name, got, want)
		}
	}
}

func TestProfileJSONIsSerdeCompatible(t *testing.T) {
	data, err := encode(Profile{Name: "a<b>&c", SavedAt: 7, TokenJSON: `{"x":"<&>"}`})
	if err != nil {
		t.Fatal(err)
	}
	want := `{"name":"a<b>&c","saved_at":7,"token_json":"{\"x\":\"<&>\"}","adc":null}`
	if string(data) != want {
		t.Fatalf("got  %s\nwant %s", data, want)
	}
	adc := "adc-json"
	data, _ = encode(Profile{Name: "n", SavedAt: 1, TokenJSON: "{}", ADC: &adc})
	p, err := decode(data)
	if err != nil || p.ADC == nil || *p.ADC != adc || p.Name != "n" || p.SavedAt != 1 || p.TokenJSON != "{}" {
		t.Fatalf("roundtrip failed: %+v %v", p, err)
	}
}

func TestDecodeFollowsSerdeRules(t *testing.T) {
	good := []string{
		`{"name":"n","saved_at":1,"token_json":"{}"}`,
		`{"name":"n","saved_at":1,"token_json":"{}","adc":null,"extra":[1]} `,
	}
	for _, s := range good {
		if _, err := decode([]byte(s)); err != nil {
			t.Errorf("%s: %v", s, err)
		}
	}
	bad := []string{
		`{"name":"n","saved_at":1}`,
		`{"Name":"n","saved_at":1,"token_json":"{}"}`,
		`{"name":null,"saved_at":1,"token_json":"{}"}`,
		`{"name":"n","saved_at":-1,"token_json":"{}"}`,
		`{"name":"n","saved_at":1.5,"token_json":"{}"}`,
		`{"name":"n","name":"m","saved_at":1,"token_json":"{}"}`,
		`{"name":"n","saved_at":1,"token_json":"{}","adc":3}`,
		`{"name":"n","saved_at":1,"token_json":"{}"} x`,
		`[]`,
		`not json`,
	}
	for _, s := range bad {
		if _, err := decode([]byte(s)); err == nil {
			t.Errorf("%s should fail", s)
		}
	}
}

func TestBinStem(t *testing.T) {
	cases := map[string]string{"a.bin": "a", "..bin": ".", "a.b.bin": "a.b"}
	for file, want := range cases {
		if got, ok := binStem(file); !ok || got != want {
			t.Errorf("binStem(%q) = %q %v", file, got, ok)
		}
	}
	for _, file := range []string{".bin", "a.BIN", "a.bin.tmp", "bin", "a.bin "} {
		if _, ok := binStem(file); ok {
			t.Errorf("binStem(%q) should be skipped", file)
		}
	}
}

func TestStoreLoadReadAllAndActive(t *testing.T) {
	t.Setenv("LOCALAPPDATA", t.TempDir())
	adc := "adc"
	want := Profile{Name: "账号 A", SavedAt: 42, TokenJSON: `{"token":{"refresh_token":"r"}}`, ADC: &adc}
	if err := Store(want); err != nil {
		t.Fatal(err)
	}
	if ok, err := Exists("账号 A"); err != nil || !ok {
		t.Fatalf("exists: %v %v", ok, err)
	}
	if ok, err := Exists("missing"); err != nil || ok {
		t.Fatalf("missing exists: %v %v", ok, err)
	}
	if _, err := Exists("bad/name"); err == nil {
		t.Fatal("invalid name must error")
	}
	got, err := Load("账号 A")
	if err != nil || got.Name != want.Name || got.SavedAt != 42 || got.TokenJSON != want.TokenJSON || *got.ADC != adc {
		t.Fatalf("load: %+v %v", got, err)
	}
	path, _ := Path("账号 A")
	if _, err := os.Stat(path + ".tmp"); !os.IsNotExist(err) {
		t.Fatal("tmp file must not remain")
	}
	dir := filepath.Dir(path)
	if err := os.WriteFile(filepath.Join(dir, "broken.bin"), []byte("garbage"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, skip := range []string{"note.txt", "x.bin.tmp", "UP.BIN"} {
		_ = os.WriteFile(filepath.Join(dir, skip), []byte("x"), 0o600)
	}
	all, err := ReadAll()
	if err != nil || len(all) != 2 {
		t.Fatalf("readall: %v %v", all, err)
	}
	var okCount, errCount int
	for _, l := range all {
		if l.Err != nil {
			errCount++
			if !strings.HasPrefix(l.Err.Error(), "档案「broken」读取失败: ") {
				t.Fatalf("unexpected error: %v", l.Err)
			}
		} else if l.Profile.Name == want.Name {
			okCount++
		}
	}
	if okCount != 1 || errCount != 1 {
		t.Fatalf("ok=%d err=%d", okCount, errCount)
	}
	if _, err := Load("missing"); err == nil || !strings.HasPrefix(err.Error(), "读取档案失败: ") {
		t.Fatalf("missing load: %v", err)
	}

	if _, ok := GetActive(); ok {
		t.Fatal("no active yet")
	}
	if err := SetActive("账号 A"); err != nil {
		t.Fatal(err)
	}
	if name, ok := GetActive(); !ok || name != "账号 A" {
		t.Fatalf("active = %q %v", name, ok)
	}
	if err := SetActive("  \n"); err != nil {
		t.Fatal(err)
	}
	if _, ok := GetActive(); ok {
		t.Fatal("blank active should be none")
	}
	ClearActive()
	ClearActive()
	if _, ok := GetActive(); ok {
		t.Fatal("cleared")
	}
}

func TestCorruptProfileReturnsLocalizedErrorWithoutEnglishJSON(t *testing.T) {
	t.Setenv("LOCALAPPDATA", t.TempDir())
	p, err := Path("corrupt")
	if err != nil {
		t.Fatal(err)
	}
	enc, err := winsec.Protect([]byte(`{"name":"corrupt","saved_at":1}`))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, enc, 0o600); err != nil {
		t.Fatal(err)
	}
	_, err = Load("corrupt")
	if err == nil {
		t.Fatal("expected corrupt profile error")
	}
	if !errors.Is(err, apperr.ErrProfileCorrupt) {
		t.Fatalf("errors.Is(err, ErrProfileCorrupt) = false for %v", err)
	}
	if strings.Contains(err.Error(), "missing field") || !strings.Contains(err.Error(), "档案损坏") {
		t.Fatalf("unexpected corrupt profile error: %q", err.Error())
	}
}
