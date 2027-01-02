// Package testkit 只给测试用：假的钥匙串工具、内存里的登录信息和模拟后端。正式程序不引用它。
package testkit

import (
	"os"
	"path/filepath"
	"testing"
)

// fakeMac 模仿 macOS 的 security：记下参数和标准输入，内容存在自己旁边的文件里。
const fakeMac = `#!/bin/sh
d=$(dirname "$0")
printf '%s\n' "$*" >> "$d/args"
case "$1" in
-i) IFS= read -r line; printf '%s\n' "$line" >> "$d/stdin"; v=${line##*-w \"}; printf '%s' "${v%\"}" > "$d/value" ;;
find-generic-password) [ -f "$d/value" ] || exit 44; cat "$d/value"; echo ;;
delete-generic-password) [ -f "$d/value" ] || exit 44; rm "$d/value" ;;
esac
`

// fakeLinux 模仿 Linux 的 secret-tool，没有找到时返回 1 且不说话。
const fakeLinux = `#!/bin/sh
d=$(dirname "$0")
printf '%s\n' "$*" >> "$d/args"
case "$1" in
store) cat > "$d/value"; cat "$d/value" >> "$d/stdin" ;;
lookup) [ -f "$d/value" ] || exit 1; cat "$d/value" ;;
clear) rm -f "$d/value" ;;
esac
`

// FakeTool 在临时目录里放一个假的钥匙串工具，返回它的路径。
func FakeTool(t testing.TB, platform string) string {
	t.Helper()
	script := map[string]string{"darwin": fakeMac, "linux": fakeLinux}[platform]
	return Script(t, script)
}

// Script 把一段脚本写成可以运行的临时文件。
func Script(t testing.TB, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "tool")
	if err := os.WriteFile(path, []byte(body), 0o700); err != nil {
		t.Fatal(err)
	}
	return path
}

// Beside 读出假工具旁边的记录，没有记录时返回空。
func Beside(tool, name string) string {
	raw, err := os.ReadFile(filepath.Join(filepath.Dir(tool), name))
	// 没有这份记录说明对应的动作没有发生。
	if err != nil {
		return ""
	}
	return string(raw)
}
