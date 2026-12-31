// Package login 读取当前生效的 Antigravity 登录。
package login

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strings"
	"time"
	"unicode/utf8"

	"agyswitch/internal/paths"
	"agyswitch/internal/stored"
	"agyswitch/internal/winsec"
)

// bom 是 UTF-8 BOM（U+FEFF）。
const bom = string(rune(0xFEFF))

// Candidate 是一个登录来源：Raw 与 RawErr 二选一（RawErr 非 nil 表示读取失败）。
type Candidate struct {
	At     time.Time
	Source string
	Raw    string
	RawErr error
}

// Snapshot 是最新登录来源的快照；Raw 为 nil 表示已退出登录（或没有任何来源）。
type Snapshot struct {
	Raw    *string
	Source *string
}

// SelectLive 取最后写入的来源。同一时间戳时保留靠前者（调用者把 keyring 排在首位），
// 结果确定且不写入任何来源。
func SelectLive(c []Candidate) (Snapshot, error) {
	if len(c) == 0 {
		return Snapshot{}, nil
	}
	candidate := c[0]
	for _, b := range c[1:] {
		if b.At.After(candidate.At) {
			candidate = b
		}
	}
	if candidate.RawErr != nil {
		return Snapshot{}, candidate.RawErr
	}
	raw := strings.TrimLeft(candidate.Raw, bom)
	value, err := stored.Parse(raw, "最新登录来源")
	if err != nil {
		return Snapshot{}, err
	}
	source := candidate.Source
	snap := Snapshot{Source: &source}
	if stored.HasValidToken(value) {
		snap.Raw = &raw
	}
	return snap, nil
}

// ReadLiveSnapshot 收集 keyring、桌面版与 CLI 降级文件，取最后写入的持久化状态（包括退出和损坏），
// 不以旧档案修复/覆盖手动登录。各客户端可能使用不同的降级文件；故障标记可能已过期，不能用它决定是否读取。
func ReadLiveSnapshot() (Snapshot, error) {
	var sources []Candidate
	var keyringErr error
	blob, at, found, err := winsec.CredReadAt(paths.CredTarget)
	switch {
	case err != nil:
		keyringErr = err
	case found:
		c := Candidate{At: at, Source: paths.CredTarget}
		if utf8.Valid(blob) {
			c.Raw = string(blob)
		} else {
			c.RawErr = errors.New("Windows 凭据不是 UTF-8")
		}
		sources = append(sources, c)
	}
	desktop, err := paths.DesktopFallbackFile()
	if err != nil {
		return Snapshot{}, err
	}
	cli, err := paths.CliFallbackFile()
	if err != nil {
		return Snapshot{}, err
	}
	for _, path := range []string{desktop, cli} {
		info, err := os.Stat(path)
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				continue
			}
			var pe *fs.PathError
			if errors.As(err, &pe) {
				err = pe.Err
			}
			return Snapshot{}, fmt.Errorf("无法检查登录文件 %s: %v", paths.RedactPath(path), err)
		}
		c := Candidate{At: info.ModTime(), Source: path}
		if data, err := os.ReadFile(path); err == nil && utf8.Valid(data) {
			c.Raw = string(data)
		} else {
			c.RawErr = errors.New("读取降级凭据失败")
		}
		sources = append(sources, c)
	}
	if len(sources) == 0 && keyringErr != nil {
		return Snapshot{}, keyringErr
	}
	return SelectLive(sources)
}

// ReadLive 返回当前有效登录的原始 JSON；已退出登录时为 nil。
func ReadLive() (*string, error) {
	snap, err := ReadLiveSnapshot()
	if err != nil {
		return nil, err
	}
	return snap.Raw, nil
}
