// 同一事务晚核本人时重查在办，人员回避不借助姓名。
package server_test

import (
	"context"
	"errors"
	"testing"

	"go-wind-admin/app/admin/service/internal/data/ent"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	g "go-wind-admin/app/admin/service/internal/data/ent/hcmperregistration"
	r "go-wind-admin/app/admin/service/internal/data/ent/hcmrevision"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/pkg/entgo/viewer"
)

// temporary0034 发单时无可信本人，企业登记号是唯一临时主体。
func (f issueInput14) temporary0034(ctx context.Context) error {
	return roles.AttemptTransaction(ctx, f.db, func(tx *ent.Tx) error {
		if _, err := roles.LockPersonnel(ctx, tx, f.actor, roles.AccountOperation{}); err != nil {
			return err
		}
		q := f.record14(ctx, tx)
		reg, err := tx.HcmPerRegistration.Get(ctx, q.RegistrationID)
		if err != nil {
			return err
		}
		// 先按临时登记主体发单，后续核对本人时才转到正式根。
		if err = tx.HcmPerRegistration.UpdateOne(reg).SetSubjectKey(reg.RegKey).AddVersion(1).Exec(ctx); err != nil {
			return err
		}
		q.RegistrationVersion++
		_, err = q.Open(ctx, tx)
		return err
	}).Err
}

// confirm0034 用合成核准记录表示本人核实已经完成，原单归根随本次同成败。
func (f issueInput14) confirm0034(ctx context.Context, key string) error {
	return roles.AttemptTransaction(ctx, f.db, func(tx *ent.Tx) error {
		if _, err := roles.LockPersonnel(ctx, tx, f.actor, roles.AccountOperation{}); err != nil {
			return err
		}
		reg, err := tx.HcmPerRegistration.Query().Where(g.CaseID(f.revision.CaseID)).ForUpdate().Only(ctx)
		if err != nil {
			return err
		}
		reg, err = tx.HcmPerRegistration.UpdateOne(reg).SetVerifiedRef("ownership-proof").SetSubjectKey(key).AddVersion(1).Save(ctx)
		if err != nil {
			return err
		}
		// 仅把数据库登记和当前稿指针交给经办仓储。
		q := perstore.DocketLink{Tenant: reg.TenantID, Registration: reg.ID, Version: reg.Version, Revision: f.revision.ID}
		return q.Associate(ctx, tx)
	}).Err
}

// TestPER0034LateMatch 两份不同登记后核同人，第二单核实、在办和人员引用须整体回滚。
func TestPER0034LateMatch(t *testing.T) {
	a := rosterFixture(t)
	ctx, db := viewer.NewSystemViewerContext(t.Context()), a.db.Client
	p := person0034(t, a, "known-person")
	for range 2 {
		a.reader.call(t, draftPath+"create", draftCreate(), 200)
	}
	rows := db.HcmRevision.Query().Where(r.ApprovalState("DRAFT")).Order(ent.Asc(r.FieldID)).AllX(ctx)
	first, second := issueInput(t, a, rows[0]), issueInput(t, a, rows[1])
	ensure(t, first.temporary0034(ctx))
	ensure(t, second.temporary0034(ctx))
	ensure(t, first.confirm0034(ctx, p.PersonKey))
	if err := second.confirm0034(ctx, p.PersonKey); !errors.Is(err, flow.ErrConflict) {
		t.Fatal("晚核同人漏查", err)
	}
	// 另一份必须仍是原始临时登记。
	a1 := db.HcmPerDocket.Query().Where(d.CaseID(first.revision.CaseID)).OnlyX(ctx)
	b := db.HcmPerRegistration.Query().Where(g.CaseID(second.revision.CaseID)).OnlyX(ctx)
	if a1.PersonID == nil || *a1.PersonID != p.ID || b.SubjectKey != b.RegKey || b.VerifiedRef != nil || db.HcmPerDocket.Query().Where(d.PersonIDNotNil()).CountX(ctx) != 1 {
		t.Fatal("晚核回滚不完整")
	}
}

// TestPER0034PersonRecusal 本人恰好为唯一具有原件资格的候选，核对前后使用同一审批预览。
func TestPER0034PersonRecusal(t *testing.T) {
	a := approvalAt(t, originalCatalog0015, "4001")
	onboardFixture(t, a)
	draft := a.completeEntry(t, true)
	a.call(t, approvalPath+"publish", approvalRule(t, a.matchEnv, object{"mode": "PERSON", "personKey": "m2"}), 200)
	installPool0015(t, a.fixture)
	ctx, db := viewer.NewSystemViewerContext(t.Context()), a.db.Client
	p := person0034(t, a, "m2")
	f := issueInput(t, a, db.HcmRevision.Query().Where(r.ApprovalState("DRAFT")).OnlyX(ctx))
	ensure(t, f.temporary0034(ctx))
	row := db.HcmPerDocket.Query().OnlyX(ctx)
	row = db.HcmPerDocket.UpdateOne(row).SetStage("VERIFY").AddVersion(1).SaveX(ctx)
	asset0015(t, a, row)
	// 除了核实本人，候选资格及原件都没有变化。
	a.reader.call(t, approvalPath+"preview", approvalAction(draft, "SUBMIT"), 200)
	ensure(t, f.confirm0034(ctx, p.PersonKey))
	a.otherCase0034(t, f, p)
	a.checkRecusal0034(t, row, draft)
}

// checkRecusal0034 只切换正式人员引用，验证回避不能仅依赖登记键。
func (a *approvalEnv) checkRecusal0034(t *testing.T, row *ent.HcmPerDocket, draft object) {
	t.Helper()
	ctx, db := viewer.NewSystemViewerContext(t.Context()), a.db.Client
	// 保留初始登记键的历史单仍须按正式人员回避，不能只依赖主体字符串碰巧相同。
	db.HcmPerDocket.UpdateOneID(row.ID).SetSubjectKey(row.SubjectKey).AddVersion(1).ExecX(ctx)
	a.reader.call(t, approvalPath+"preview", approvalAction(draft, "SUBMIT"), 409)
	// 负对照只在本例去掉正式档案引用，排除第二店、版本和登记键导致的拒绝。
	db.HcmPerDocket.UpdateOneID(row.ID).ClearPersonID().AddVersion(1).ExecX(ctx)
	a.reader.call(t, approvalPath+"preview", approvalAction(draft, "SUBMIT"), 200)
	if db.HcmPerSeat.Query().ExistX(ctx) || db.HcmPerTaskPool.Query().ExistX(ctx) {
		t.Fatal("本人仍取得审批任务或预占")
	}

}

// otherCase0034 增加第二家店的在办，接手要核两店，审批本人仍须回避。
func (a *approvalEnv) otherCase0034(t *testing.T, f issueInput14, p *ent.HcmPerPerson) {
	t.Helper()
	ctx, db := viewer.NewSystemViewerContext(t.Context()), a.db.Client
	db.OrgUnit.Create().SetID(4002).SetTenantID(1).SetCode("S2").SetName("二店").SetType("DIVISION").ExecX(ctx)
	a.reader.call(t, draftPath+"create", draftCreate(), 200)
	second := db.HcmRevision.Query().Where(r.ApprovalState("DRAFT"), r.IDNEQ(f.revision.ID)).OnlyX(ctx)
	otherStore0034(t, f, second, p.ID)

}
