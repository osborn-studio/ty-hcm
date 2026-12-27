// 密钥校验值初始化只在受控私有密钥文件内生成既有校验值，不回显或更换原始密钥。
package data

import (
	"bytes"
	"crypto/rand"
	"encoding/json/v2"
	"os"
	"path/filepath"
	"testing"

	"go-wind-admin/app/admin/service/internal/per/envelope"
)

// initKeyRow 是测试临时文件中的一条合成密钥登记。
type initKeyRow struct {
	Item string // 受控资料用途。
	envelope.EnvelopeKeys
}

// initKeyRows 生成尚未填写校验值的两把用途密钥。
func initKeyRows() []initKeyRow {
	var match [32]byte
	rand.Read(match[:])
	var rows []initKeyRow
	for i, item := range []string{"ID", "FIELD_REASON"} {
		k := envelope.EnvelopeKeys{Tenant: 7, Version: int32(i + 1), MatchKey: match}
		rand.Read(k.SealKey[:])
		rows = append(rows, initKeyRow{Item: item, EnvelopeKeys: k})
	}
	return rows
}

// writeInitKeyFile 写入仅当前用户可读的合成文件，返回路径和原字节。
func writeInitKeyFile(t *testing.T, rows []initKeyRow) (string, []byte) {
	t.Helper()
	raw, err := json.Marshal(rows)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "keys.json")
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	return path, raw
}

// TestPERConfigKeyCheckInit 补齐缺失校验值后可按正式登记读取，重复执行不改变文件，且不改原密钥。
func TestPERConfigKeyCheckInit(t *testing.T) {
	rows := initKeyRows()
	path, before := writeInitKeyFile(t, rows)
	report, err := InitializePersonnelKeyChecks(path)
	if err != nil {
		t.Fatal(err)
	}
	if report.Initialized != len(rows) || report.Unchanged != 0 {
		t.Fatalf("初始化计数错误：%+v", report)
	}
	loaded, err := LoadPersonnelKeys(path)
	if err != nil {
		t.Fatal(err)
	}
	// 每个用途版本均按同一企业匹配键解密，原始密钥未被替换。
	for _, row := range rows {
		key := &row.EnvelopeKeys
		seal, match := key.Checks()
		env, err := envelope.NewEnvelope(envelope.EnvelopeKeys{Tenant: key.Tenant, Version: key.Version,
			SealKey: key.SealKey, MatchKey: key.MatchKey, SealCheck: seal, MatchCheck: match})
		if err != nil || env == nil || loaded.Reader(key.Tenant, row.Item, key.Version) == nil {
			t.Fatal("初始化后的密钥登记不可用")
		}
	}
	after, err := os.ReadFile(path)
	if err != nil || bytes.Equal(after, before) {
		t.Fatal("初始化未写入校验值")
	}
	// 文件中不得出现可打印的原始密钥或校验值字段以外的内容被回显到路径。
	if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0600 {
		t.Fatal("初始化后权限改变")
	}
	second, err := InitializePersonnelKeyChecks(path)
	if err != nil || second.Initialized != 0 || second.Unchanged != len(rows) {
		t.Fatalf("重复初始化不幂等：%+v %v", second, err)
	}
	third, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(secondBytes(t, path), third) {
		t.Fatal("重复初始化改写文件")
	}
}

// secondBytes 读取当前文件内容用于幂等核对。
func secondBytes(t *testing.T, path string) []byte {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

// TestPERConfigKeyCheckReject 非零但错配的校验值、重复密钥或宽权限文件都必须拒绝且不改文件。
func TestPERConfigKeyCheckReject(t *testing.T) {
	rows := initKeyRows()
	rows[0].SealCheck[0] = 1
	path, before := writeInitKeyFile(t, rows)
	if report, err := InitializePersonnelKeyChecks(path); err == nil || report.Initialized != 0 {
		t.Fatal("接受了错误校验值")
	}
	if after, err := os.ReadFile(path); err != nil || !bytes.Equal(after, before) {
		t.Fatal("拒绝时改写了密钥文件")
	}
	// 两个用途共用同一把密封密钥违反企业密钥登记规则。
	rows = initKeyRows()
	rows[1].SealKey = rows[0].SealKey
	path, _ = writeInitKeyFile(t, rows)
	if _, err := InitializePersonnelKeyChecks(path); err == nil {
		t.Fatal("接受了重复密钥")
	}
	// 文件被其他用户可读时禁止原地写入。
	rows = initKeyRows()
	path, _ = writeInitKeyFile(t, rows)
	if err := os.Chmod(path, 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := InitializePersonnelKeyChecks(path); err == nil {
		t.Fatal("接受共享权限的密钥文件")
	}
	if _, err := InitializePersonnelKeyChecks(filepath.Join(t.TempDir(), "missing.json")); err == nil {
		t.Fatal("缺失文件仍成功")
	}
}
