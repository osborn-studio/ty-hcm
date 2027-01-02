package vault

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"

	"oshrm/internal/reply"
)

// fileName 没有钥匙串时保存登录信息的文件。
const fileName = "credentials.json"

// fileStore 只有本人能读写的文件。
type fileStore struct {
	dir string // 所在文件夹
}

// Load 权限不对就拒绝，不能当成没有登录。
func (s fileStore) Load() ([]byte, error) {
	path := filepath.Join(s.dir, fileName)
	// 文件夹和文件都要查，只查文件时别人仍能把它换掉。
	for _, target := range []string{s.dir, path} {
		err := private(target, target == s.dir)
		if errors.Is(err, fs.ErrNotExist) {
			return nil, nil
		}
		if err != nil {
			return nil, err
		}
	}
	return os.ReadFile(path)
}

// Save 先写临时文件再改名，中断时不会留下半份内容。
func (s fileStore) Save(data []byte) error {
	if err := os.MkdirAll(s.dir, 0o700); err != nil {
		return err
	}
	if err := private(s.dir, true); err != nil {
		return err
	}
	// 系统建立的临时文件本来就只有本人能读写。
	tmp, err := os.CreateTemp(s.dir, ".tmp-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.Write(data)
	// 写入和关闭都成功才算写好。
	if err = errors.Join(err, tmp.Close()); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), filepath.Join(s.dir, fileName))
}

// Clear 删除文件。权限不对时也要能删，否则没法退出登录。
func (s fileStore) Clear() error {
	err := os.Remove(filepath.Join(s.dir, fileName))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return err
}

// private 只接受本人所有、别人不能读写的文件或文件夹，不跟随链接。
func private(path string, dir bool) error {
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	kind := info.Mode().IsRegular()
	if dir {
		kind = info.IsDir()
	}
	// 种类、权限、所有人有一样不对就拒绝，不自动改权限，让本人知道出过问题。
	if !kind || info.Mode().Perm()&0o077 != 0 || !owned(info) {
		return reply.NewFault(reply.Internal, "保存登录信息的位置可能被别人读到，已拒绝使用："+path,
			"请运行 oshrm logout，再把这个文件夹改成只有你自己能读写，然后重新登录")
	}
	return nil
}
