//go:build unix

// 登录信息保存的测试：全部用临时目录和假的钥匙串工具，不碰这台电脑真正的钥匙串。
package vault

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"oshrm/internal/testkit"
)

// secret 测试用的登录信息，里面带一个假令牌。
const secret = `{"server":"https://hr.example.com","token":"oshrm_pat_FAKEfakeFAKEfakeFAKEfake0000"}`

// must 出错就停下。
func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// refused 必须失败，而且报错里没有令牌。
func refused(t *testing.T, what string, err error) {
	t.Helper()
	if err == nil {
		t.Errorf("%s 应当拒绝", what)
		return
	}
	// 交给工具的是换过写法的令牌，两种写法都不能出现。
	for _, bad := range []string{"FAKEfake", encode([]byte(secret))[:16]} {
		if strings.Contains(err.Error(), bad) {
			t.Errorf("%s 的报错带出了令牌：%v", what, err)
		}
	}
}

// roundTrip 存、读、清除各走一遍，没有存过时读到空。
func roundTrip(t *testing.T, s Store) {
	t.Helper()
	// 清除两次，第二次本来就没有，也不算错。
	for range 2 {
		must(t, s.Clear())
		got, err := s.Load()
		if err != nil || len(got) != 0 {
			t.Fatalf("没有存过应当读到空：%q %v", got, err)
		}
	}
	must(t, s.Save([]byte(`{"old":1}`)))
	must(t, s.Save([]byte(secret)))
	got, err := s.Load()
	if err != nil || string(got) != secret {
		t.Fatalf("读回来不一样：%q %v", got, err)
	}
}

// TestVaultFile 没有钥匙串时用文件，文件和文件夹都只有本人能读。
func TestVaultFile(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "a", "oshrm")
	s := open(Options{Platform: "darwin", Dir: dir, Tool: "/没有/这个工具"})
	roundTrip(t, s)
	for path, want := range map[string]os.FileMode{dir: 0o700, filepath.Join(dir, fileName): 0o600} {
		info, err := os.Lstat(path)
		must(t, err)
		if info.Mode().Perm() != want {
			t.Errorf("%s 的权限是 %o，应为 %o", path, info.Mode().Perm(), want)
		}
	}
	// 不留下写到一半的临时文件。
	if rows, _ := os.ReadDir(dir); len(rows) != 1 {
		t.Errorf("多出了文件：%v", rows)
	}
}

// TestVaultFileRefuse 别人能读、是链接、不是普通文件时都拒绝读取。
func TestVaultFileRefuse(t *testing.T) {
	cases := map[string]func(dir, file string) error{
		"文件别人能读":  func(_, file string) error { return os.Chmod(file, 0o644) },
		"文件同组能读":  func(_, file string) error { return os.Chmod(file, 0o640) },
		"文件夹别人能进": func(dir, _ string) error { return os.Chmod(dir, 0o755) },
		"文件是链接": func(dir, file string) error {
			other := filepath.Join(dir, "other")
			return errorsOf(os.Rename(file, other), os.Symlink(other, file))
		},
		"文件变成文件夹": func(_, file string) error { return errorsOf(os.Remove(file), os.Mkdir(file, 0o700)) },
	}
	// 先正常存好，再弄坏，然后读。
	for name, spoil := range cases {
		dir := filepath.Join(t.TempDir(), "oshrm")
		s := open(Options{Platform: "linux", Dir: dir})
		must(t, s.Save([]byte(secret)))
		must(t, spoil(dir, filepath.Join(dir, fileName)))
		_, err := s.Load()
		refused(t, name, err)
	}
}

// errorsOf 返回第一个错误。
func errorsOf(all ...error) error {
	for _, err := range all {
		if err != nil {
			return err
		}
	}
	return nil
}

// TestVaultFileSaveRefuse 文件夹别人能进时不保存，也不悄悄改权限。
func TestVaultFileSaveRefuse(t *testing.T) {
	dir := t.TempDir()
	must(t, os.Chmod(dir, 0o755))
	refused(t, "文件夹别人能进", open(Options{Platform: "linux", Dir: dir}).Save([]byte(secret)))
	if rows, _ := os.ReadDir(dir); len(rows) != 0 {
		t.Errorf("拒绝以后不应留下文件：%v", rows)
	}
}

