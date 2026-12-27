// 配置命令只从受控文件读取业务内容，不接受命令行中的口令或载荷。
package main

import (
 "context"
 "bytes"
 "os"
 "path/filepath"
 "strings"
 "testing"
)

// TestPERConfigOptions 保留原命令并拒绝把业务内容或口令放进参数。
func TestPERConfigOptions(t *testing.T) {
 for _, args := range [][]string{{"personnel-config"}, {"personnel-config", "password"}, {"personnel-config", "{}"}} {
  _, err := options(args)
  // 只有无附加参数的配置命令可进入文件读取阶段。
  if (err == nil) != (len(args) == 1) { t.Fatalf("参数数量 %d 的判定错误", len(args)) }
 }
}

// TestPERConfigFile 读取原始 JSON 对象，拒绝未知字段、尾随内容及过量输入。
func TestPERConfigFile(t *testing.T) {
 good := `{"operation":"submit","username":"operator","bookId":"12","requestKey":"r1","draft":{"kind":"TEMPLATE","key":"entry","revision":"1","from":"2028-01-01","proof":"basis","spec":{"schemaVersion":1}}}`
 cases := []string{good, good+`{}`, strings.Replace(good, `"username"`, `"password"`, 1), strings.Repeat(" ", 65537)}
 for i, body := range cases {
  path := filepath.Join(t.TempDir(), "input.json")
  if err := os.WriteFile(path, []byte(body), 0600); err != nil { t.Fatal(err) }
  in, err := readPersonnelConfig(path)
  // 不允许解码失败时返回部分已解析业务值。
  if i == 0 { if err != nil || in.Username != "operator" || in.BookID != 12 { t.Fatal("合法文件未读取", err) }; continue }
  if err == nil { t.Fatalf("非法文件 %d 被接受", i) }
 }
}

// TestPERConfigEntryGuard 入口拒绝缺少身份和业务动作的文件，不触碰数据库。
func TestPERConfigEntryGuard(t *testing.T) {
 var out bytes.Buffer
 in := personnelConfigInput{Operation: "submit"}
 if err := executePersonnelConfig(context.Background(), nil, in, &out); err == nil || out.Len() != 0 {
  t.Fatal("无身份仍执行配置命令")
 }
}

// TestPERConfigFilePermissions 宽权限文件不能被当作受控配置文件。
func TestPERConfigFilePermissions(t *testing.T) {
 path := filepath.Join(t.TempDir(), "input.json")
 if err := os.WriteFile(path, []byte(`{}`), 0644); err != nil { t.Fatal(err) }
 if _, err := readPersonnelConfig(path); err == nil { t.Fatal("接受了其他用户可读的文件") }
}
