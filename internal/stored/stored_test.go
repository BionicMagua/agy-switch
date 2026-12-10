package stored

import (
	"strings"
	"testing"
)

func mustParse(t *testing.T, raw string) any {
	t.Helper()
	v, err := Parse(raw, "测试")
	if err != nil {
		t.Fatalf("parse %s: %v", raw, err)
	}
	return v
}

func personal(email, refresh string) map[string]any {
	return map[string]any{
		"id_token_email": email,
		"auth_method":    "consumer",
		"token":          map[string]any{"access_token": "test-access", "refresh_token": refresh},
	}
}

func clone(v map[string]any) map[string]any {
	out := make(map[string]any, len(v))
	for k, x := range v {
		if m, ok := x.(map[string]any); ok {
			x = clone(m)
		}
		out[k] = x
	}
	return out
}

func TestManualSecondLoginMustNotOverwriteFirstProfile(t *testing.T) {
	if SameLogin(personal("a@example.com", "refresh-a"), personal("b@example.com", "refresh-b")) {
		t.Fatal("different accounts matched")
	}
}

func TestRotatedTokensStillMatchSamePersonalAccount(t *testing.T) {
	a := personal("A@example.com", "old")
	a["auth_method"] = ""
	if !SameLogin(a, personal("a@example.com", "new")) {
		t.Fatal("rotated token should match")
	}
}

func TestProjectsAndAuthModesAreSeparateProfiles(t *testing.T) {
	a := personal("a@example.com", "same")
	b := clone(a)
	b["auth_method"] = "gcp"
	if SameLogin(a, b) {
		t.Fatal("auth modes should differ")
	}
	c := clone(b)
	b["project_id"] = "project-a"
	c["project_id"] = "project-b"
	if SameLogin(b, c) {
		t.Fatal("projects should differ")
	}
}

func TestUnknownEmailRequiresMatchingRefreshToken(t *testing.T) {
	if !SameLogin(personal("", "same"), personal("", "same")) {
		t.Fatal("same refresh should match")
	}
	if SameLogin(personal("", "a"), personal("", "b")) {
		t.Fatal("different refresh should not match")
	}
	// 都没有 refresh token：只有 access token 完全相同才算同一个登录
	other := personal("", "")
	other["token"].(map[string]any)["access_token"] = "another-access"
	if SameLogin(personal("", ""), other) {
		t.Fatal("different access should not match")
	}
	if !SameLogin(personal("", ""), personal("", "")) {
		t.Fatal("same access should match")
	}
}

func TestLogoutResidueNeverMatchesAnAccount(t *testing.T) {
	residue := mustParse(t, `{"saved_wif_provider": "provider", "token": null}`)
	if HasValidToken(residue) {
		t.Fatal("residue has no token")
	}
	if SameLogin(residue, residue) {
		t.Fatal("residue must not match")
	}
}

func TestParseBOMAndKeepCredentialsOutOfErrors(t *testing.T) {
	if _, err := Parse(bom+"{\"token\":null}", "测试"); err != nil {
		t.Fatal(err)
	}
	_, err := Parse("secret-token-invalid-json", "测试")
	if err == nil || strings.Contains(err.Error(), "secret-token") {
		t.Fatalf("unexpected error: %v", err)
	}
	if err.Error() != "测试 中的登录凭据不是有效 JSON" {
		t.Fatalf("unexpected message: %q", err)
	}
	for _, bad := range []string{`{"a":1} x`, `{"a":1}{}`, ``, `{"a":`, `[1,]`} {
		if _, err := Parse(bad, "s"); err == nil {
			t.Fatalf("%q should fail", bad)
		}
	}
	for _, ok := range []string{" {\"a\":1} \n", bom + bom + "[]", "null", "12"} {
		if _, err := Parse(ok, "s"); err != nil {
			t.Fatalf("%q should parse: %v", ok, err)
		}
	}
}