// TestVaultTool 有钥匙串时用钥匙串，令牌只走标准输入，不出现在进程参数里，也不落文件。
func TestVaultTool(t *testing.T) {
	for _, platform := range []string{"darwin", "linux"} {
		tool, dir := testkit.FakeTool(t, platform), filepath.Join(t.TempDir(), "oshrm")
		s := open(Options{Platform: platform, Dir: dir, Tool: tool})
		roundTrip(t, s)
		args, input := testkit.Beside(tool, "args"), testkit.Beside(tool, "stdin")
		// 编码后的内容同样不能出现在参数里。
		if strings.Contains(args, "FAKE") || strings.Contains(args, encode([]byte(secret))) {
			t.Errorf("%s 的进程参数里有令牌：%s", platform, args)
		}
		if !strings.Contains(input, encode([]byte(secret))) {
			t.Errorf("%s 没有经标准输入传递：%s", platform, input)
		}
		if _, err := os.Stat(dir); !os.IsNotExist(err) {
			t.Errorf("%s 有钥匙串时不应写文件", platform)
		}
	}
}

// TestVaultToolBroken 钥匙串拒绝或没存上时要报错，不能改存文件，报错里没有令牌。
func TestVaultToolBroken(t *testing.T) {
	cases := map[string]string{
		"拒绝":   "#!/bin/sh\ncat >&2\nexit 51\n",
		"没有存上": "#!/bin/sh\n[ \"$1\" = -i ] && exit 0\nexit 44\n",
		"存的不对": "#!/bin/sh\n[ \"$1\" = -i ] && exit 0\necho b3RoZXI\n",
	}
	for name, body := range cases {
		dir := filepath.Join(t.TempDir(), "oshrm")
		s := open(Options{Platform: "darwin", Dir: dir, Tool: testkit.Script(t, body)})
		refused(t, name, s.Save([]byte(secret)))
		if _, err := os.Stat(dir); !os.IsNotExist(err) {
			t.Errorf("%s：不应改存文件", name)
		}
	}
	// 读的时候被拒绝，也不能当成没有登录。
	s := open(Options{Platform: "darwin", Dir: t.TempDir(), Tool: testkit.Script(t, cases["拒绝"])})
	_, err := s.Load()
	refused(t, "读取", err)
}

// TestVaultLeftover 以前存在文件里的登录信息，换成钥匙串以后要清掉，退出时两边都清。
func TestVaultLeftover(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "oshrm")
	file := filepath.Join(dir, fileName)
	for _, act := range []func(Store) error{Store.Clear, func(s Store) error { return s.Save([]byte(secret)) }} {
		must(t, open(Options{Platform: "linux", Dir: dir}).Save([]byte(secret)))
		// 先确认旧文件真的在，否则下面的检查没有意义。
		if _, err := os.Stat(file); err != nil {
			t.Fatal("旧文件没有写出来")
		}
		s := open(Options{Platform: "darwin", Dir: dir, Tool: testkit.FakeTool(t, "darwin")})
		must(t, act(s))
		if _, err := os.Stat(file); !os.IsNotExist(err) {
			t.Error("旧文件还在")
		}
	}
}

// TestVaultSize 内容过大时拒绝，避免工具截断后存下一半。
func TestVaultSize(t *testing.T) {
	s := open(Options{Platform: "darwin", Dir: t.TempDir(), Tool: testkit.FakeTool(t, "darwin")})
	refused(t, "内容过大", s.Save([]byte(strings.Repeat("x", 3000))))
}

// TestVaultDir 配置目录按系统习惯选，没有家目录时报错，不能写到当前目录。
func TestVaultDir(t *testing.T) {
	cases := []struct {
		xdg, home, want string // 两个环境变量和应得的目录
	}{
		{"", "/home/a", "/home/a/.config/oshrm"},
		{"/cfg", "/home/a", "/cfg/oshrm"},
		{"cfg", "/home/a", "/home/a/.config/oshrm"},
		{"", "", ""},
		{"", "home", ""},
	}
	// 应得的目录为空，表示应当报错。
	for _, c := range cases {
		env := map[string]string{"XDG_CONFIG_HOME": c.xdg, "HOME": c.home}
		got, err := Dir(func(k string) string { return env[k] })
		if got != c.want || (err != nil) != (c.want == "") {
			t.Errorf("%+v 得到 %q %v", c, got, err)
		}
	}
}

// TestVaultSystemTool 只认系统自带位置的工具，Linux 没有桌面会话时不用钥匙串。
func TestVaultSystemTool(t *testing.T) {
	bus := func(string) string { return "unix:path=/x" }
	none := func(string) string { return "" }
	if systemTool("darwin", none) != "/usr/bin/security" || systemTool("linux", bus) != "/usr/bin/secret-tool" {
		t.Error("工具位置不对")
	}
	if systemTool("linux", none) != "" || systemTool("plan9", bus) != "" {
		t.Error("没有钥匙串的环境应当返回空")
	}
}
