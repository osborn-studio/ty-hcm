//go:build unix

// 标准输入口令文件的属主检查。
package perconfig

import (
	"os"
	"syscall"
)

// passwordFileOwner 以打开文件的属主和命令的有效身份为准。
func passwordFileOwner(info os.FileInfo) bool {
	stat, ok := info.Sys().(*syscall.Stat_t)
	return ok && int64(stat.Uid) == int64(os.Geteuid())
}
