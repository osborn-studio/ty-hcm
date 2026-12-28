// 配置命令文件只接受严格 JSON 和私有文件，拒绝口令、口令散列及动作混杂。
package perconfig

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// configFile 在临时目录写入受控配置文件。
func configFile(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "input.json")
	if err := os.WriteFile(path, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

// TestPERConfigFileStrict 读取原始 JSON 对象，拒绝未知字段、尾随内容及过量输入。
func TestPERConfigFileStrict(t *testing.T) {
	good := `{"operation":"submit","username":"operator","bookId":"12","requestKey":"r1","draft":{"kind":"TEMPLATE","key":"entry","revision":"1","from":"2028-01-01","proof":"basis","spec":{"schemaVersion":1}}}`
	// 合法文件可读取完整业务字段。
	in, err := readPersonnelConfig(configFile(t, good))
	if err != nil || in.Username != "operator" || in.BookID != 12 {
		t.Fatal("合法文件未读取", err)
	}
	cases := []string{good + `{}`, strings.Replace(good, `"username"`, `"password"`, 1), strings.Repeat(" ", 65537)}
	for i, body := range cases {
		// 未知字段、尾随值和超大输入都整份拒绝。
		if _, err := readPersonnelConfig(configFile(t, body)); err == nil {
			t.Fatalf("非法文件 %d 被接受", i)
		}
	}
}

// TestPERConfigFilePermissions 宽权限、目录及缺失文件不能被当作受控配置文件。
func TestPERConfigFilePermissions(t *testing.T) {
	path := configFile(t, `{}`)
	if err := os.Chmod(path, 0644); err != nil {
		t.Fatal(err)
	}
	// 共享权限、目录和空路径均拒绝读取。
	if _, err := readPersonnelConfig(path); err == nil {
		t.Fatal("接受了其他用户可读的文件")
	}
	if _, err := readPersonnelConfig(t.TempDir()); err == nil {
		t.Fatal("接受了目录")
	}
	if _, err := readPersonnelConfig(""); err == nil {
		t.Fatal("接受了空路径")
	}
}

// cfgBadOperationFiles 返回夹带其他动作载荷或字段残缺的文件。
func cfgBadOperationFiles(decision string) []string {
	bad := []string{
		`{"operation":"submit","username":"operator","bookId":"1","draft":{"kind":"TEMPLATE","key":"entry","revision":"1","from":"2028-01-01","proof":"b","spec":{}}}`,
		`{"operation":"confirm","username":"operator","bookId":"1","requestKey":"r",` + decision + `,"draft":{}}`,
		`{"operation":"confirm","username":"operator","bookId":"1","requestKey":"r","decision":{"policyId":"9","kind":"TEMPLATE","key":"entry"}}`,
		`{"operation":"void","username":"operator","bookId":"1","requestKey":"r",` + decision + `}`,
		`{"operation":"view","username":"operator","bookId":"1"}`,
		`{"operation":"check","username":"operator","bookId":"1","requestKey":"r"}`,
		`{"operation":"init-key","username":"operator","bookId":"1","requestKey":"r"}`,
		`{"operation":"unknown","username":"operator","bookId":"1"}`,
		`{"operation":"submit","bookId":"1"}`,
	}
	return bad
}

// TestPERConfigFileBadOperations 每一动作拒绝夹带其他动作载荷或残缺字段。
func TestPERConfigFileBadOperations(t *testing.T) {
	decision := `"decision":{"policyId":"9","kind":"TEMPLATE","key":"entry","revision":"1","version":"1","digest":"abc"}`
	for i, body := range cfgBadOperationFiles(decision) {
		// 任何形状不符的动作文件都不得进入命令执行。
		if _, err := readPersonnelConfig(configFile(t, body)); err == nil {
			t.Fatalf("非法动作文件 %d 被接受", i)
		}
	}
}

// TestPERConfigFileGoodOperations 确认、作废、拒绝、查看、检查与静态命令的合法形状。
func TestPERConfigFileGoodOperations(t *testing.T) {
	decision := `"decision":{"policyId":"9","kind":"TEMPLATE","key":"entry","revision":"1","version":"1","digest":"abc"}`
	valid := []string{
		`{"operation":"confirm","username":"operator","bookId":"1","requestKey":"r",` + decision + `}`,
		`{"operation":"void","username":"operator","bookId":"1","requestKey":"r","decision":{"policyId":"9","kind":"TEMPLATE","key":"entry","revision":"2","version":"1","digest":"abc","previous":"8","void":true}}`,
		`{"operation":"decline","username":"operator","bookId":"1","requestKey":"r","decision":{"policyId":"9","kind":"TEMPLATE","key":"entry","revision":"2","version":"1","digest":"abc","decline":true}}`,
		`{"operation":"view","username":"operator","bookId":"1","target":{"policyId":"9"}}`,
		`{"operation":"check","username":"operator","bookId":"1"}`,
		`{"operation":"init-key","username":"operator","bookId":"1"}`,
		`{"operation":"catalog-check","username":"operator","bookId":"1"}`,
	}
	for i, body := range valid {
		// 每个合法形状都应完成解码和动作字段校验。
		if _, err := readPersonnelConfig(configFile(t, body)); err != nil {
			t.Fatalf("合法动作文件 %d 被拒绝：%v", i, err)
		}
	}
}

// cfgPasswordStdin 用给定字节替换标准输入返回读到的口令和错误。
func cfgPasswordStdin(t *testing.T, body string) ([]byte, error) {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	// 口令写入后关闭写端，标准输入只读一次。
	if _, err = w.WriteString(body); err != nil {
		t.Fatal(err)
	}
	_ = w.Close()
	old := os.Stdin
	os.Stdin = r
	defer func() {
		os.Stdin = old
		_ = r.Close()
	}()
	return stdinPassword()
}

// TestPERConfigPasswordStdin 只接收管道或私有普通文件中的一行口令，拒绝空值和超长。
func TestPERConfigPasswordStdin(t *testing.T) {
	got, err := cfgPasswordStdin(t, strings.Repeat("a", 72)+"\n")
	if err != nil || len(got) != 72 {
		t.Fatalf("未读取最大长度口令：%v", err)
	}
	// 空口令和超长内容不得进入登录。
	for _, body := range []string{"\n", strings.Repeat("a", 73) + "\n"} {
		if _, err := cfgPasswordStdin(t, body); err == nil {
			t.Fatal("接受了无效口令")
		}
	}
	assertPasswordFile(t)
	assertPasswordDevice(t)
}

// assertPasswordFile 验证私有普通文件可作为脚本输入。
func assertPasswordFile(t *testing.T) {
	t.Helper()
	got, err := passwordFromFile(t, 0600)
	if err != nil || !bytes.Equal(got, []byte("secret")) {
		t.Fatalf("私有文件口令读取失败：%v", err)
	}
}

// passwordFromFile 模拟脚本将合成的普通文件重定向至标准输入。
func passwordFromFile(t *testing.T, mode os.FileMode) ([]byte, error) {
	t.Helper()
	path := configFile(t, "secret\n")
	if err := os.Chmod(path, mode); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	old := os.Stdin
	os.Stdin = f
	defer func() { os.Stdin = old; _ = f.Close() }()
	return stdinPassword()
}

// TestPERConfigPasswordFilePrivacy 仅允许本人可读的普通文件，组和其他人均不得获得权限。
func TestPERConfigPasswordFilePrivacy(t *testing.T) {
	for _, mode := range []os.FileMode{0644, 0640, 0604, 0620} {
		got, err := passwordFromFile(t, mode)
		if err != ErrInvalid || got != nil {
			t.Errorf("应拒绝权限 %04o 的口令文件", mode)
		}
	}
	// 只读私有文件仍可作为脚本输入。
	got, err := passwordFromFile(t, 0400)
	if err != nil || !bytes.Equal(got, []byte("secret")) {
		t.Fatal("只读私有文件读取失败")
	}
}

// assertPasswordDevice 验证终端字符设备不能被当作无回显输入。
func assertPasswordDevice(t *testing.T) {
	t.Helper()
	devnull, err := os.Open(os.DevNull)
	if err != nil {
		t.Fatal(err)
	}
	old := os.Stdin
	os.Stdin = devnull
	_, err = stdinPassword()
	os.Stdin = old
	_ = devnull.Close()
	if err == nil {
		t.Fatal("接受了字符设备口令")
	}
}

// TestPERConfigDecisionFlags 文件动作、作废标记和拒绝标记必须完全一致。
func TestPERConfigDecisionFlags(t *testing.T) {
	const head = `{"username":"operator","bookId":"1","requestKey":"r","operation":"`
	const body = `","decision":{"policyId":"9","kind":"TEMPLATE","key":"entry","revision":"2","version":"1","digest":"abc"`
	for _, tc := range []struct{ op, extra string }{
		{"confirm", `,"decline":true`}, {"confirm", `,"void":true,"previous":"8"`}, {"void", `,"previous":"8"`},
		{"void", `,"void":true,"previous":"8","decline":true`}, {"decline", ""}, {"decline", `,"decline":true,"previous":"8"`},
	} {
		if _, err := readPersonnelConfig(configFile(t, head+tc.op+body+tc.extra+"}}")); err != ErrInvalid {
			t.Errorf("%s 动作与标记不一致仍被接受", tc.op)
		}
	}
	// 跨日换版仍允许明确的前版原号。
	if _, err := readPersonnelConfig(configFile(t, head+"confirm"+body+`,"previous":"8"}}`)); err != nil {
		t.Fatal(err)
	}
}
