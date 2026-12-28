//go:build perlive && (linux || darwin)

// 本文件只管理本轮子进程组及其回环监听。
package server_test

import (
	"errors"
	"fmt"
	// 网络检查只识别本轮回环监听及其进程归属。
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// perLabAddress 只接受显式指定且当前空闲的非默认回环端口。
func perLabAddress(t *testing.T) string {
	t.Helper()
	port := os.Getenv("PLAT_DIRECTORY_PORT")
	n, err := strconv.ParseUint(port, 10, 16)
	if err != nil || n == 0 || n == 5666 || n == 7788 || strconv.FormatUint(n, 10) != port {
		t.Fatal("人员联验必须指定空闲的非默认端口")
	}
	addr := "127.0.0.1:" + port
	// 先独占再释放地址，避免默认端口被静默复用。
	listener, err := net.Listen("tcp4", addr)
	ensure(t, err)
	ensure(t, listener.Close())
	return addr
}

// perLabModuleRoot 从测试包目录向上确认本次 Go 模块根目录。
func perLabModuleRoot(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	ensure(t, err)
	for {
		info, statErr := os.Stat(filepath.Join(dir, "go.mod"))
		if statErr == nil && !info.IsDir() {
			return dir
		}
		// 每次向上检查一级，直到模块根或文件系统根。
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatal("未找到本次后端模块根目录")
		}
		dir = parent
	}
}

// perLabCommand 从模块根目录运行服务，并放入本轮独立进程组。
func perLabCommand(t *testing.T, l *perLabService) *exec.Cmd {
	t.Helper()
	name, args := perLabCommandLine(t)
	cmd := exec.Command(name, args...)
	cmd.Dir = perLabModuleRoot(t)
	cmd.Env = l.environment()
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	return cmd
}

// perLabCommandLine 默认只读依赖运行源码，也允许复用本轮绝对路径程序。
func perLabCommandLine(t *testing.T) (string, []string) {
	t.Helper()
	bin := os.Getenv("PER_LAB_BIN")
	if bin == "" {
		return "go", []string{"run", "-mod=readonly", "./app/admin/service/cmd/server"}
	}
	// 外部程序必须指向本轮明确给出的绝对路径文件。
	if !filepath.IsAbs(bin) {
		t.Fatal("PER_LAB_BIN 必须使用本轮程序的绝对路径")
	}
	info, err := os.Stat(bin)
	ensure(t, err)
	if info.IsDir() {
		t.Fatal("PER_LAB_BIN 不得指向目录")
	}
	return bin, nil
}

// environment 仅传递服务必需值、材料固定链接和显式工具链白名单。
func (l *perLabService) environment() []string {
	env := []string{"PLAT_DSN=" + os.Getenv("PLAT_DSN"), "PLAT_DIRECTORY_PORT=" + os.Getenv("PLAT_DIRECTORY_PORT"),
		"PLAT_WORKSPACE=1", "PLAT_BOOKS=1", "VITE_AES_KEY=" + l.fixture.key}
	for _, key := range []string{"PATH", "HOME", "GOROOT", "GOPATH", "GOCACHE", "GOMODCACHE", "TMPDIR", "TZ"} {
		if value := os.Getenv(key); value != "" {
			env = append(env, key+"="+value)
		}
	}
	// 仅限本轮测试创建的合成目录，未提供时保留原装配。
	if l.synthetic != "" {
		env = append(env, legacySwitch18+"=1", "PLAT_PER_KEYS_FILE="+l.synthetic)
	}
	// 子进程只见私有固定路径，父测试可安全修改原环境变量。
	for _, key := range l.materialKeys() {
		env = append(env, key+"="+filepath.Join(l.root, key))
	}
	return env
}

