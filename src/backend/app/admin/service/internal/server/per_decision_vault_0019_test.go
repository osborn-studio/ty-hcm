// 同一份库外合成登记通过正式 HTTP 装配交给处置流程，按已落库命令核实密文。
package server_test

import (
	"bytes"
	"crypto/rand"
	"testing"

	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpersecret"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/server"
	"go-wind-admin/pkg/entgo/viewer"
)

// decisionKeys19 只保留隔离库连接和已装配的企业簿。
type decisionKeys19 struct {
	db   *ent.Client         // 测试原单所在库。
	keys *data.PersonnelKeys // 与正式服务共用。
}

// decisionHTTP19 保留独立人员会话，移除审批核看替身，使用临时私有文件。
func decisionHTTP19(t *testing.T, f *fixture, rows []keyRow19) decisionKeys19 {
	t.Helper()
	t.Setenv("PLAT_PER_KEYS_FILE", vaultFile19(t, rows))
	keys := data.InstalledPersonnelKeys()
	f.platform.ApprovalViews = nil
	f.http = server.NewPersonnelHTTP(f.platform, f.db.Client, keys)
	return decisionKeys19{f.db.Client, keys}
}

// check 绑定每次命令、用途和第三版密钥，不能借用同一企业的负责人说明密钥。
func (v decisionKeys19) check(t *testing.T, cmd int64, q object) int64 {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	row := v.db.HcmPerSecret.Query().Where(hcmpersecret.CommandID(cmd)).OnlyX(ctx)
	if row.TenantID != 1 || row.Item != "DECISION_REASON" || row.KeyVersion != 3 || row.Cipher == nil {
		t.Fatal("处置说明未按企业和用途采用实际写入版")
	}
	// 只按实际凭据回读，错误信息不带说明和密文。
	ref := per.SecretRef{Tenant: row.TenantID, UID: row.UID, Version: row.KeyVersion, Item: row.Item}
	raw, err := v.keys.Reader(1, row.Item, row.KeyVersion).Open(ref, *row.Cipher)
	ensure(t, err)
	defer clear(raw)
	if !bytes.Equal(raw, []byte(q["reason"].(string))) || bytes.Contains(*row.Cipher, raw) {
		t.Fatal("密封处置说明与本次签署不一致")
	}
	return row.ID
}

// takeoverRows19 接手预览按同一企业匹配键核对姓名和证件，处置密钥只在正例提供。
func takeoverRows19(decision bool) []keyRow19 {
	rows := vaultRows19()
	if !decision {
		clear(rows[2:])
		rows = rows[:2]
	}
	// 每种资料独立密封，沿用当前企业的匹配键。
	for _, item := range []string{"NAME", "ID"} {
		k := per.EnvelopeKeys{Tenant: 1, Version: 1, MatchKey: rows[0].MatchKey}
		rand.Read(k.SealKey[:])
		k.SealCheck, k.MatchCheck = k.Checks()
		rows = append(rows, keyRow19{item, k})
	}
	return rows
}

// TestPER0019DecisionTakeover 核实接手升代、同号回读与密封说明都只发生一次。
func TestPER0019DecisionTakeover(t *testing.T) {
	a := unsealedTakeover0016(t, takeoverItems)
	a.revokeEntry0016(t)
	rows := takeoverRows19(true)
	defer clear(rows)
	v := decisionHTTP19(t, a.officer, rows)
	approvalConfirm(t, a.officer, a.in)
	a.checkTakeover(t)
	h := v.db.HcmPerInvolvement.Query().OnlyX(viewer.NewSystemViewerContext(t.Context()))
	if h.ReasonRef == nil || *h.ReasonRef != v.check(t, h.CommandID, a.in) {
		t.Fatal("接手人记录缺少本次命令的说明")
	}
}

// TestPER0019DecisionMissing 正式登记只有其他用途时，外层旧入口也不能替代处置密钥。
func TestPER0019DecisionMissing(t *testing.T) {
	a := unsealedTakeover0016(t, takeoverItems)
	a.revokeEntry0016(t)
	rows := takeoverRows19(false)
	defer clear(rows)
	decisionHTTP19(t, a.officer, rows)
	reasonVault0016(t, a.officer)
	a.rejectUnsealed0016(t, a.officer, a.in, 0)
}

// TestPER0019DecisionBlocked 受阻只记锁期证据，随后独立签署的异常终止才有处置说明。
func TestPER0019DecisionBlocked(t *testing.T) {
	a := move0017Vault(t, false)
	rows := vaultRows19()
	defer clear(rows)
	v := decisionHTTP19(t, a.officer, rows)
	a.lock(t)
	trace := watch74(t, a.officer, "change")
	blocked := trace.confirm(t, entryAction(a.ready, "BLOCK"))
	a.blocked(t, blocked)
	ctx := viewer.NewSystemViewerContext(t.Context())
	if v.db.HcmPerSecret.Query().Where(hcmpersecret.Item("DECISION_REASON")).ExistX(ctx) {
		t.Fatal("受阻时额外写入了处置说明")
	}
	// 用同一服务继续终止，核实关闭依据和原单占用。
	q := endRequest(blocked)
	trace.confirm(t, q)
	a.closed(t)
	d := v.db.HcmPerDecision.Query().OnlyX(ctx)
	if d.ReasonRef == nil || *d.ReasonRef != v.check(t, d.CommandID, q) {
		t.Fatal("异常终止未指向本命令的处置说明")
	}
}

// TestPER0019DecisionCancel 同一服务两个独立会话先后签署，复核说明不能覆盖首签。
func TestPER0019DecisionCancel(t *testing.T) {
	a := move0017Vault(t, false)
	rows := vaultRows19()
	defer clear(rows)
	v := decisionHTTP19(t, a.checker, rows)
	a.officer.http = a.checker.http
	q := cancel0017(a.ready, "CANCEL")
	waiting := approvalConfirm(t, a.checker, q)
	second := cancel0017(waiting, "CONFIRM_CANCEL")
	second["reason"] = "核实本次异动取消"
	approvalConfirm(t, a.officer, second)
	a.closed(t)
	// 复核命令和首签决定分别保留说明。
	d := v.db.HcmPerDecision.Query().OnlyX(viewer.NewSystemViewerContext(t.Context()))
	if d.ReasonRef == nil || *d.ReasonRef != v.check(t, d.CommandID, q) || d.CheckCommandID == nil || v.check(t, *d.CheckCommandID, second) == *d.ReasonRef {
		t.Fatal("两次签署的说明没有按命令分别保存")
	}
}

// TestPER0019DecisionOlder 首签提交第三版后，只有旧版的进程不能完成第二次签署。
func TestPER0019DecisionOlder(t *testing.T) {
	a := move0017Vault(t, false)
	rows := vaultRows19()
	defer clear(rows)
	decisionHTTP19(t, a.checker, rows)
	waiting := approvalConfirm(t, a.checker, cancel0017(a.ready, "CANCEL"))
	// 相同企业和匹配键，旧版凭据自身仍须有效。
	rows[2].Version = 1
	rand.Read(rows[2].SealKey[:])
	rows[2].SealCheck, rows[2].MatchCheck = rows[2].Checks()
	old := decisionHTTP19(t, a.officer, rows)
	if old.keys.Reader(1, "DECISION_REASON", 0).Version() != 1 {
		t.Fatal("旧版登记未通过文件校验")
	}
	a.rejectUnsealed0016(t, a.officer, cancel0017(waiting, "CONFIRM_CANCEL"), a.row.ID)
}
