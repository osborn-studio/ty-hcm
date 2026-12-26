// 入职开户只关联同企业、同代次且已核实的本人单据。
package data

import (
	"context"

	"go-wind-admin/app/admin/service/internal/accountwrite"
	"go-wind-admin/app/admin/service/internal/data/ent"
	epoch "go-wind-admin/app/admin/service/internal/data/ent/hcmaccountepoch"
	entry "go-wind-admin/app/admin/service/internal/data/ent/hcmperentryaccess"
	reg "go-wind-admin/app/admin/service/internal/data/ent/hcmperregistration"
)

// pendingEntries 一次锁定全部未失效关联，歧义时不签发。
func (a Activation) pendingEntries(ctx context.Context, tx *ent.Tx) ([]*ent.HcmPerEntryAccess, error) {
	rows, err := tx.HcmPerEntryAccess.Query().Where(entry.TenantID(int64(a.Tenant)), entry.UserID(int64(a.User)),
		entry.StateNEQ("INVALID")).Order(ent.Asc(entry.FieldID)).ForUpdate().All(ctx)
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, accountwrite.ErrForbidden
	}
	// 关联不得跨成员、代次或主体。
	ids := make([]int64, 0, len(rows))
	for _, r := range rows {
		if r.Epoch != a.Epoch || !r.Dedicated || r.BindingID != nil || r.State != "PENDING" || rows[0].MemberID != r.MemberID ||
			r.ExpiresAt != nil && !a.At.Before(*r.ExpiresAt) {
			return nil, accountwrite.ErrForbidden
		}
		ids = append(ids, r.RegistrationID)
	}
	return rows, a.verifySubjects(ctx, tx, rows, ids)
}

// verifySubjects 由原登记验证每张单属同一个已核主体。
func (a Activation) verifySubjects(ctx context.Context, tx *ent.Tx, rows []*ent.HcmPerEntryAccess, ids []int64) error {
	list, err := tx.HcmPerRegistration.Query().Where(reg.IDIn(ids...), reg.TenantID(int64(a.Tenant)), reg.SubjectKey(a.Subject),
		reg.State("ACCEPTED"), reg.VerifiedRefNotNil(), reg.CaseIDNotNil()).Order(ent.Asc(reg.FieldID)).ForUpdate().All(ctx)
	if err != nil {
		return err
	}
	cases := make(map[int64]*ent.HcmPerRegistration, len(list))
	for _, r := range list {
		cases[r.ID] = r
	}
	// 逐单比对原登记及账套，不逐笔查库。
	for _, e := range rows {
		r := cases[e.RegistrationID]
		if r == nil || *r.CaseID != e.CaseID || r.IssueBookID != e.BookID {
			return accountwrite.ErrForbidden
		}
	}
	return nil
}

// bind 首次确认平台身份，推进整账号代次，原入口不再可用。
func (l activationLock) bind(ctx context.Context, tx *ent.Tx) error {
	b, err := tx.HcmPersonBinding.Create().SetUserID(int64(l.User)).SetPersonKey(l.Subject).SetBoundAt(l.At).SetEvidenceRef(l.Proof).Save(ctx)
	if err != nil {
		return err
	}
	err = tx.HcmAccountEpoch.UpdateOneID(int64(l.User)).Where(epoch.Version(l.Epoch)).SetInvalidatedAt(l.At).AddVersion(1).Exec(ctx)
	if err != nil {
		return err
	}
	// 统一关闭旧版并批量建立新版。
	return l.rotateEntries(ctx, tx, b.ID)
}

// rotateEntries 当前入口唯一索引要求先收后开，同事务失败整体回滚。
func (l activationLock) rotateEntries(ctx context.Context, tx *ent.Tx, binding int64) error {
	n, err := tx.HcmPerEntryAccess.Update().Where(entry.TenantID(int64(l.Tenant)), entry.UserID(int64(l.User)),
		entry.Epoch(l.Epoch), entry.State("PENDING")).SetState("INVALID").AddVersion(1).Save(ctx)
	if err != nil {
		return err
	}
	if n != len(l.entries) {
		return accountwrite.ErrConflict
	}
	next := make([]*ent.HcmPerEntryAccessCreate, 0, n)
	// 保留每一单自己的原截止。
	for _, r := range l.entries {
		next = append(next, tx.HcmPerEntryAccess.Create().SetTenantID(r.TenantID).SetBookID(r.BookID).SetCaseID(r.CaseID).
			SetRegistrationID(r.RegistrationID).SetUserID(r.UserID).SetMemberID(r.MemberID).SetBindingID(binding).
			SetEpoch(l.Epoch+1).SetDedicated(true).SetState("WRITABLE").SetNillableExpiresAt(r.ExpiresAt))
	}
	return tx.HcmPerEntryAccess.CreateBulk(next...).Exec(ctx)
}
