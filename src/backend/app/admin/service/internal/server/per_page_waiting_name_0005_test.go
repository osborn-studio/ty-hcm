// 待填写原单只允许按当前姓名查看权限检索。
package server_test

import (
	"fmt"
	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data"
	doc "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	"testing"
	"time"
)

// TestPERPage0005WaitingName 员工还未填写时，按经办人发起时的姓名匹配。
func TestPERPage0005WaitingName(t *testing.T) {
	x := startFormal0037(t)
	x.manager0037(t)
	in := issueBody34(x, "")
	delete(in, "registration")
	x.reader.call(t, issuePath, in, 200)
	row := pageList1(t, x.reader, "entries", object{"tab": "等员工"})
	require.Equal(t, x.person.Name, row["employeeName"])
	require.Equal(t, row["caseId"], pageList1(t, x.reader, "entries", object{"keyword": x.person.Name})["caseId"])
	// 未获权的人无法从展示或关键词计数探知姓名。
	require.Empty(t, x.checker.call(t, pageEntries1, object{}, 200)["items"])
	require.Equal(t, "0", x.checker.call(t, pageEntries1, object{"keyword": x.person.Name}, 200)["total"])
	x.noPageName(t)
}

// noPageName 直接核对字段权限关闭时，即使原单在查询范围内也不能补姓名。
func (x *formal0037) noPageName(t *testing.T) {
	tx, err := x.db.Client.Tx(x.ctx)
	require.NoError(t, err)
	// 回读仅核权限，回滚失败时不能认定测试事务已隔离。
	defer func() { require.NoError(t, tx.Rollback()) }()
	d := tx.HcmPerDocket.Query().Where(doc.Kind("ENTRY")).OnlyX(x.ctx)
	read := &data.PageRead{Doc: d, Name: false}
	require.NoError(t, (data.SecretRepo{}).PageEntries(x.ctx, tx, []*data.PageRead{read}))
	require.Empty(t, read.Employee)
}

// TestPERPage0005WaitingBatch 同批两张原单按新账号发单时的姓名分别定位。
func TestPERPage0005WaitingBatch(t *testing.T) {
	x := startFormalWith0037(t, formalOptions0037{Extend: formalIntake57})
	importPost59(t, x)
	sheet := hireFile57(t, x)
	sheet[0].Rows[1][5], sheet[0].Rows[2][5] = "post2", "post2"
	q := uploadIntake57(t, x, sheet)
	q["snapshot"] = x.reader.call(t, intakePath57+"preview", q, 200)["snapshot"]
	require.Len(t, intakeCases58(t, x.reader.call(t, intakePath57+"confirm", q, 200)), 2)
	// 姓名过滤应当只返回对应的原单。
	for _, name := range []string{"合成甲", "合成乙"} {
		row := pageList1(t, x.reader, "entries", object{"tab": "等员工", "keyword": name})
		require.Equal(t, name, row["employeeName"])
	}
}

// TestPERPage0005CancelledName 尚未填写就取消的原单，回收专号前后均保留可按权查询的姓名。
func TestPERPage0005CancelledName(t *testing.T) {
	x := startFormal0037(t)
	x.manager0037(t)
	in := issueBody34(x, "")
	delete(in, "registration")
	x.reader.call(t, issuePath, in, 200)
	d := x.db.Client.HcmPerDocket.Query().Where(doc.Kind("ENTRY")).OnlyX(x.ctx)
	x.failedPageName(t)
	// 过计划日仍可取消，按业务日留存发单姓名。
	extendNoteGrants12(t, x.approvalEnv)
	x.choose0037(t, d.EffectiveOn.AddDate(0, 0, 1).Format("2006-01-02"))
	r := x.db.Client.HcmRevision.GetX(x.ctx, d.RevisionID)
	q := object{"caseId": fmt.Sprint(r.CaseID), "revisionNo": fmt.Sprint(r.RevisionNo), "expectedVersion": fmt.Sprint(r.Version), "action": "CANCEL", "reason": "合成取消"}
	require.Equal(t, "CANCELLED", approvalConfirm(t, x.reader, q)["state"])
	x.checkCancelledName(t, q["caseId"])
	// 到期仅回收入口，不能让姓名从办理记录中消失。
	a := x.db.Client.HcmPerEntryAccess.Query().OnlyX(x.ctx)
	require.NotNil(t, a.ExpiresAt)
	n, err := data.RunDueEntryExpiry(x.ctx, x.db.Client, a.ExpiresAt.AddDate(0, 0, 1))
	require.NoError(t, err)
	require.Equal(t, 1, n)
	x.checkCancelledName(t, q["caseId"])
}

