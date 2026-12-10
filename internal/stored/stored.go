// Package stored 解析 Antigravity 持久化的登录凭据（StoredToken）。
package stored

import (
	"encoding/json"
	"fmt"
	"io"
	"math"
	"strconv"
	"strings"
)

// bom 是 UTF-8 BOM（U+FEFF）。
const bom = string(rune(0xFEFF))

// Summary 是界面展示用的登录摘要。
type Summary struct {
	Email           string `json:"email"`
	AuthMethod      string `json:"auth_method"`
	ProjectID       string `json:"project_id"`
	Region          string `json:"region"`
	UserTier        string `json:"user_tier"`
	TierDisplayName string `json:"tier_display_name"`
	Expiry          string `json:"expiry"`
}

// Parse 解析任意合法 JSON（去掉开头 BOM，不允许尾随内容）。
// 不把 JSON 原文或解析器上下文带入错误，避免泄露凭据。
func Parse(raw, source string) (any, error) {
	dec := json.NewDecoder(strings.NewReader(strings.TrimLeft(raw, bom)))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return nil, invalid(source)
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil, invalid(source)
	}
	return v, nil
}

func invalid(source string) error {
	return fmt.Errorf("%s 中的登录凭据不是有效 JSON", source)
}

// field 等价于 serde_json 的 v.get(k)：非 object 或键缺失时返回 ok=false。
func field(v any, k string) (any, bool) {
	m, ok := v.(map[string]any)
	if !ok {
		return nil, false
	}
	x, ok := m[k]
	return x, ok
}

// at 等价于 v[k]：缺失时得到 null（nil）。
func at(v any, k string) any {
	x, _ := field(v, k)
	return x
}

// str 等价于 v[k].as_str().unwrap_or("")。
func str(v any, k string) string {
	s, _ := at(v, k).(string)
	return s
}

// HasValidToken：退出登录后后端可能留下不含 token 的残余条目，需要排除。
func HasValidToken(v any) bool {
	t := at(v, "token")
	return str(t, "refresh_token") != "" || str(t, "access_token") != ""
}

// Identity 依次取 id_token_email、email、account_id 中第一个去空白后非空的值（返回去空白后的值）。
// 不以 google_accounts.json 等客户端缓存补充身份：它们可能仍指向上次登录。
func Identity(v any) string {
	for _, k := range []string{"id_token_email", "email", "account_id"} {
		if s, ok := at(v, k).(string); ok {
			if s = strings.TrimSpace(s); s != "" {
				return s
			}
		}
	}
	return ""
}

// Summarize 提取界面展示所需字段。
func Summarize(v any) Summary {
	return Summary{
		Email:           Identity(v),
		AuthMethod:      str(v, "auth_method"),
		ProjectID:       str(v, "project_id"),
		Region:          str(v, "region"),
		UserTier:        str(v, "user_tier"),
		TierDisplayName: str(v, "tier_display_name"),
		Expiry:          str(at(v, "token"), "expiry"),
	}
}

// SameLogin 只在身份和登录模式都一致时返回 true。active.txt 只是上次选择，不能证明当前身份。
func SameLogin(a, b any) bool {
	if !HasValidToken(a) || !HasValidToken(b) {
		return false
	}
	sa, sb := Summarize(a), Summarize(b)
	method := func(s string) string {
		if s == "" {
			return "consumer"
		}
		return s
	}
	if method(sa.AuthMethod) != method(sb.AuthMethod) ||
		sa.ProjectID != sb.ProjectID ||
		sa.Region != sb.Region ||
		!optionEqual(a, b, "wif_provider") {
		return false
	}
	if sa.Email != "" && sb.Email != "" {
		return equalFoldASCII(sa.Email, sb.Email)
	}
	ta, tb := at(a, "token"), at(b, "token")
	ar, br := str(ta, "refresh_token"), str(tb, "refresh_token")
	if ar == "" && br == "" {
		// 没有邮箱也没有 refresh token 时，Antigravity 自己也只按 access token 区分
		aa, ba := str(ta, "access_token"), str(tb, "access_token")
		return aa != "" && aa == ba
	}
	return ar != "" && ar == br
}

// Identifiable：能否认出这个登录是谁（有邮箱或 refresh token）。
func Identifiable(v any) bool {
	return Summarize(v).Email != "" || str(at(v, "token"), "refresh_token") != ""
}

// optionEqual 等价于 a.get(k) == b.get(k)：区分键缺失与值为 null。
func optionEqual(a, b any, k string) bool {
	x, okA := field(a, k)
	y, okB := field(b, k)
	if okA != okB {
		return false
	}
	return !okA || valueEqual(x, y)
}

// equalFoldASCII 等价于 Rust 的 str::eq_ignore_ascii_case。
func equalFoldASCII(a, b string) bool {
	if len(a) != len(b) {
		return false
	}
	lower := func(c byte) byte {
		if 'A' <= c && c <= 'Z' {
			return c + ('a' - 'A')
		}
		return c
	}
	for i := 0; i < len(a); i++ {
		if lower(a[i]) != lower(b[i]) {
			return false
		}
	}
	return true
}

// valueEqual 复刻 serde_json::Value 的 PartialEq（数字按 PosInt/NegInt/Float 区分）。
func valueEqual(x, y any) bool {
	switch xv := x.(type) {
	case nil:
		return y == nil
	case bool:
		yv, ok := y.(bool)
		return ok && xv == yv
	case string:
		yv, ok := y.(string)
		return ok && xv == yv
	case json.Number:
		yv, ok := y.(json.Number)
		return ok && parseNumber(string(xv)) == parseNumber(string(yv))
	case []any:
		yv, ok := y.([]any)
		if !ok || len(xv) != len(yv) {
			return false
		}
		for i := range xv {
			if !valueEqual(xv[i], yv[i]) {
				return false
			}
		}
		return true
	case map[string]any:
		yv, ok := y.(map[string]any)
		if !ok || len(xv) != len(yv) {
			return false
		}
		for k, a := range xv {
			b, ok := yv[k]
			if !ok || !valueEqual(a, b) {
				return false
			}
		}
		return true
	}
	return false
}

type numKind int

const (
	posInt numKind = iota
	negInt
	float
)

type number struct {
	kind numKind
	u    uint64
	i    int64
	f    float64
}

// parseNumber 按 serde_json 的规则归类数字：无小数点/指数的非负整数为 PosInt(u64)，
// 负整数为 NegInt(i64)（-0 为 Float），溢出或带小数/指数时为 Float。
func parseNumber(s string) number {
	if !strings.ContainsAny(s, ".eE") {
		if !strings.HasPrefix(s, "-") {
			if u, err := strconv.ParseUint(s, 10, 64); err == nil {
				return number{kind: posInt, u: u}
			}
		} else if i, err := strconv.ParseInt(s, 10, 64); err == nil && i != 0 {
			return number{kind: negInt, i: i}
		}
	}
	f, err := strconv.ParseFloat(s, 64)
	if err != nil && !math.IsInf(f, 0) {
		f = math.NaN()
	}
	if f == 0 {
		f = 0 // -0.0 == 0.0 in serde_json; normalize so struct comparison agrees
	}
	return number{kind: float, f: f}
}
