//go:build darwin || dragonfly || freebsd || linux || netbsd || openbsd

// 每份登记使用相邻的持久锁文件，进程结束或关闭描述符时由内核释放独占锁。
package data

import (
	"os"
	"syscall"
)

// lockKeyRegistry 不跟随符号链接，也不在退出时删除其他进程可能已经打开的锁文件。
func lockKeyRegistry(name string) (*os.File, error) {
	f, err := os.OpenFile(name, os.O_CREATE|os.O_RDWR|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0600)
	if err != nil {
		return nil, errSecret
	}
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 || !lockKeyDescriptor(f) {
		_ = f.Close()
		return nil, errSecret
	}
	// 排队期间若路径被改指到别的文件，不得继续使用旧锁写入。
	current, err := keyTarget(name)
	if err != nil || !os.SameFile(info, current) {
		_ = f.Close()
		return nil, errSecret
	}
	return f, nil
}

// lockKeyDescriptor 等待其他命令完成，信号中断时仍须取得锁才能办理。
func lockKeyDescriptor(f *os.File) bool {
	for {
		err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX)
		if err != syscall.EINTR {
			return err == nil
		}
	}
}
