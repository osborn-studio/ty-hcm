// P58 补核取消后的新单必须重新核验、审批及亲验，不能只证明新稿存在。
package server_test

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
	"go-wind-admin/app/admin/service/internal/data"
	a "go-wind-admin/app/admin/service/internal/data/ent/hcmperentryaccess"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
	"testing"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	s "go-wind-admin/app/admin/service/internal/data/ent/hcmperseat"
)

// TestPER0071ReopenedHire 误确认未入职后重开，旧批准不能复用且只新增一次实占。
func TestPER0071ReopenedHire(t *testing.T) {
	reopenedHire71(t, confirmReopened71)
}

// TestPER0071ReopenedWitness 本人无法重新登录时，获权 HR 对新单完整当面核对后可入职。
func TestPER0071ReopenedWitness(t *testing.T) {
	reopenedHire71(t, witnessReopened71)
}

// reopenedHire71 取消来自正式未到岗确认，新单继续走独立审批而非恢复旧执行。
func reopenedHire71(t *testing.T, confirm func(*testing.T, *formal0037, *intake0035)) {
	x := startFormalWith0037(t, formalOptions0037{Extend: witnessCatalog0036})
	perDirect(t, x.fixture, float64(x.maker.User.UserID), "inPerson")
	old, original, v := cancelApproved71(t, x)
	got := x.doubleClick43(t, old)
	next := x.db.Client.HcmPerDocket.Query().Where(d.Kind("ENTRY"), d.CaseIDNEQ(old.CaseID)).OnlyX(x.ctx)
	x.verifyReissue43(t, old, got)
	assertReopenGuard71(t, x, old, next)
	// 旧批准在新单已建后也不能重新确认到岗。
	x.reader.call(t, approvalPath+"preview", entryAction(original, "DISPATCH"), 409)
	v.d = next
	approved := finishReopened71(t, v)
	(reopenedFlow71{x: x, v: v, confirm: confirm}).arrive(t, approved)
	require.Equal(t, "CANCELLED", x.db.Client.HcmPerDocket.GetX(x.ctx, old.ID).Stage)
	require.Equal(t, 2, x.db.Client.HcmPerEmployment.Query().CountX(x.ctx))
	require.Equal(t, 2, x.db.Client.HcmPerSeat.Query().Where(s.State("USED")).CountX(x.ctx))
	require.Zero(t, x.db.Client.HcmPerSeat.Query().Where(s.State("HELD")).CountX(x.ctx))
}

// cancelApproved71 本人资料、核验及原独立批准齐备后，由获权到岗人误确认未到。
func cancelApproved71(t *testing.T, x *formal0037) (*ent.HcmPerDocket, object, *intake0035) {
	t.Helper()
	row := x.register0037(t)
	v, approved := x.approve0037(t, row)
	perDirect(t, x.fixture, float64(x.maker.User.UserID), "execute")
	reasonVault0016(t, v.reader)
	q := cancel0017(approved, "NO_SHOW")
	q["reason"] = "合成场景误确认未到后重新办理"
	require.Equal(t, "TERMINATED", approvalConfirm(t, v.reader, q)["execution"])
	return x.db.Client.HcmPerDocket.GetX(x.ctx, row.ID), approved, v
}

// finishReopened71 新单旧核验无效，重新逐项核验、独立批准及亲验后才可入职。
func finishReopened71(t *testing.T, v *intake0035) object {
	t.Helper()
	v.readDraft0037(t)
	v.reader.call(t, approvalPath+"preview", approvalAction(v.draft, "SUBMIT"), 409)
	v.verifyAllEntries37(t)
	t.Log("新单全部核验完成，准备重新送审")
	sent := approvalConfirm(t, v.reader, approvalAction(v.draft, "SUBMIT"))
	review := v.checker.call(t, verifyPath+"read", object{"caseId": sent["caseId"], "purpose": "APPROVAL"}, 200)
	require.Equal(t, "本人未确认", review["confirmation"])
	require.Equal(t, "SELF", review["mode"])
	require.Empty(t, review["proxyReason"])
	v.view(t, v.checker, sent)
	approved := approvalConfirm(t, v.checker, approvalAction(sent, "APPROVE"))
	v.reader.call(t, approvalPath+"preview", entryAction(approved, "DISPATCH"), 409)
	return approved
}

// reopenedFlow71 新单到岗的两种合法确认方式，共用真实报到及最终执行断言。
type reopenedFlow71 struct {
	x       *formal0037                                // 正式办理环境
	v       *intake0035                                // 新单的材料和登录
	confirm func(*testing.T, *formal0037, *intake0035) // 实际新确认入口
}

// arrive 沿用原先已授的到岗权，真实报到、亲验和执行都针对新单。
func (f reopenedFlow71) arrive(t *testing.T, approved object) {
	t.Helper()
	x, v := f.x, f.v
	v.refresh0037(t)
	sample := &takeoverSample{approvalEnv: v.approvalEnv, officer: v.reader, docket: v.d, before: x.db.Client.HcmRevision.GetX(x.ctx, v.d.RevisionID)}
	a := &registeredExecution{takeoverSample: sample, ready: approved}
	report := a.arrivalRow42(t, a.report42(t, x.day, "37"))
	// 报到与证件亲验仍记真实事实；亲验不能替代完整资料的本人确认。
	check := a.arrivalRow42(t, a.inspect42(t, fmt.Sprint(report.ID), 200))
	v.reader.call(t, approvalPath+"preview", entryAction(approved, "DISPATCH"), 409)
	require.Equal(t, 1, x.db.Client.HcmPerEmployment.Query().CountX(x.ctx))
	f.confirm(t, x, v)
	a.applyAdded16(t, x.added0037())
	a.checkConfirmation42(t, report, check)
	x.employed0040(t, v.d.ID)
}