func TestAccessTokenOnlyLoginIsMatchableButNeverBlocks(t *testing.T) {
	login := mustParse(t, `{"auth_method": "gcp", "token": {"access_token": "at-1"}}`)
	if !SameLogin(login, mustParse(t, `{"auth_method": "gcp", "token": {"access_token": "at-1"}}`)) {
		t.Fatal("same access token should match")
	}
	refreshed := mustParse(t, `{"auth_method": "gcp", "token": {"access_token": "at-2"}}`)
	if SameLogin(login, refreshed) {
		t.Fatal("refreshed access token should not match")
	}
	if Identifiable(login) {
		t.Fatal("access-only login is not identifiable")
	}
	if !Identifiable(personal("", "refresh")) || !Identifiable(personal("a@x.com", "")) {
		t.Fatal("email or refresh token should be identifiable")
	}
}

func TestNonObjectValuesAreSafe(t *testing.T) {
	for _, raw := range []string{`null`, `[1]`, `"x"`, `3`, `{"token":"s"}`, `{"token":[1]}`} {
		v := mustParse(t, raw)
		if HasValidToken(v) || Identifiable(v) || Identity(v) != "" || Summarize(v) != (Summary{}) {
			t.Fatalf("%s should yield empty results", raw)
		}
	}
}

func TestIdentityTrimsAndFallsBack(t *testing.T) {
	v := mustParse(t, `{"id_token_email":"  ","email":5,"account_id":" acct "}`)
	if got := Identity(v); got != "acct" {
		t.Fatalf("identity = %q", got)
	}
	v = mustParse(t, `{"email":" e@x.com ","account_id":"acct"}`)
	if got := Identity(v); got != "e@x.com" {
		t.Fatalf("identity = %q", got)
	}
}

func TestSummarize(t *testing.T) {
	v := mustParse(t, `{"email":"e@x","auth_method":"gcp","project_id":"p","region":"r","user_tier":"u","tier_display_name":"T","token":{"expiry":"2026"}}`)
	want := Summary{"e@x", "gcp", "p", "r", "u", "T", "2026"}
	if got := Summarize(v); got != want {
		t.Fatalf("got %+v", got)
	}
}

func TestEmailComparisonIsASCIIOnly(t *testing.T) {
	// "É" 与 "é" 只在 Unicode 下大小写等价，Rust eq_ignore_ascii_case 视为不同
	if SameLogin(personal("É@x.com", "r"), personal("é@x.com", "r")) {
		t.Fatal("non-ASCII case folding must not match")
	}
	// K (U+212A KELVIN SIGN) 在 strings.EqualFold 下等于 k
	if SameLogin(personal("K@x.com", "r"), personal("k@x.com", "r")) {
		t.Fatal("kelvin sign must not match")
	}
}

func TestWifProviderMissingVsNull(t *testing.T) {
	base := `"id_token_email":"a@x","token":{"refresh_token":"r"}`
	missing := mustParse(t, `{`+base+`}`)
	null := mustParse(t, `{`+base+`,"wif_provider":null}`)
	p1 := mustParse(t, `{`+base+`,"wif_provider":{"name":"p","n":[1,2]}}`)
	p2 := mustParse(t, `{"wif_provider":{"n":[1,2],"name":"p"},`+base+`}`)
	p3 := mustParse(t, `{`+base+`,"wif_provider":{"name":"p","n":[1,2.0]}}`)
	if SameLogin(missing, null) || SameLogin(null, missing) {
		t.Fatal("missing and null must differ")
	}
	if !SameLogin(missing, missing) || !SameLogin(null, null) || !SameLogin(p1, p2) {
		t.Fatal("equal providers should match")
	}
	if SameLogin(p1, p3) {
		t.Fatal("serde_json distinguishes 2 and 2.0")
	}
}

func TestNumberEqualityFollowsSerde(t *testing.T) {
	cases := []struct {
		a, b string
		eq   bool
	}{
		{"1", "1", true},
		{"1", "1.0", false},
		{"1.0", "1e0", true},
		{"10", "1e1", false},
		{"-0", "0", false},
		{"-0", "0.0", true},
		{"-1", "-1", true},
		{"18446744073709551616", "1.8446744073709552e19", true},
	}
	for _, c := range cases {
		a := mustParse(t, c.a)
		b := mustParse(t, c.b)
		if got := valueEqual(a, b); got != c.eq {
			t.Errorf("%s == %s: got %v want %v", c.a, c.b, got, c.eq)
		}
	}
}
