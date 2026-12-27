// 启动装配只从部署配置与本机私有套接字决定是否启用识别，缺项时保持停用不报错。
package service

import (
	"net"
	"os"
	"path/filepath"
	"testing"
)

// TestPER0022InstalledRecognition 无配置、目录不可用或尚无私有套接字时停用，具备条件才启用。
func TestPER0022InstalledRecognition(t *testing.T) {
	t.Setenv("PLAT_PER_OCR_DIR", "")
	t.Setenv("PLAT_PER_OCR_SLOTS", "")
	if cfg := InstalledRecognition(); cfg.Enabled || cfg.Reader != nil || cfg.Version != "MANUAL" {
		t.Fatal("无配置仍启用识别")
	}
	dir, err := os.MkdirTemp("/tmp", "r22cfg")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	if err = os.Chmod(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PLAT_PER_OCR_DIR", dir)
	if cfg := InstalledRecognition(); cfg.Enabled {
		t.Fatal("没有私有套接字仍启用识别")
	}
	// 模型缺失时部署进程不会绑定套接字，启动装配按停用处理。
	l, err := net.ListenUnix("unix", &net.UnixAddr{Name: filepath.Join(dir, "reader.sock"), Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Close() }()
	cfg := InstalledRecognition()
	if !cfg.Enabled || cfg.Version != PaddleOCR(dir, true).Version || cfg.Timeout <= 0 || cfg.Slots != 1 {
		t.Fatal("配置齐全仍未装配本机识别", cfg)
	}
	t.Setenv("PLAT_PER_OCR_SLOTS", "3")
	if got := InstalledRecognition(); got.Slots != 3 {
		t.Fatal("并发上限未按配置读取", got.Slots)
	}
	t.Setenv("PLAT_PER_OCR_SLOTS", "not-a-number")
	if got := InstalledRecognition(); got.Slots != 1 {
		t.Fatal("无效并发配置未回到单执行位", got.Slots)
	}
}