// confirmReopened71 本人以原账号登录新单，先看只读资料，再对新版本作真实确认。
func confirmReopened71(t *testing.T, x *formal0037, v *intake0035) {
	t.Helper()
	v.refresh0037(t)
	access := x.db.Client.HcmPerEntryAccess.Query().Where(a.CaseID(v.d.CaseID)).OnlyX(x.ctx)
	scope := v.loginKnown0037(t, uint32(access.UserID), x.logins[v.d.SubjectKey])
	self := x.selfLogin0037(t, v, scope)
	view := v.selfRead0037(t, self)
	require.Contains(t, view["actions"], "CONFIRM")
	q := v.selfAnswerBody0035(t, selfAnswer0035{Action: "CONFIRM", Request: rand.Text()})
	self.call(t, "my-entry/answer", q, 200)
	assertReopenedConfirmed71(t, x, v)
}

// witnessReopened71 新单仍是本人来源，沿用当面核对的完整授权与逐项原件回执。
func witnessReopened71(t *testing.T, x *formal0037, v *intake0035) {
	t.Helper()
	v.refresh0037(t)
	var form data.FormContent
	ensure(t, json.Unmarshal(v.d.Form, &form))
	assets := finalAssets0036{id: form.Originals.Files[0].ID, idEdition: form.Originals.Files[0].Edition, card: form.Card.ID, cardEdition: form.Card.Edition}
	page := v.reader.call(t, verifyPath+"read", object{"caseId": fmt.Sprint(v.d.CaseID), "purpose": "WITNESS"}, 200)
	require.Equal(t, "SELF", page["mode"])
	v.checkWitness0036(t, x, assets)
	require.Equal(t, "SELF", x.db.Client.HcmPerDocket.GetX(x.ctx, v.d.ID).FillMode)
	require.Zero(t, form.Truth)
}

// assertReopenedConfirmed71 正式本人入口已接受后回读本单证据，不伪造角色或确认事实。
func assertReopenedConfirmed71(t *testing.T, x *formal0037, v *intake0035) {
	t.Helper()
	row := x.db.Client.HcmPerDocket.GetX(x.ctx, v.d.ID)
	var record per.ProxyRecord
	ensure(t, roles.AttemptTransaction(x.ctx, x.db.Client, func(tx *ent.Tx) error {
		var err error
		record, err = perstore.ProxyStatus(x.ctx, tx, row)
		return err
	}).Err)
	require.Equal(t, "本人已确认", record.Label())
	require.Equal(t, "SELF", row.FillMode)
	var form data.FormContent
	ensure(t, json.Unmarshal(row.Form, &form))
	require.Zero(t, form.Truth)
}

// assertReopenGuard71 仅在回滚事务内损坏前件，不能仅凭重开名称绕过声明。
func assertReopenGuard71(t *testing.T, x *formal0037, old, next *ent.HcmPerDocket) {
	t.Helper()
	for _, kind := range []string{"资料已变", "来源已变", "结束版已变"} {
		t.Run(kind, func(t *testing.T) {
			tx, err := x.db.Client.Tx(x.ctx)
			ensure(t, err)
			defer func() { ensure(t, tx.Rollback()) }()
			candidate := (reopenGuard71{old: old, next: next, kind: kind}).damage(t, x, tx)
			ok, _ := perstore.ReopenedEntry(x.ctx, tx, candidate)
			require.False(t, ok, "损坏重开前件仍免声明")
		})
	}
}

// reopenGuard71 一项负例的前后件和损坏种类。
type reopenGuard71 struct {
	old  *ent.HcmPerDocket // 原结束稿
	next *ent.HcmPerDocket // 受控新单
	kind string            // 本次损坏项
}

// damage 逐项模拟存储前件变化，不修改真实提交使用的原单。
func (g reopenGuard71) damage(t *testing.T, x *formal0037, tx *ent.Tx) *ent.HcmPerDocket {
	t.Helper()
	candidate := *g.next
	switch g.kind {
	// 资料正文改动后，冻结摘要不再匹配。
	case "资料已变":
		var form data.FormContent
		ensure(t, json.Unmarshal(candidate.Form, &form))
		form.Truth = 999
		raw, err := json.Marshal(form)
		ensure(t, err)
		candidate.Form = raw
	// 来源关系被解除或结束版升版，重开凭据随之失效。
	case "来源已变":
		tx.HcmCase.UpdateOneID(g.next.CaseID).ClearCorrectionOfID().ExecX(x.ctx)
	case "结束版已变":
		tx.HcmPerDocket.UpdateOneID(g.old.ID).AddVersion(1).ExecX(x.ctx)
	}
	return &candidate
}

// TestPER0071OrdinaryTruth 普通本人新单即使全项核验也不能无真实性声明送审。
func TestPER0071OrdinaryTruth(t *testing.T) {
	x := startFormal0037(t)
	v := x.fill0037(t, x.register0037(t))
	v.verifyAllEntries37(t)
	var form data.FormContent
	ensure(t, json.Unmarshal(x.db.Client.HcmPerDocket.GetX(x.ctx, v.d.ID).Form, &form))
	form.Truth = 0
	raw, err := json.Marshal(form)
	ensure(t, err)
	x.db.Client.HcmPerDocket.UpdateOneID(v.d.ID).SetForm(raw).ExecX(x.ctx)
	v.refresh0037(t)
	v.readDraft0037(t)
	v.reader.call(t, approvalPath+"preview", approvalAction(v.draft, "SUBMIT"), 409)
	require.Equal(t, "DRAFT", x.db.Client.HcmRevision.GetX(x.ctx, v.d.RevisionID).ApprovalState)
	require.Equal(t, "SELF", v.d.FillMode, fmt.Sprint(v.d.CaseID))
}
