// 用实际人员办理产生的说明轮换，维护指令和密钥只来自本次隔离环境。
package server_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	e "go-wind-admin/app/admin/service/internal/data/ent/hcmexecution"
	u "go-wind-admin/app/admin/service/internal/data/ent/hcmperretention"
	s "go-wind-admin/app/admin/service/internal/data/ent/hcmpersecret"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/server"
	"go-wind-admin/pkg/entgo/viewer"
)

// reasonRotation19 持有已停旧写的双读登记及本次实际退役范围。
type reasonRotation19 struct {
	ctx  context.Context     // 独立后台身份。
	repo data.SecretRepo     // 与正式服务共享企业簿。
	keys *data.PersonnelKeys // 验证退钥和历史读取。
	item string              // 本轮用途。
}

// reasonKeys19 两个版本使用同一匹配键，各自密封键随机生成。
func reasonKeys19(t *testing.T, m *matchEnv, item string) (reasonRotation19, *data.PersonnelKeys) {
	t.Helper()
	rows := vaultRows19()
	defer clear(rows)
	rows = rows[:2]
	rows[0].Item, rows[1].Item = item, item
	first, err := data.LoadPersonnelKeys(vaultFile19(t, rows[:1]))
	ensure(t, err)
	both, err := data.LoadPersonnelKeys(vaultFile19(t, rows))
	ensure(t, err)
	// 先由首版办理，核原始状态后切换双读新写。
	repo := data.SecretRepo{DB: m.db.Client, Keys: both.Tenant(1)}
	return reasonRotation19{viewer.NewSystemViewerContext(t.Context()), repo, both, item}, first
}

// schedule 为指定用途的第一版建立单独的退钥指令。
func (r *reasonRotation19) schedule(t *testing.T, m *matchEnv) {
	t.Helper()
	key := r.item + "/1"
	rev := m.approvalRevision(t, m.book.ID, key)
	r.repo.DB.HcmExecution.Create().SetTenantID(1).SetBookID(rev.BookID).SetRevisionID(rev.ID).
		SetInitiatorBindingID(rev.OwnerBindingID).SetOwnerMemberID(rev.OwnerMemberID).SetInstructionKey(key).
		SetExecutorKey("synthetic").SetHandlerCode("PER_TEST_RETIRE").SetEffectKey(key).
		SetInputDigest(fmt.Sprintf("%x", sha256.Sum256([]byte(key)))).SetDueAt(time.Now()).SetState("READY").ExecX(r.ctx)
	// 只接受对应企业、用途和版号的真实任务。
	r.repo.Jobs.Retire = func(ctx context.Context, tx *ent.Tx, k data.KeyEdition) (*ent.HcmExecution, error) {
		return tx.HcmExecution.Query().Where(e.TenantID(k.Tenant), e.HandlerCode("PER_TEST_RETIRE"),
			e.EffectKey(fmt.Sprintf("%s/%d", k.Item, k.Version)), e.State("READY")).Only(ctx)
	}
}

// checkUse 说明不借用证件、原单或人员的保存期。
func (r reasonRotation19) checkUse(t *testing.T, row *ent.HcmPerSecret) {
	t.Helper()
	cmd := r.repo.DB.HcmCommand.GetX(r.ctx, *row.CommandID)
	use, err := r.repo.DB.HcmPerRetention.Query().Where(u.TenantID(row.TenantID), u.SecretID(row.ID)).Only(r.ctx)
	if err != nil || use.BookID != *cmd.BookID || !use.FromAt.Equal(cmd.CreatedAt) || use.ScopeKey != fmt.Sprintf("%s/%d", row.Item, cmd.ID) ||
		use.State != "OPEN" || use.CaseID != nil || use.SubjectKey != nil || use.DueAt != nil || use.UseUntil != nil {
		t.Error("本件缺少独立的命令用途或借用了其他保存期")
	}
}

