//go:build !windows

package command

import "os"

// Terminal 判断是不是真的终端。空设备也算字符设备，要单独排除，否则没有人看着时会一直等。
func Terminal(f *os.File) bool {
	info, err := f.Stat()
	if err != nil || info.Mode()&os.ModeCharDevice == 0 {
		return false
	}
	null, err := os.Stat(os.DevNull)
	return err == nil && !os.SameFile(info, null)
}
