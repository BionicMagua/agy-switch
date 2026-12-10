// Package profiles 管理 DPAPI 加密的账号档案。
package profiles

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"unicode"
	"unicode/utf8"

	"agyswitch/internal/paths"
	"agyswitch/internal/winsec"
)

// Profile 是一个保存的账号档案；字段顺序与 JSON 形态与 Rust 版一致。
type Profile struct {
	Name      string  `json:"name"`
	SavedAt   uint64  `json:"saved_at"`
	TokenJSON string  `json:"token_json"`
	ADC       *string `json:"adc"`
}

// Loaded 是 ReadAll 中的一项：单个档案读取失败时 Err 非 nil，不影响其他档案。
type Loaded struct {
	Profile Profile
	Err     error
}

const forbidden = "\\/:*?\"<>|."

// ValidName 校验档案名称。
func ValidName(name string) error {
	n := strings.TrimSpace(name)
	if n == "" || utf8.RuneCountInString(n) > 50 {
		return errors.New("名称需为 1~50 个字符")
	}
	if n != name ||
		strings.IndexFunc(name, func(c rune) bool { return unicode.IsControl(c) || strings.ContainsRune(forbidden, c) }) >= 0 ||
		strings.HasSuffix(name, " ") {
		return errors.New("名称不能包含 \\ / : * ? \" < > | . 等字符，且首尾不能有空格")
	}
	return nil
}

// Path 返回档案文件路径（会先校验名称）。
func Path(name string) (string, error) {
	if err := ValidName(name); err != nil {
		return "", err
	}
	dir, err := paths.ProfilesDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, name+".bin"), nil
}

// Exists 等价于 profile_path(name)?.exists()：路径无法检查时视为不存在。
func Exists(name string) (bool, error) {
	p, err := Path(name)
	if err != nil {
		return false, err
	}
	_, err = os.Stat(p)
	return err == nil, nil
}

// Load 读取并解密档案。
func Load(name string) (Profile, error) {
	p, err := Path(name)
	if err != nil {
		return Profile{}, err
	}
	return loadFile(p)
}

func loadFile(p string) (Profile, error) {
	enc, err := os.ReadFile(p)
	if err != nil {
		return Profile{}, fmt.Errorf("读取档案失败: %v", unwrapPath(err))
	}
	plain, err := winsec.Unprotect(enc)
	if err != nil {
		return Profile{}, err
	}
	prof, err := decode(plain)
	if err != nil {
		return Profile{}, fmt.Errorf("档案损坏: %v", err)
	}
	return prof, nil
}

// Store 加密并原子写入档案：先写临时文件再替换，写到一半中断也不会损坏原档案。
func Store(p Profile) error {
	plain, err := encode(p)
	if err != nil {
		return err
	}
	enc, err := winsec.Protect(plain)
	if err != nil {
		return err
	}
	path, err := Path(p.Name)
	if err != nil {
		return err
	}
	tmp := path + ".tmp" // with_extension("bin.tmp")
	if err := os.WriteFile(tmp, enc, 0o666); err != nil {
		return unwrapPath(err)
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("保存档案失败: %v", unwrapPath(err))
	}
	return nil
}

// ReadAll 读取档案目录下所有扩展名恰为 .bin 的档案；目录缺失时返回空列表。
func ReadAll() ([]Loaded, error) {
	dir, err := paths.ProfilesDirPath()
	if err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return []Loaded{}, nil
	}
	if err != nil {
		return nil, unwrapPath(err)
	}
	out := []Loaded{}
	for _, e := range entries {
		stem, ok := binStem(e.Name())
		if !ok {
			continue
		}
		if err := ValidName(stem); err != nil {
			out = append(out, Loaded{Err: fmt.Errorf("档案「%s」读取失败: %v", stem, err)})
			continue
		}
		prof, err := loadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			out = append(out, Loaded{Err: fmt.Errorf("档案「%s」读取失败: %v", stem, err)})
			continue
		}
		out = append(out, Loaded{Profile: prof})
	}
	return out, nil
}

// binStem 复刻 Rust Path::extension/file_stem：最后一个点之前为空（如 ".bin"）时没有扩展名。
func binStem(file string) (string, bool) {
	i := strings.LastIndexByte(file, '.')
	if i <= 0 || file[i+1:] != "bin" {
		return "", false
	}
	return file[:i], true
}