// firstRef19 按原业务行和原版本填写换版清单。
func firstRef19(row *ent.HcmPerSecret) data.SecretRef {
	return data.SecretRef{Tenant: row.TenantID, ID: row.ID, UID: row.UID, Item: row.Item, Version: row.Version}
}

// rotate 核实密文、稳定定位、原命令和重新验读，不允许重放换版。
func (r reasonRotation19) rotate(t *testing.T, row *ent.HcmPerSecret, plain string) {
	t.Helper()
	ref := firstRef19(row)
	next, err := r.repo.Reseal(r.ctx, ref, 1)
	ensure(t, err)
	if _, err = r.repo.Reseal(r.ctx, ref, 1); err == nil {
		t.Fatal("重放旧清单再次换版")
	}
	// 原件不得复制或重写原命令。
	saved := r.repo.DB.HcmPerSecret.GetX(r.ctx, row.ID)
	ref.Version++
	if next != ref || firstRef19(saved) != ref || saved.KeyVersion != 2 || *saved.CommandID != *row.CommandID || bytes.Equal(*row.Cipher, *saved.Cipher) {
		t.Fatal("重封改变定位、命令关联或未换密文")
	}
	r.checkUse(t, saved)
	key := per.SecretRef{Tenant: 1, Item: r.item, UID: row.UID, Version: 2}
	got, err := r.keys.Reader(1, r.item, 2).Open(key, *saved.Cipher)
	defer clear(got)
	if err != nil || !bytes.Equal(got, []byte(plain)) {
		t.Fatal("重封后原说明不可读")
	}
}

// reconcile 只确认当前已停写的用途与版本。
func (r reasonRotation19) reconcile(_ context.Context, k data.KeyEdition) error {
	if k.Tenant != 1 || k.Item != r.item || k.Version != 1 {
		return errors.New("对账范围不符")
	}
	return nil
}

// retire 退役前核对后继版、存量和可恢复备份。
func (r reasonRotation19) retire(t *testing.T, pending int) {
	t.Helper()
	if pending > 0 {
		var blocked *data.RetirementBlocked
		if !errors.As(r.repo.Retire(r.ctx, r.item, 1, r.reconcile), &blocked) || blocked.Inline != pending {
			t.Fatal("漏计旧版说明")
		}
		return
	}
	// 存量清零仍不可跳过备份核对。
	refused := func(context.Context, data.KeyEdition) error { return errors.New("未清") }
	if r.repo.Retire(r.ctx, r.item, 1, refused) == nil || r.keys.Reader(1, r.item, 1) == nil {
		t.Fatal("未核备份已退钥")
	}
	ensure(t, r.repo.Retire(r.ctx, r.item, 1, r.reconcile))
	if r.keys.Reader(1, r.item, 1) != nil || r.keys.Reader(1, r.item, 2) == nil {
		t.Fatal("退役版本错误")
	}
}

// decisionRow19 实际接手并按原请求重放，保留本次已提交的说明。
func decisionRow19(t *testing.T) (*takeoverSample, reasonRotation19, *ent.HcmPerSecret) {
	t.Helper()
	a := unsealedTakeover0016(t, takeoverItems)
	a.revokeEntry0016(t)
	r, first := reasonKeys19(t, a.matchEnv, "DECISION_REASON")
	a.officer.http = server.NewPersonnelHTTP(a.officer.platform, r.repo.DB, first)
	approvalConfirm(t, a.officer, a.in)
	a.checkTakeover(t)
	// 同键重试不得重复建说明或用途。
	row := r.repo.DB.HcmPerSecret.Query().Where(s.Item(r.item)).OnlyX(r.ctx)
	r.checkUse(t, row)
	return a, r, row
}

// TestPER0019DecisionRotate 接手后按自己的存量依据重封，再由真实退役指令卸旧版。
func TestPER0019DecisionRotate(t *testing.T) {
	a, r, row := decisionRow19(t)
	r.rotate(t, row, a.in["reason"].(string))
	r.schedule(t, a.matchEnv)
	r.retire(t, 0)
}