// start 在限定启动窗口内核验监听确属本轮进程组。
func (l *perLabService) start(t *testing.T) {
	t.Helper()
	ensure(t, l.syncMaterials())
	cmd := perLabCommand(t, l)
	ensure(t, cmd.Start())
	l.cmd = cmd
	deadline := time.Now().Add(2 * time.Minute)
	// 启动窗口内仅轮询套接字归属，不发送业务请求。
	for time.Now().Before(deadline) {
		if l.ownsSocket() {
			t.Logf("人员独立服务监听已核验，进程组=%d", cmd.Process.Pid)
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	l.stop(t)
	t.Fatal("本轮真实服务未通过回环监听归属核验")
}

// stop 只结束本轮进程组，保留随机模式及全部合成数据供核对。
func (l *perLabService) stop(t *testing.T) {
	t.Helper()
	l.client.CloseIdleConnections()
	if l.cmd == nil {
		return
	}
	// 只向已记录的本轮进程组发送终止信号。
	pid := l.cmd.Process.Pid
	if err := syscall.Kill(-pid, syscall.SIGKILL); err != nil && !errors.Is(err, syscall.ESRCH) {
		t.Errorf("结束本轮进程组失败：%v", err)
	}
	if err := l.cmd.Wait(); err == nil {
		t.Error("被终止的本轮服务异常返回成功状态")
	}
	l.cmd = nil
}

// ownsSocket 将监听套接字 inode 与本进程组任一成员的文件描述符对应。
func (l *perLabService) ownsSocket() bool {
	// macOS 没有 procfs，显式匹配二进制 PID、IPv4 回环地址和端口。
	if runtime.GOOS == "darwin" {
		pid := strconv.Itoa(l.cmd.Process.Pid)
		out, err := exec.Command("/usr/sbin/lsof", "-nP", "-a", "-p", pid, "-iTCP@"+l.addr, "-sTCP:LISTEN", "-Fn").Output()
		return err == nil && strings.Contains(string(out), "\nn"+l.addr+"\n")
	}
	raw, err := os.ReadFile("/proc/net/tcp")
	if err != nil {
		return false
	}
	inode := perLabSocketInode(raw, l.addr)
	if inode == "" {
		return false
	}
	// 对进程组所有成员核对同一监听 inode。
	for _, pid := range perLabGroupPIDs(l.cmd.Process.Pid) {
		fds, _ := filepath.Glob("/proc/" + pid + "/fd/*")
		if perLabHasSocket(fds, inode) {
			return true
		}
	}
	return false
}

// perLabSocketInode 只查找指定 IPv4 回环地址上的 LISTEN 套接字。
func perLabSocketInode(raw []byte, addr string) string {
	_, port, err := net.SplitHostPort(addr)
	n, convErr := strconv.Atoi(port)
	if err != nil || convErr != nil {
		return ""
	}
	want := fmt.Sprintf("0100007F:%04X", n)
	// proc 的每一行只接受目标地址和 LISTEN 状态。
	for _, line := range strings.Split(string(raw), "\n") {
		fields := strings.Fields(line)
		if len(fields) > 9 && fields[1] == want && fields[3] == "0A" {
			return fields[9]
		}
	}
	return ""
}

// perLabGroupPIDs 通过 proc 状态中的进程组号收集本轮全部成员。
func perLabGroupPIDs(root int) []string {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return nil
	}
	want := strconv.Itoa(root)
	var pids []string
	// 只收集进程组号完全匹配的目录项。
	for _, entry := range entries {
		stat, readErr := os.ReadFile("/proc/" + entry.Name() + "/stat")
		if entry.IsDir() && readErr == nil && perLabPGRP(stat) == want {
			pids = append(pids, entry.Name())
		}
	}
	return pids
}

// perLabPGRP 跳过可含空格的命令名后读取进程组号。
func perLabPGRP(raw []byte) string {
	text := string(raw)
	end := strings.LastIndex(text, ")")
	if end < 0 {
		return ""
	}
	fields := strings.Fields(text[end+1:])
	if len(fields) < 3 {
		return ""
	}
	return fields[2]
}

// perLabHasSocket 核对进程文件描述符是否指向已发现的监听套接字。
func perLabHasSocket(fds []string, inode string) bool {
	want := "socket:[" + inode + "]"
	for _, fd := range fds {
		name, err := os.Readlink(fd)
		if err == nil && name == want {
			return true
		}
	}
	return false
}
