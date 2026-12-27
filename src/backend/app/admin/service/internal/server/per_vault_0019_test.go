// 只在每次测试临时目录登记随机密钥。读取失败和密封失败均不得保存说明。
package server_test

import (
	"bytes"
	"crypto/rand"
	"encoding/json/v2"
	"os"
	"path/filepath"
	"testing"

	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpersecret"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/server"
	"go-wind-admin/pkg/entgo/viewer"
)

// keyRow19 同一企业同一匹配键，各用途及版本独立密封。
type keyRow19 struct {
	Item             string // 隔离用途。
	per.EnvelopeKeys        // 独立校验值。
}

// vaultRows19 生成多个版本和两种不同用途。
func vaultRows19() []keyRow19 {
	var match [32]byte
	rand.Read(match[:])
	var rows []keyRow19
	for i, item := range []string{"FIELD_REASON", "FIELD_REASON", "DECISION_REASON"} {
		k := per.EnvelopeKeys{Tenant: 1, Version: int32(i + 1), MatchKey: match}
		rand.Read(k.SealKey[:])
		k.SealCheck, k.MatchCheck = k.Checks()
		rows = append(rows, keyRow19{item, k})
	}
	return rows
}

// vaultFile19 不复用环境中已有路径。
func vaultFile19(t *testing.T, rows []keyRow19) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "synthetic.json")
	b, err := json.Marshal(rows)
	ensure(t, err)
	defer clear(b)
	ensure(t, os.WriteFile(path, b, 0600))
	return path
}

// TestPER0019VaultFile 同一装配按实际企业、用途和版号取用。
func TestPER0019VaultFile(t *testing.T) {
	rows := vaultRows19()
	defer clear(rows)
	v, err := data.LoadPersonnelKeys(vaultFile19(t, rows))
	ensure(t, err)
	if v.Reader(1, "FIELD_REASON", 0).Version() != 2 || v.Reader(1, "FIELD_REASON", 1).Version() != 1 || v.Reader(1, "DECISION_REASON", 0).Version() != 3 {
		t.Fatal("写入版、历史版或独立用途装配错误")
	}
	if v.Reader(2, "FIELD_REASON", 0) != nil || v.Reader(1, "ASSET", 0) != nil || v.Reader(1, "FIELD_REASON", 3) != nil {
		t.Fatal("未知企业、资料用途或版本借用了其他密钥")
	}
}

// TestPER0019VaultReject 禁止重新生成校验值、略过坏行、接受重复登记或共享文件。
func TestPER0019VaultReject(t *testing.T) {
	rows := vaultRows19()
	defer clear(rows)
	shared := vaultFile19(t, rows)
	ensure(t, os.Chmod(shared, 0644))
	link := filepath.Join(t.TempDir(), "link")
	ensure(t, os.Symlink(vaultFile19(t, rows), link))
	duplicate := vaultFile19(t, append(rows, rows[0]))
	rows[0].SealCheck[0] ^= 1
	// 一套登记的任何一条出错时都不接受部分装配。
	for _, path := range []string{"", t.TempDir(), shared, link, duplicate, vaultFile19(t, rows)} {
		if v, err := data.LoadPersonnelKeys(path); err == nil || v != nil {
			t.Fatal("无效密钥登记被接受")
		}
	}
}

// TestPER0013VaultInstalled 通过正式 HTTP 装配核对数据库中只有正确企业和版本的密文。
func TestPER0013VaultInstalled(t *testing.T) {
	l := newFieldLab13(t)
	rows := vaultRows19()
	defer clear(rows)
	t.Setenv("PLAT_PER_KEYS_FILE", vaultFile19(t, rows))
	v := data.InstalledPersonnelKeys()
	l.http = server.NewPersonnelHTTP(l.platform, l.db.Client, v)
	l.appoint13(t)
	// 正式写使用最高有效版，不能复用原测试的第一版。
	ctx := viewer.NewSystemViewerContext(t.Context())
	row := l.db.Client.HcmPerSecret.Query().Where(hcmpersecret.Item("FIELD_REASON")).OnlyX(ctx)
	if row.KeyVersion != 2 || row.Cipher == nil {
		t.Fatal("密封版本错误")
	}
	ref := per.SecretRef{Tenant: row.TenantID, UID: row.UID, Version: row.KeyVersion, Item: row.Item}
	raw, err := v.Reader(1, row.Item, 2).Open(ref, *row.Cipher)
	ensure(t, err)
	defer clear(raw)
	if !bytes.Equal(raw, []byte("合成整组指定")) || bytes.Contains(*row.Cipher, raw) {
		t.Fatal("密封内容有误")
	}
}

// TestPER0013VaultMissing 未登记的部署无法用原入口或任何请求头绕过密封。
func TestPER0013VaultMissing(t *testing.T) {
	l := newFieldLab13(t)
	t.Setenv("PLAT_PER_KEYS_FILE", "")
	l.http = server.NewPersonnelHTTP(l.platform, l.db.Client, data.InstalledPersonnelKeys())
	ctx := viewer.NewSystemViewerContext(t.Context())
	before := l.db.Client.HcmCommand.Query().CountX(ctx)
	q := object{"companyKey": "A", "memberIds": l.ids, "reason": "合成指定", "requestKey": rand.Text(), "updateMask": "memberIds"}
	l.call(t, fieldsPath13+"stewards/set", q, 503)
	if l.db.Client.HcmCommand.Query().CountX(ctx) != before || l.db.Client.HcmPerSecret.Query().ExistX(ctx) || l.db.Client.HcmPerStewardship.Query().ExistX(ctx) {
		t.Fatal("缺少密钥仍写入负责人或说明")
	}
}

// TestPER0019VaultOlder 0013 已使用更高版，旧装配即便能通过文件校验也不能新写。
func TestPER0019VaultOlder(t *testing.T) {
	l := newFieldLab13(t)
	rows := vaultRows19()
	defer clear(rows)
	current, err := data.LoadPersonnelKeys(vaultFile19(t, rows))
	ensure(t, err)
	l.http = server.NewPersonnelHTTP(l.platform, l.db.Client, current)
	l.appoint13(t)
	// 只向过期进程提供第一版凭据，在已经提交第二版后请求写入。
	old, err := data.LoadPersonnelKeys(vaultFile19(t, rows[:1]))
	ensure(t, err)
	ctx := viewer.NewSystemViewerContext(t.Context())
	tx, err := l.db.Client.Tx(ctx)
	ensure(t, err)
	defer func() { ensure(t, tx.Rollback()) }()
	if v, err := old.Writer(ctx, tx, 1, "FIELD_REASON"); err == nil || v != nil {
		t.Fatal("旧版装配绕过已提交的密钥版")
	}
}