// TestPER0019LegacyDecision 对账发现旧接手说明无用途，坏摘要必须连同回填一起回滚。
func TestPER0019LegacyDecision(t *testing.T) {
	a, r, row := decisionRow19(t)
	r.schedule(t, a.matchEnv)
	r.repo.DB.HcmPerRetention.Delete().Where(u.SecretID(row.ID)).ExecX(r.ctx)
	row.Update().SetDigest(fmt.Sprintf("%x", sha256.Sum256(nil))).ExecX(r.ctx)
	if _, err := r.repo.Reseal(r.ctx, firstRef19(row), 1); err == nil ||
		r.repo.DB.HcmPerRetention.Query().Where(u.SecretID(row.ID)).ExistX(r.ctx) {
		t.Fatal("坏摘要仍完成重封或留下新增用途")
	}
	// 还原原始资料后，仍须先重封再退役。
	r.retire(t, 1)
	row.Update().SetDigest(row.Digest).ExecX(r.ctx)
	r.rotate(t, row, a.in["reason"].(string))
	r.retire(t, 0)
}

// TestPER0019FieldRotate 指定和矩阵均有本件依据，新旧格式在换版前后都能查阅。
func TestPER0019FieldRotate(t *testing.T) {
	l := newFieldLab13(t)
	r, first := reasonKeys19(t, l.matchEnv, "FIELD_REASON")
	l.http = server.NewPersonnelHTTP(l.platform, r.repo.DB, first)
	l.reader.http = server.NewPersonnelHTTP(l.reader.platform, r.repo.DB, first)
	l.appoint13(t)
	l.initMatrix13(t)
	rows := r.fieldRows(t)
	// 切换双读新写后，旧记录仍须按本件依据轮换。
	l.reader.http = server.NewPersonnelHTTP(l.reader.platform, r.repo.DB, r.keys)
	r.legacy(t, l, rows[1])
	r.rotate(t, rows[0], "合成整组指定")
	r.schedule(t, l.matchEnv)
	r.retire(t, 1)
	r.rotate(t, rows[1], "首次核准")
	r.retire(t, 0)
	fieldHistory19(t, l)
}

// fieldRows 逐一核实两笔不同原命令都建立了保存依据。
func (r reasonRotation19) fieldRows(t *testing.T) []*ent.HcmPerSecret {
	t.Helper()
	rows := r.repo.DB.HcmPerSecret.Query().Where(s.Item(r.item)).Order(s.ByID()).AllX(r.ctx)
	if len(rows) != 2 {
		t.Fatal("指定与字段设置应各一份说明")
	}
	// 第一件不需要额外的调度任务，第二件还原旧库后再重封。
	for _, row := range rows {
		r.checkUse(t, row)
	}
	return rows
}

// legacy 还原缺少用途且使用单元素数组摘要的旧库记录。
func (r reasonRotation19) legacy(t *testing.T, l *fieldLab13, row *ent.HcmPerSecret) {
	t.Helper()
	wrapped, err := json.Marshal([]any{*row.Cipher})
	ensure(t, err)
	row.Update().SetDigest(fmt.Sprintf("%x", sha256.Sum256(wrapped))).ExecX(r.ctx)
	r.repo.DB.HcmPerRetention.Delete().Where(u.SecretID(row.ID)).ExecX(r.ctx)
	fieldHistory19(t, l)
	// 未登记本版维护任务时，禁止借用同企业另一件的用途。
	if _, err = r.repo.Reseal(r.ctx, firstRef19(row), 1); err == nil {
		t.Fatal("无本件依据仍可重封旧说明")
	}
}

// fieldHistory19 从获权的原账号按原命令验读历史。
func fieldHistory19(t *testing.T, l *fieldLab13) {
	t.Helper()
	page := l.reader.call(t, fieldsPath13+"history", object{"scope": object{"companyKey": "A"}, "reason": "首次核准"}, 200)
	if page["total"] != "1" || page["items"].([]any)[0].(object)["reason"] != "首次核准" {
		t.Fatal("字段说明历史不可读")
	}
}
