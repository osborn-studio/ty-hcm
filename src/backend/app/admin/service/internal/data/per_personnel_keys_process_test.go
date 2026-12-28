// 共享登记文件的进程隔离测试只使用临时合成密钥。
package data

import (
	"context"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"
	"time"
)

// TestPERConfigKeyCheckProcesses 两个企业各启一个独立进程，共同打开同一份登记。
func TestPERConfigKeyCheckProcesses(t *testing.T) {
	if tenant := os.Getenv("PER_TEST_KEY_CHILD"); tenant != "" {
		runKeyChild(t, tenant)
		return
	}
	first, second := initKeyRows(), initKeyRows()
	for i := range second {
		second[i].Tenant = 8
	}
	rows := append(first, second...)
	path, _ := writeInitKeyFile(t, rows)
	// 同时放行两个已就绪的进程。任何一方报错或丢失都不算成功。
	startKeyChildren(t, path)
	checkConcurrentKeys(t, path, rows)
}

// checkConcurrentKeys 两家均可按原版本读取，再次初始化必须全部报未变更。
func checkConcurrentKeys(t *testing.T, path string, rows []initKeyRow) {
	t.Helper()
	loaded, err := LoadPersonnelKeys(path)
	if err != nil {
		t.Fatal("初始化后仍有未补齐的企业")
	}
	assertInitRowsUsable(t, rows, loaded)
	for _, id := range []int64{7, 8} {
		report, err := InitializePersonnelKeyChecks(path, id)
		if err != nil || report.Initialized != 0 || report.Unchanged != 2 {
			t.Errorf("企业 %d 未完整保留首次更新", id)
		}
	}
}

// runKeyChild 子进程只接收企业编号，临时登记来自隔离工作目录。
func runKeyChild(t *testing.T, tenant string) {
	t.Helper()
	id, err := strconv.ParseInt(tenant, 10, 64)
	dir, dirErr := os.Getwd()
	if err != nil || dirErr != nil || (id != 7 && id != 8) {
		t.Fatal("子进程环境错误")
	}
	if _, err := os.Stdout.Write([]byte{1}); err != nil {
		t.Fatal(err)
	}
	// 父进程关闭共享管道的写端后才允许两边读取。
	if _, err := io.Copy(io.Discard, os.Stdin); err != nil {
		t.Fatal(err)
	}
	report, err := InitializePersonnelKeyChecks(filepath.Join(dir, "keys.json"), id)
	if err != nil || report.Initialized != 2 || report.Unchanged != 0 {
		t.Fatal("首次补齐失败")
	}
}

// startKeyChildren 两个进程共用起跑信号，独立等待各自的退出状态。
func startKeyChildren(t *testing.T, path string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	start, release, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = start.Close(); _ = release.Close() }()
	// 子进程先分别报告就绪，避免启动耗时掩盖写入竞争。
	var children []*exec.Cmd
	for _, id := range []string{"7", "8"} {
		cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestPERConfigKeyCheckProcesses$")
		cmd.Dir, cmd.Stdin, cmd.Env = filepath.Dir(path), start, append(os.Environ(), "PER_TEST_KEY_CHILD="+id)
		readyKeyChild(t, cmd)
		children = append(children, cmd)
	}
	waitKeyChildren(t, release, children)
}

// waitKeyChildren 同时放行并回收每个子进程，不能只检查最后一家的退出状态。
func waitKeyChildren(t *testing.T, release *os.File, children []*exec.Cmd) {
	t.Helper()
	if err := release.Close(); err != nil {
		t.Fatal(err)
	}
	for _, child := range children {
		if err := child.Wait(); err != nil {
			t.Error("子进程未成功完成初始化", err)
		}
	}
}

// readyKeyChild 确认命令进入测试入口且尚未开始读登记。
func readyKeyChild(t *testing.T, cmd *exec.Cmd) {
	t.Helper()
	signal, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err = cmd.Start(); err != nil {
		t.Fatal(err)
	}
	var ready [1]byte
	if _, err = io.ReadFull(signal, ready[:]); err != nil || ready[0] != 1 {
		t.Fatal("子进程未就绪")
	}
}

// TestPERConfigKeyCheckLockInvalid 非私有文件或符号链接不能充当共享锁。
func TestPERConfigKeyCheckLockInvalid(t *testing.T) {
	for _, kind := range []string{"symlink", "shared"} {
		t.Run(kind, func(t *testing.T) {
			path, _ := writeInitKeyFile(t, initKeyRows())
			invalidKeyLock(t, path, kind)
			// 必须在读取或替换之前停办。
			if _, err := InitializePersonnelKeyChecks(path, 7); err != errSecret {
				t.Fatal("允许不安全的锁")
			}
		})
	}
}

// TestPERConfigKeyCheckLockStable 两次替换后同一锁仍在原路径，晚到的进程不会另开互斥域。
func TestPERConfigKeyCheckLockStable(t *testing.T) {
	rows, other := initKeyRows(), initKeyRows()
	for i := range other {
		other[i].Tenant = 8
	}
	path, _ := writeInitKeyFile(t, append(rows, other...))
	if _, err := InitializePersonnelKeyChecks(path, 7); err != nil {
		t.Fatal(err)
	}
	first, err := keyTarget(path + ".lock")
	if err != nil {
		t.Fatal("缺少稳定的私有普通锁文件")
	}
	// 另一企业写回后既不删除也不替换锁对象。
	if _, err := InitializePersonnelKeyChecks(path, 8); err != nil {
		t.Fatal(err)
	}
	second, err := keyTarget(path + ".lock")
	if err != nil || !os.SameFile(first, second) {
		t.Fatal("锁文件随登记一同替换")
	}
}

// invalidKeyLock 创建指向登记的链接或其他用户可读的普通文件。
func invalidKeyLock(t *testing.T, path, kind string) {
	t.Helper()
	lock := path + ".lock"
	if kind == "symlink" {
		if err := os.Symlink(path, lock); err != nil {
			t.Fatal(err)
		}
	} else {
		if err := os.WriteFile(lock, nil, 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(lock, 0644); err != nil {
			t.Fatal(err)
		}
	}
}
