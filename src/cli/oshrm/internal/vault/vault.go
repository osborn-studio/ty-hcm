// Package vault 保存登录信息：有系统钥匙串就用钥匙串，没有时才用只有本人能读的文件。
package vault

import (
	"os"
	"path/filepath"
	"runtime"

	"oshrm/internal/reply"
)

// sizeLimit 登录信息的大小上限，超过说明内容不对。
const sizeLimit = 2048

// Store 存一份登录信息。没有保存过时 Load 返回空，不算出错。
type Store interface {
	Load() ([]byte, error)  // 读出
	Save(data []byte) error // 覆盖保存
	Clear() error           // 清除，本来就没有也算成功
}

// Options 选择保存方式需要的条件，测试时整体替换。
type Options struct {
	Platform string // 操作系统
	Dir      string // 本程序的配置目录
	Tool     string // 系统钥匙串工具的位置，空表示没有
}

// Open 按这台电脑的情况打开登录信息。
func Open() (Store, error) {
	// Windows 用系统自带的凭据管理器，不落文件。
	if s := systemStore(); s != nil {
		return s, nil
	}
	dir, err := Dir(os.Getenv)
	if err != nil {
		return nil, err
	}
	return open(Options{Platform: runtime.GOOS, Dir: dir, Tool: systemTool(runtime.GOOS, os.Getenv)}), nil
}

// open 工具存在就用钥匙串，否则用文件。
func open(o Options) Store {
	file := fileStore{dir: o.Dir}
	tool, ok := toolFor(o.Platform, o.Tool)
	if !ok || !exists(o.Tool) {
		return file
	}
	return layered{main: tool, old: file}
}

// exists 判断工具在不在。
func exists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}

// Dir 返回配置目录，和同类命令行一样放在 ~/.config 下面。
func Dir(getenv func(string) string) (string, error) {
	// 只认完整路径，避免把令牌写到当前目录里。
	if base := getenv("XDG_CONFIG_HOME"); filepath.IsAbs(base) {
		return filepath.Join(base, "oshrm"), nil
	}
	home := getenv("HOME")
	if !filepath.IsAbs(home) {
		return "", reply.NewFault(reply.Internal, "找不到你的家目录，没有地方保存登录信息", "请在正常登录的终端里运行")
	}
	return filepath.Join(home, ".config", "oshrm"), nil
}

// layered 用钥匙串保存，同时清掉以前留在文件里的登录信息。
type layered struct {
	main Store // 系统钥匙串
	old  Store // 以前可能用过的文件
}

// Load 只从钥匙串读。
func (l layered) Load() ([]byte, error) {
	return l.main.Load()
}

// Save 存进钥匙串以后清掉旧文件。
func (l layered) Save(data []byte) error {
	if err := l.main.Save(data); err != nil {
		return err
	}
	return l.old.Clear()
}

// Clear 两边都清，一边出错也要清另一边。
func (l layered) Clear() error {
	first, second := l.main.Clear(), l.old.Clear()
	if first != nil {
		return first
	}
	return second
}
