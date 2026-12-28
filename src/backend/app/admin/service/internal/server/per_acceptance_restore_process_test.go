//go:build perlive && (linux || darwin)

// 本文件仅封装 pg_dump、pg_restore 子进程和停服后的回环端口关闭检查。
package server_test

import (
	"io"
	"net"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

// perRestoreDump 将指定随机模式以自定义格式写入本次临时目录。
func perRestoreDump(t *testing.T, raw, schema string) string {
	t.Helper()
	archive := filepath.Join(t.TempDir(), "per.restore")
	args := []string{"-w", "-Fc", "-n", schema, "--no-owner", "--no-acl", "--strict-names", "-f", archive}
	perRestoreRunCommand(t, "pg_dump", raw, args)
	info, err := os.Stat(archive)
	ensure(t, err)
	// 空归档不能作为恢复证据，文件只由本次测试持有。
	if info.Size() == 0 {
		t.Fatal("数据库备份文件为空")
	}
	return archive
}

// perRestoreApply 单事务恢复到独立库，不清理、不删除也不覆盖既有对象。
func perRestoreApply(t *testing.T, raw, archive string) {
	t.Helper()
	args := []string{"-w", "-d", "plat_dev", "--exit-on-error", "--single-transaction", "--no-owner", "--no-acl", archive}
	perRestoreRunCommand(t, "pg_restore", raw, args)
}

// perRestoreRunCommand 屏蔽标准输出和错误原文，只报告工具名及退出状态。
func perRestoreRunCommand(t *testing.T, name, raw string, args []string) {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), name, args...)
	cmd.Env = perRestorePGEnv(raw)
	cmd.Stdout, cmd.Stderr = io.Discard, io.Discard
	if err := cmd.Run(); err != nil {
		t.Fatalf("%s 隔离恢复命令失败：%v", name, err)
	}
}

// perRestorePGEnv 仅从已校验地址拆出连接变量，PGPASSWORD 只存在子进程环境。
func perRestorePGEnv(raw string) []string {
	u, _ := url.Parse(raw)
	password, _ := u.User.Password()
	env := []string{"PGHOST=" + u.Hostname(), "PGPORT=" + u.Port(), "PGDATABASE=" + u.Path[1:],
		"PGUSER=" + u.User.Username(), "PGPASSWORD=" + password, "PGSSLMODE=disable"}
	// 只继承执行工具必需的非敏感路径和时区，不复制父进程数据库变量。
	for _, key := range []string{"PATH", "HOME", "TMPDIR", "TZ"} {
		if value := os.Getenv(key); value != "" {
			env = append(env, key+"="+value)
		}
	}
	return env
}

// perRestorePortClosed 通过可立即独占原地址确认本次服务监听已经关闭。
func perRestorePortClosed(t *testing.T, lab *perLabService) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		listener, err := net.Listen("tcp4", lab.addr)
		if err == nil {
			ensure(t, listener.Close())
			return
		}
		// 等待内核释放本次旧监听，不访问其他端口或服务。
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("本次服务停止后原回环端口仍被占用")
}
