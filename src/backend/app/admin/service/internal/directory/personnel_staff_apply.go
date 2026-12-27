// 只在登记原单已提交的本地执行尝试中发号。回查不能领取新号。
package directory

import (
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	h "go-wind-admin/app/admin/service/internal/data/ent/hcmpernumberhold"
	o "go-wind-admin/app/admin/service/internal/data/ent/hcmperstaffowner"
)

// applyNumber 旧号沿用和新号实发均以实际雇主为准，发生碰撞只提交冻结和受阻。
func (t *entryExecution) applyNumber() (bool, error) {
	q, err := t.staffOrder()
	if err != nil || q == nil {
		return false, numberError(err)
	}
	x := t.receivingWork()
	if x == nil || x.rows.Company != q.Lookup.Company || !x.sameEmployee(t.registered.Docket) {
		return false, ErrConflict
	}
	v, err := t.takeNumber(*q)
	if err != nil || v.Frozen {
		return v.Frozen, numberError(err)
	}
	// 原草稿上的旧展示值没有发号效力。
	x.rows.StaffNo, x.staffOwner = v.Number, v.OwnerID
	return false, nil
}

// receivingWork 调入仅使用接收公司经重新核准的实际工作。
func (t *entryExecution) receivingWork() *localEntry {
	if t.term != nil && t.term.transfer != nil {
		return t.term.transfer.next
	}
	return t.local
}

// sameEmployee 查重、接收工作和原单登记必须指向同一人，不允许另建新人。
func (x *localEntry) sameEmployee(row *ent.HcmPerDocket) bool {
	id := x.rows.PersonID
	if x.person != nil {
		id = x.person.ID
	}
	return row.PersonID == nil && id == 0 || row.PersonID != nil && *row.PersonID == id
}

// takeNumber 新号必须已经有本次受理的有效预留，旧号不得临时替换先前的预留。
func (t *entryExecution) takeNumber(q data.NumberRequest) (data.NumberOutcome, error) {
	no, err := q.Lookup.Resolve()
	if err != nil {
		return data.NumberOutcome{}, err
	}
	if no == "" {
		x := data.NumberExecution{Request: q, ApprovedRoot: t.registered.Docket.SubjectKey, Proof: t.revisionRef(), Phase: "EXECUTING"}
		return data.IssueNumber(t.ctx, t.Tx, x)
	}
	// 沿用旧号前确认本次没有多扣新额度。
	live, err := t.Tx.HcmPerNumberHold.Query().Where(h.TenantID(q.Lookup.TenantID), h.CaseID(q.CaseID), h.RevisionID(q.Revision), h.EndedAtIsNil()).Exist(t.ctx)
	if err != nil {
		return data.NumberOutcome{}, err
	}
	if live {
		return data.NumberOutcome{}, ErrConflict
	}
	return t.reuseNumber(q)
}

// reuseNumber 在锁内重新核准历史归属，实际用途仍指向首位号主。
func (t *entryExecution) reuseNumber(q data.NumberRequest) (data.NumberOutcome, error) {
	old, err := data.ReserveNumber(t.ctx, t.Tx, q)
	if err != nil {
		return data.NumberOutcome{}, err
	}
	id, err := t.Tx.HcmPerStaffOwner.Query().Where(o.TenantID(q.Lookup.TenantID), o.CompanyKey(q.Lookup.Company), o.StaffNo(old.Reuse)).ForShare().OnlyID(t.ctx)
	return data.NumberOutcome{Number: old.Reuse, OwnerID: id}, err
}

// bindEmployee 新人建档与原单收口在同一执行事务，旧人不得改指其他档案。
func (x *localEntry) bindEmployee(p *ent.HcmPerPerson) error {
	if x.staffOwner == 0 {
		return nil
	}
	row := x.registered.Docket
	if row.SubjectKey != p.PersonKey || row.PersonID != nil && *row.PersonID != p.ID {
		return ErrConflict
	}
	if row.PersonID != nil {
		return nil
	}
	return x.Tx.HcmPerDocket.UpdateOne(row).Where(d.TenantID(p.TenantID), d.RevisionID(x.row.ID), d.PersonIDIsNil(), d.Version(row.Version+1),
		d.Stage("APPLIED"), d.OwnerEpoch(row.OwnerEpoch)).SetPersonID(p.ID).AddVersion(1).SetUpdatedAt(x.Now).Exec(x.ctx)
}