// TestPERPage0005CancelledDraftName 本人已存姓名，逾期后取消仍按原单显示，不因取消变空。
func TestPERPage0005CancelledDraftName(t *testing.T) {
	x := startFormal0037(t)
	x.prepareApplicant0037(t, formalApplicant0037{})
	v, self := x.selfOpen0035(t, x.register0037(t))
	v.selfSave0037(t, self, map[string]string{"name": x.person.Name})
	// 过计划日再由原经办取消，员工从未声明或送审。
	extendNoteGrants12(t, x.approvalEnv)
	x.choose0037(t, v.d.EffectiveOn.AddDate(0, 0, 1).Format("2006-01-02"))
	require.Equal(t, x.person.Name, pageList1(t, x.reader, "entries", object{"tab": "等员工"})["employeeName"])
	r := x.db.Client.HcmRevision.GetX(x.ctx, v.d.RevisionID)
	q := object{"caseId": fmt.Sprint(r.CaseID), "revisionNo": fmt.Sprint(r.RevisionNo), "expectedVersion": fmt.Sprint(r.Version), "action": "CANCEL", "reason": "合成取消"}
	require.Equal(t, "CANCELLED", approvalConfirm(t, x.reader, q)["state"])
	x.checkCancelledName(t, q["caseId"])
	x.expiredPageName(t)
}

// expiredPageName 取消满三十天只清除证卡，姓名和岗位仍随办理记录显示。
func (x *formal0037) expiredPageName(t *testing.T) {
	t.Helper()
	tx, err := x.db.Client.Tx(x.ctx)
	require.NoError(t, err)
	defer func() { require.NoError(t, tx.Rollback()) }()
	d := tx.HcmPerDocket.Query().Where(doc.Kind("ENTRY")).OnlyX(x.ctx)
	read := &data.PageRead{Doc: d, Name: true, Offer: true, Stage: "CANCELLED"}
	store := x.platform.Materials(1)
	store.Uses = data.RetentionRepo{}.At(time.Now().AddDate(0, 0, 40)).Uses()
	require.NoError(t, store.PageEntries(x.ctx, tx, []*data.PageRead{read}))
	require.Equal(t, x.person.Name, read.Employee)
	require.Equal(t, x.position, read.Position)
}

// checkCancelledName 展示和姓名筛选共用同一可见范围。
func (x *formal0037) checkCancelledName(t *testing.T, id any) {
	t.Helper()
	row := pageList1(t, x.reader, "entries", object{"tab": "已取消"})
	require.Equal(t, x.person.Name, row["employeeName"])
	q := object{"tab": "已取消", "keyword": x.person.Name}
	require.Equal(t, id, pageList1(t, x.reader, "entries", q)["caseId"])
	require.Equal(t, "0", x.checker.call(t, pageEntries1, q, 200)["total"])
	x.noPageName(t)
}

// failedPageName 执行受阻时登记仍可能是待到岗，列表按执行结论识别没办成的原单。
func (x *formal0037) failedPageName(t *testing.T) {
	t.Helper()
	tx, err := x.db.Client.Tx(x.ctx)
	require.NoError(t, err)
	defer func() { require.NoError(t, tx.Rollback()) }()
	d := tx.HcmPerDocket.Query().Where(doc.Kind("ENTRY")).OnlyX(x.ctx)
	d.Stage = "ARRIVAL"
	read := &data.PageRead{Doc: d, Name: true, Stage: "FAILED"}
	require.NoError(t, (data.SecretRepo{}).PageEntries(x.ctx, tx, []*data.PageRead{read}))
	require.Equal(t, x.person.Name, read.Employee)
	// 激活换代或改绑也会让入口失效，缺少取消计期依据时不能补出原账号姓名。
	tx.HcmPerEntryAccess.Query().OnlyX(x.ctx).Update().SetState("INVALID").AddVersion(1).ExecX(x.ctx)
	read = &data.PageRead{Doc: d, Name: true, Stage: "CANCELLED"}
	require.NoError(t, (data.SecretRepo{}).PageEntries(x.ctx, tx, []*data.PageRead{read}))
	require.Empty(t, read.Employee)
}
