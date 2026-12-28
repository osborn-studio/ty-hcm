//go:build !darwin && !dragonfly && !freebsd && !linux && !netbsd && !openbsd

// 没有可用的文件互斥实现时禁止无锁初始化。
package data

import "os"

// lockKeyRegistry 不支持文件锁的平台拒绝改写登记。
func lockKeyRegistry(_ string) (*os.File, error) {
	return nil, errSecret
}
