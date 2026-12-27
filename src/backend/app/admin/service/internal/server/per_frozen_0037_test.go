// 审批预览不能跨过公司号段冻结，原单保留撤回资格。
package server_test

import (
	"context"

	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	e "go-wind-admin/app/admin/service/internal/data/ent/hcmexecution"
	s "go-wind-admin/app/admin/service/internal/data/ent/hcmperseat"
	b "go-wind-admin/app/admin/service/internal/data/ent/hcmpersonbinding"
	"go-wind-admin/app/admin/service/internal/orgfacts"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/pkg/entgo/viewer"
	"testing"
)

// freezeNumber0037 模拟审批预览之后独立收到的双人名册核查。
func (a *approvalEnv) freezeNumber0037(t *testing.T, company string) {
	t.Helper()
	ctx, db := viewer.NewSystemViewerContext(t.Context()), a.db.Client
	hold := db.HcmPerNumberHold.Query().OnlyX(ctx)
	f := issueInput(t, a, db.HcmRevision.GetX(ctx, hold.RevisionID))
	maker, reviewer := a.freezeActors0037(t, ctx)
	claim := data.RosterClaim{TenantID: 1, Company: company, Subject: "verified-former", Number: "ST99999", RevisionID: hold.RevisionID, Proof: "signed-record",
		Period: orgfacts.Period{From: "2020-01-01", Until: "2020-06-01"}, PreparedBy: maker, CheckedBy: reviewer, Verified: true}
	ensure(t, roles.AttemptTransaction(ctx, db, func(tx *ent.Tx) error {
		if _, err := roles.LockPersonnel(ctx, tx, f.actor, roles.AccountOperation{}); err != nil {
			return err
		}
		return reviewedOwner0030(ctx, tx, claim)
	}).Err)
	// 同一预留转入待复核，禁止用第二条保留数代替。
	next := db.HcmPerNumberHold.Query().OnlyX(ctx)
	series := db.HcmPerSeries.GetX(ctx, hold.SeriesID)
	if next.ID != hold.ID || next.State != "WAITING" || next.Generation != hold.Generation || series.State != "FROZEN" || series.Generation <= next.Generation {
		t.Fatal("名册补录没有冻结预留")
	}
}

// freezeActors0037 选两名各自只有一个有效绑定的账号，避免正式企业多账号撞绑定。
func (a *approvalEnv) freezeActors0037(t *testing.T, ctx context.Context) (string, string) {
	t.Helper()
	rows := a.db.Client.HcmPersonBinding.Query().Where(b.EndedAtIsNil()).AllX(ctx)
	counts := map[string]int{}
	for _, row := range rows {
		counts[row.PersonKey]++
	}
	keys := make([]string, 0, 2)
	for _, row := range rows {
		// 只取唯一有效的自然人号，保证双人核查落在各自真实账号。
		if counts[row.PersonKey] == 1 && !containsKey0037(keys, row.PersonKey) {
			keys = append(keys, row.PersonKey)
		}
		if len(keys) == 2 {
			return keys[0], keys[1]
		}
	}
	t.Fatal("缺少两个唯一有效绑定账号")
	return "", ""
}

// containsKey0037 判断候选账号列表是否已有同名自然人。
func containsKey0037(keys []string, key string) bool {
	for _, item := range keys {
		if item == key {
			return true
		}
	}
	return false
}

// rejectedApproval0037 冻结不回滚已核材料，受理和预占只能由原关闭途径释放。
func (a *approvalEnv) rejectedApproval0037(t *testing.T, sent object, company string) {
	t.Helper()
	ctx, db := viewer.NewSystemViewerContext(t.Context()), a.db.Client
	q := pendingAction(t, a.checker, approvalAction(sent, "APPROVE"))
	hold := db.HcmPerNumberHold.Query().OnlyX(ctx)
	seats := db.HcmPerSeat.Query().Where(s.RevisionID(hold.RevisionID), s.State("HELD")).CountX(ctx)
	rev := db.HcmRevision.GetX(ctx, hold.RevisionID)
	a.freezeNumber0037(t, company)
	a.checker.call(t, approvalPath+"change", q, 409)
	a.checker.call(t, approvalPath+"preview", approvalAction(sent, "APPROVE"), 409)
	// 失效预览不生成接收或批准决定，不能递进节点。
	if seats == 0 || db.HcmPerSeat.Query().Where(s.RevisionID(rev.ID), s.State("HELD")).CountX(ctx) != seats || db.HcmRevision.GetX(ctx, rev.ID).Version != rev.Version || db.HcmExecution.Query().Where(e.RevisionID(rev.ID)).ExistX(ctx) {
		t.Fatal("失效预览批准、接收或释放预留")
	}
	approvalConfirm(t, a.reader, approvalAction(sent, "WITHDRAW"))
	if db.HcmPerNumberHold.Query().OnlyX(ctx).State != "RETURNED" || db.HcmPerSeat.Query().Where(s.RevisionID(rev.ID), s.State("RELEASED")).CountX(ctx) != seats {
		t.Fatal("冻结后不能完整退回")
	}
}

// TestPER0037FreezeApproval 正式发单填写核实后补录撞号，不得批准入职。
func TestPER0037FreezeApproval(t *testing.T) {
	x := startFormal0037(t)
	v := x.fillFormal0037(t, formalApplicant0037{})
	sent := approvalConfirm(t, v.reader, approvalAction(v.draft, "SUBMIT"))
	v.view(t, x.checker, sent)
	x.rejectedApproval0037(t, sent, "co1")
}

// TestPER0037FreezeReceive 核对接收公司的号段，不能根据转出公司预览继续调入。
func TestPER0037FreezeReceive(t *testing.T) {
	a := setupTransferItems(t, true, routeItems15)
	for _, store := range []string{"a", "b"} {
		a.transferGrant(t, a.userID, "transfer_withdraw", store)
	}
	a.recoveryAgent(t)
	a.allowPeriod(t, "", "")
	ctx, db := viewer.NewSystemViewerContext(t.Context()), a.db.Client
	draft := a.reader.call(t, transferPath+"create", a.source(t, "co2", a.day), 200)
	seedMatrix12(t, a.approvalEnv, "co2")
	p := db.HcmPerPerson.Query().OnlyX(ctx)
	d := docket0015(t, a.approvalEnv, "transfer", p.PersonKey)
	db.HcmPerDocket.UpdateOne(d).SetOtherOrgID(4002).SetPersonID(p.ID).AddVersion(1).ExecX(ctx)
	// 两侧已有真实工作与审批规则，接收岗位及新雇主与转出方分开核查。
	series0037(t, a.approvalEnv, db.HcmRevision.GetX(ctx, d.RevisionID), "co2")
	receiving0033(t, a)
	originalUse0033(t, a.termEnv)
	sent := approvalConfirm(t, a.reader, approvalAction(draft, "SUBMIT"))
	a.transferSlots0033(t, d, p)
	a.rejectedApproval0037(t, sent, "co2")
}
