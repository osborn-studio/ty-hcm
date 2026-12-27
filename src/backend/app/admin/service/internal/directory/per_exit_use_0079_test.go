// 离职截止只调整实际受影响的工作主号段，历史相接段和已被签发引用的原期间保留。
package directory

import (
	"context"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
)

// exitUse79 两段相接的主号从 2026 年起，7 月 1 日换版，工作仍连续。
type exitUse79 struct {
	job   *ent.HcmPerEmployment // 所属雇佣
	staff *ent.HcmPerIdentifier // 当前在用的公司工号
	first *ent.HcmPerStaffUse   // 已结束的前一段主号
	tail  *ent.HcmPerStaffUse   // 离职实际截止的当前段
}

// seed79 建立人员、雇佣、两段主号和对应的工号标识，只使用合成数据。
func seed79(ctx context.Context, db *ent.Client, split time.Time) exitUse79 {
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	seedRoot79(ctx, db, start)
	first := seedIdentity79(ctx, db, span79{81, start, &split})
	tail := seedIdentity79(ctx, db, span79{82, split, nil})
	return exitUse79{job: db.HcmPerEmployment.GetX(ctx, 31), staff: tail,
		first: mkUse79(ctx, db, span79{78, start, &split}, first), tail: mkUse79(ctx, db, span79{79, split, nil}, tail)}
}

// seedRoot79 人员与永久号主先登记，雇佣自工作首日开放。
func seedRoot79(ctx context.Context, db *ent.Client, start time.Time) {
	db.HcmPerPerson.Create().SetID(12).SetTenantID(1).SetOriginBookID(1).SetRevisionID(4).SetPersonKey("保留人").
		SetPersonNo("0002").SetDisplayName("合成保留人").SetState("ACTIVE").SetProofRef("proof").ExecX(ctx)
	db.HcmPerStaffOwner.Create().SetID(71).SetTenantID(1).SetCompanyKey("company").SetStaffNo("0007").
		SetSubjectKey("保留人").SetRevisionID(4).SetProofKey("proof").ExecX(ctx)
	db.HcmPerEmployment.Create().SetID(31).SetTenantID(1).SetOriginBookID(1).SetRevisionID(4).
		SetEmploymentNo("0009").SetPersonID(12).SetEmployerKey("company").SetRelationKind("LABOR").
		SetRelationProof("proof").SetLastEventID(4).SetValidFrom(start).ExecX(ctx)
}

// span79 一段业务期间，起止日只按自然日登记。
type span79 struct {
	id    int64
	from  time.Time
	until *time.Time
}

// seedIdentity79 工号标识按同号另一段登记，不复制任何其他企业数据。
func seedIdentity79(ctx context.Context, db *ent.Client, s span79) *ent.HcmPerIdentifier {
	return db.HcmPerIdentifier.Create().SetID(s.id).SetTenantID(1).SetOriginBookID(1).SetRevisionID(4).
		SetValidFrom(s.from).SetNillableValidUntil(s.until).SetKind("STAFF").SetNamespace("company").
		SetSourceKey("0007").SetValueKey("0007").SetProofRef("proof").SetPersonID(12).SaveX(ctx)
}

// mkUse79 逐段写入工作主号，段间由上一段失效日精确衔接。
func mkUse79(ctx context.Context, db *ent.Client, s span79, identity *ent.HcmPerIdentifier) *ent.HcmPerStaffUse {
	return db.HcmPerStaffUse.Create().SetID(s.id).SetTenantID(1).SetOriginBookID(1).SetRevisionID(4).
		SetCompanyKey("company").SetPersonID(12).SetEmploymentID(31).SetOwnerID(71).
		SetIdentifierID(identity.ID).SetRole("WORK").SetValidFrom(s.from).SetNillableValidUntil(s.until).SaveX(ctx)
}

// closeAt 只执行离职实际截止的工作主号部分，事务边界和正式流程一致。
func (f exitUse79) closeAt(t *testing.T, ctx context.Context, db *ent.Client, day time.Time) error {
	t.Helper()
	tx, err := db.Tx(ctx)
	if err != nil {
		t.Fatal(err)
	}
	a := &approvalTicket{ticket: &ticket{workSession: &workSession{ctx: ctx, Editor: roles.Editor{Tx: tx,
		AccountSnapshot: roles.AccountSnapshot{Now: day}}}, record: &ent.HcmCase{ID: 5, TenantID: 1, BookID: 1},
		row: &ent.HcmRevision{ID: 9, TenantID: 1, BookID: 1}}}
	v := &transferChange{termChange: &termChange{approvalTicket: a, q: perstore.Lookup{Tenant: 1, Book: 1, Day: day}, job: f.job},
		exit: &transferExit{Staff: f.staff}}
	err = v.closeStaffUse(&changeBatch{ticket: a})
	if err != nil {
		// 失败的事务整笔回滚，保留现场供下一断言复核。
		_ = tx.Rollback()
		return err
	}
	return tx.Commit()
}

// TestPER0079ExitJoinedNumber 离职截止只落实际受影响的末段，前一段保持原期间。
func TestPER0079ExitJoinedNumber(t *testing.T) {
	ctx, db := data60(t)
	split := time.Date(2026, 7, 1, 0, 0, 0, 0, time.UTC)
	f := seed79(ctx, db, split)
	day := time.Date(2026, 9, 15, 0, 0, 0, 0, time.UTC)
	if err := f.closeAt(t, ctx, db, day); err != nil {
		t.Fatal("相接主号离职", err)
	}
	first, tail := db.HcmPerStaffUse.GetX(ctx, f.first.ID), db.HcmPerStaffUse.GetX(ctx, f.tail.ID)
	if first.ValidUntil == nil || !first.ValidUntil.Equal(split) || !first.ValidFrom.Equal(f.first.ValidFrom) {
		t.Fatal("历史段被改写")
	}
	if tail.ValidUntil == nil || !tail.ValidUntil.Equal(day) {
		t.Fatal("末段未按实际截止")
	}
}

// TestPER0079ExitJoinedGap 主号链出现空档时仍拒绝，不能靠放过缺口让离职通过。
func TestPER0079ExitJoinedGap(t *testing.T) {
	ctx, db := data60(t)
	split := time.Date(2026, 7, 1, 0, 0, 0, 0, time.UTC)
	f := seed79(ctx, db, split)
	db.HcmPerStaffUse.UpdateOneID(f.tail.ID).SetValidFrom(split.AddDate(0, 0, 1)).ExecX(ctx)
	day := time.Date(2026, 9, 15, 0, 0, 0, 0, time.UTC)
	if err := f.closeAt(t, ctx, db, day); err == nil {
		t.Fatal("断档主号仍能离职")
	}
}
