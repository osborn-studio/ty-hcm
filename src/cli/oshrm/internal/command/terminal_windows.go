package command

import (
	"os"
	"syscall"
)

// Terminal 判断是不是真的控制台。空设备和管道都读不出控制台状态。
func Terminal(f *os.File) bool {
	var mode uint32
	return syscall.GetConsoleMode(syscall.Handle(f.Fd()), &mode) == nil
}