// GetActive 返回上次选择的档案名；文件缺失、不可读或为空时返回 false。
func GetActive() (string, bool) {
	p, err := paths.ActiveFilePath()
	if err != nil {
		return "", false
	}
	data, err := os.ReadFile(p)
	if err != nil || !utf8.Valid(data) {
		return "", false
	}
	s := strings.TrimSpace(string(data))
	return s, s != ""
}

// SetActive 记录上次选择的档案名。
func SetActive(name string) error {
	p, err := paths.ActiveFile()
	if err != nil {
		return err
	}
	if err := os.WriteFile(p, []byte(name), 0o666); err != nil {
		return unwrapPath(err)
	}
	return nil
}

// ClearActive 删除 active.txt，忽略任何错误。
func ClearActive() {
	if p, err := paths.ActiveFile(); err == nil {
		_ = os.Remove(p)
	}
}

// BackupName 根据邮箱本地部分生成不重名的自动备份档案名。
func BackupName(email string, exists func(string) (bool, error)) (string, error) {
	local, _, _ := strings.Cut(email, "@")
	var cleaned strings.Builder
	lastDash := true
	for _, c := range local {
		isSep := unicode.IsControl(c) || unicode.IsSpace(c) || strings.ContainsRune(forbidden, c)
		if isSep || c == '-' {
			if !lastDash {
				cleaned.WriteRune('-')
				lastDash = true
			}
		} else {
			cleaned.WriteRune(c)
			lastDash = false
		}
	}
	trimmed := []rune(strings.Trim(cleaned.String(), "-"))
	if len(trimmed) > 20 {
		trimmed = trimmed[:20]
	}
	prefix := strings.TrimRight(string(trimmed), "-")
	if prefix == "" {
		prefix = "未知账号"
	}
	base := "自动备份-" + prefix
	taken, err := exists(base)
	if err != nil {
		return "", err
	}
	if !taken {
		if err := ValidName(base); err != nil {
			return "", err
		}
		return base, nil
	}
	for i := 2; i <= 999; i++ {
		name := fmt.Sprintf("%s-%d", base, i)
		taken, err := exists(name)
		if err != nil {
			return "", err
		}
		if !taken {
			if err := ValidName(name); err != nil {
				return "", err
			}
			return name, nil
		}
	}
	return "", errors.New("自动备份名称已用完，请先保存当前登录")
}

// encode 与 serde_json::to_vec 等价：紧凑格式、adc 为 null 时保留、不转义 HTML 字符。
func encode(p Profile) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(p); err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(buf.Bytes(), []byte("\n")), nil
}

// decode 按 serde 派生 Deserialize 的规则解析：键名区分大小写、拒绝重复字段、
// name/saved_at/token_json 必须存在且不能为 null、adc 可缺失或为 null、不允许尾随内容。
func decode(data []byte) (Profile, error) {
	var p Profile
	if !utf8.Valid(data) {
		return p, errors.New("invalid unicode code point")
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	tok, err := dec.Token()
	if err != nil {
		return p, err
	}
	if d, ok := tok.(json.Delim); !ok || d != '{' {
		return p, errors.New("invalid type: expected struct Profile")
	}
	seen := map[string]bool{}
	for dec.More() {
		tok, err := dec.Token()
		if err != nil {
			return p, err
		}
		key := tok.(string)
		var raw json.RawMessage
		if err := dec.Decode(&raw); err != nil {
			return p, err
		}
		var target any
		switch key {
		case "name":
			target = &p.Name
		case "saved_at":
			target = &p.SavedAt
		case "token_json":
			target = &p.TokenJSON
		case "adc":
			target = &p.ADC
		default:
			continue
		}
		if seen[key] {
			return p, fmt.Errorf("duplicate field `%s`", key)
		}
		seen[key] = true
		if key != "adc" && bytes.Equal(raw, []byte("null")) {
			return p, fmt.Errorf("invalid type: null, field `%s`", key)
		}
		if err := json.Unmarshal(raw, target); err != nil {
			return p, err
		}
	}
	if _, err := dec.Token(); err != nil { // '}'
		return p, err
	}
	if _, err := dec.Token(); err != io.EOF {
		return p, errors.New("trailing characters")
	}
	for _, k := range []string{"name", "saved_at", "token_json"} {
		if !seen[k] {
			return p, fmt.Errorf("missing field `%s`", k)
		}
	}
	return p, nil
}

// unwrapPath 去掉 *fs.PathError 的操作与路径前缀，与 Rust io::Error 的展示一致（只有系统错误信息）。
func unwrapPath(err error) error {
	var pe *os.PathError
	if errors.As(err, &pe) {
		return pe.Err
	}
	return err
}
