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
	report, err := InitializePersonnelKeyChecks(path, 7)
	if err != nil || report.Initialized != len(rows) || report.Unchanged != 0 {
		t.Fatalf("初始化计数错误：%+v %v", report, err)
	}
	// 初始化后的文件必须能被正式密钥簿装载。
	loaded, err := LoadPersonnelKeys(path)
	if err != nil {
		t.Fatal(err)
	}
	assertInitRowsUsable(t, rows, loaded)
	after, err := os.ReadFile(path)
	if err != nil || bytes.Equal(after, before) {
		t.Fatal("初始化未写入校验值")
	}
	if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0600 {
		t.Fatal("初始化后权限改变")
	}
	assertInitIdempotent(t, path, rows)
}

// assertInitRowsUsable 核对每个用途版本均按原密钥可用。
func assertInitRowsUsable(t *testing.T, rows []initKeyRow, loaded *PersonnelKeys) {
	t.Helper()
	for _, row := range rows {
		key := &row.EnvelopeKeys
		seal, match := key.Checks()
		env, err := envelope.NewEnvelope(envelope.EnvelopeKeys{Tenant: key.Tenant, Version: key.Version,
			SealKey: key.SealKey, MatchKey: key.MatchKey, SealCheck: seal, MatchCheck: match})
		// 原始密钥未被替换且新注册簿按同版本可读。
		if err != nil || env == nil || loaded.Reader(key.Tenant, row.Item, key.Version) == nil {
			t.Fatal("初始化后的密钥登记不可用")
		}
	}
}

// assertInitIdempotent 重复初始化只返回未变更计数且不再写文件。
func assertInitIdempotent(t *testing.T, path string, rows []initKeyRow) {
	t.Helper()
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	second, err := InitializePersonnelKeyChecks(path, 7)
	if err != nil || second.Initialized != 0 || second.Unchanged != len(rows) {
		t.Fatalf("重复初始化不幂等：%+v %v", second, err)
	}
	after, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatal("重复初始化改写文件")
	}
}

// TestPERConfigKeyCheckReject 非零但错配的校验值、重复密钥或宽权限文件都必须拒绝且不改文件。
func TestPERConfigKeyCheckReject(t *testing.T) {
	rows := initKeyRows()
	rows[0].SealCheck[0] = 1
	path, before := writeInitKeyFile(t, rows)
	if report, err := InitializePersonnelKeyChecks(path, 7); err == nil || report.Initialized != 0 {
		t.Fatal("接受了错误校验值")
	}
	if after, err := os.ReadFile(path); err != nil || !bytes.Equal(after, before) {
		t.Fatal("拒绝时改写了密钥文件")
	}
	// 重复密钥、共享权限和缺失文件都不能进入初始化。
	assertRejectKeyVariants(t)
}

// assertRejectKeyVariants 分别核对重复、宽权限和缺失文件。
func assertRejectKeyVariants(t *testing.T) {
	t.Helper()
	rows := initKeyRows()
	rows[1].SealKey = rows[0].SealKey
	// 两个用途共用同一把密封密钥必须拒绝。
	if path, _ := writeInitKeyFile(t, rows); rejectInitKeyFile(t, path) {
		t.Fatal("接受了重复密钥")
	}
	rows = initKeyRows()
	path, _ := writeInitKeyFile(t, rows)
	// 文件权限过宽时禁止原地写入。
	if err := os.Chmod(path, 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := InitializePersonnelKeyChecks(path, 7); err == nil {
		t.Fatal("接受共享权限的密钥文件")
	}
	// 不存在的文件不得当作可初始化。
	if _, err := InitializePersonnelKeyChecks(filepath.Join(t.TempDir(), "missing.json"), 7); err == nil {
		t.Fatal("缺失文件仍成功")
	}
}

// rejectInitKeyFile 确认非法文件在初始化时被拒绝。
func rejectInitKeyFile(t *testing.T, path string) bool {
	t.Helper()
	_, err := InitializePersonnelKeyChecks(path, 7)
	return err == nil
}

// TestPERConfigKeyCheckTenant 两企业共用合成登记，未选企业的空值和本企已有值均须保留。
func TestPERConfigKeyCheckTenant(t *testing.T) {
	rows, other := initKeyRows(), initKeyRows()
	for i := range other {
		other[i].Tenant = 8
	}
	rows[0].SealCheck, rows[0].MatchCheck = rows[0].Checks()
	path, _ := writeInitKeyFile(t, append(rows, other...))
	report, err := InitializePersonnelKeyChecks(path, 7)
	if err != nil || report.Initialized != 1 || report.Unchanged != 1 {
		t.Fatal("计数必须限于本企业", err)
	}
	assertTenantKeys(t, path, rows[0], other)
	// 另一企业单独选账时仍须自行补齐两条记录。
	report, err = InitializePersonnelKeyChecks(path, 8)
	if err != nil || report.Initialized != 2 || report.Unchanged != 0 {
		t.Fatal("第二企业未独立补齐", err)
	}
}

// assertTenantKeys 直接比对合成登记，不向测试输出密钥。
func assertTenantKeys(t *testing.T, path string, first initKeyRow, other []initKeyRow) {
	t.Helper()
	// 直接比对合成登记，不向测试输出密钥。
	got, err := readKeyRows(path)
	if err != nil || len(got) != 4 || got[0].EnvelopeKeys != first.EnvelopeKeys {
		t.Fatal("已有登记被更改")
	}
	for i, row := range other {
		if got[i+2].EnvelopeKeys != row.EnvelopeKeys {
			t.Fatal("触及其他企业登记")
		}
	}
}
