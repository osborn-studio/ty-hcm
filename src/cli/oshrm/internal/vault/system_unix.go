//go:build !windows

package vault

import (
	"os"
	"syscall"
)

// systemStore 这些系统用自带的工具读写钥匙串，没有直接的接口。
func systemStore() Store {
	return nil
}

// owned 判断是不是本人的文件。
func owned(info os.FileInfo) bool {
	stat, ok := info.Sys().(*syscall.Stat_t)
	return ok && int(stat.Uid) == os.Getuid()
}
