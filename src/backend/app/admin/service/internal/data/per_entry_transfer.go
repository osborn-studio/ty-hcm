// 已核实撞旧档时，只把原单交回获准账号，收回误开的专号，不能平移历史权限。
package data

import (
	"context"

	"go-wind-admin/app/admin/service/internal/accountwrite"
	"go-wind-admin/app/admin/service/internal/data/ent"
	entry "go-wind-admin/app/admin/service/internal/data/ent/hcmperentryaccess"
	reg "go-wind-admin/app/admin/service/internal/data/ent/hcmperregistration"
	binding "go-wind-admin/app/admin/service/internal/data/ent/hcmpersonbinding"
)

// EntryTransfer 平台核实双方证件和历史绑定后，由持有两账号锁的办理事务提供。
type EntryTransfer struct {
	paused              bool              // 已经执行过保护停用，不能重复推进代次
	Original            EntryRegistration // 含复核依据、正确本人和原账号
	Previous            EntryExpiry       // 误开专号的唯一入口
	RegistrationVersion int64             // 原登记版本
	PreviousSubject     string            // 误开时的登记主体
}

// TransferEntry 只处理已复核且误开专号没有其他用途的情形，错误须整体回滚。
func TransferEntry(ctx context.Context, tx *ent.Tx, k EntryTransfer) error {
	if !k.valid() {
		return accountwrite.ErrInvalid
	}
	r, err := k.previousEntry(ctx, tx)
	if err != nil {
		return err
	}
	if !r.Dedicated || r.BookID != k.Original.Book || r.CaseID != k.Original.Case || r.State != "PENDING" && r.State != "WRITABLE" {
		return accountwrite.ErrConflict
	}
	// 重验原单和当前绑定，撤销后才交给核定账号。
	if err = k.Original.checkCase(ctx, tx); err != nil {
		return err
	}
	if err = k.workStatus(ctx, tx); err != nil {
		return err
	}
	if err = k.retire(ctx, tx, r); err != nil {
		return err
	}
	return k.reassign(ctx, tx, r)
}

// TransferPausedEntry 已按统一顺序锁定双方账号和原单，只允许已提交的保护停用进入此分支。
func TransferPausedEntry(ctx context.Context, tx *ent.Tx, k EntryTransfer) error {
	k.paused = true
	return TransferEntry(ctx, tx, k)
}

// previousEntry 复核时在保护停用后的代次校验专号，内部一次性移交仍校验原代次。
func (k EntryTransfer) previousEntry(ctx context.Context, tx *ent.Tx) (*ent.HcmPerEntryAccess, error) {
	if k.paused {
		return k.Previous.PausedEntry(ctx, tx, k.PreviousSubject)
	}
	_, row, err := k.Previous.lock(ctx, tx)
	return row, err
}

// valid 误开专号不能带其他工作，不能以同账号复核代替归属核实。
func (k EntryTransfer) valid() bool {
	a, b := k.Original, k.Previous
	return a.valid() && a.Owner != nil && a.Tenant == b.Tenant && a.Command == b.Command && a.At.Equal(b.At) &&
		a.Owner.User != b.User && k.RegistrationVersion > 0 && k.PreviousSubject != ""
}

// retire 保留专号、旧绑定、原单和命令历史，注销代次。其他在用入口必须另行整组核实。
func (k EntryTransfer) retire(ctx context.Context, tx *ent.Tx, r *ent.HcmPerEntryAccess) error {
	other, err := tx.HcmPerEntryAccess.Query().Where(entry.UserID(r.UserID), entry.IDNEQ(r.ID), entry.StateNEQ("INVALID")).ForUpdate().All(ctx)
	if err != nil {
		return err
	}
	if len(other) > 0 {
		return accountwrite.ErrConflict
	}
	// 收回原绑定和该单入口后才能停用。
	if err = k.endBinding(ctx, tx, r); err != nil {
		return err
	}
	err = tx.HcmPerEntryAccess.UpdateOne(r).Where(entry.Version(r.Version)).SetState("INVALID").AddVersion(1).Exec(ctx)
	if err != nil {
		return err
	}
	// 保护阶段已收回凭据和会话，最终只关闭旧关联。
	if k.paused {
		return nil
	}
	// 误开号不能凭离职或专号到期来源自动复开。
	return k.Previous.disable(ctx, tx, uint32(r.MemberID))
}

// endBinding 只能关闭误开户本次激活对应的待核人员关联，不能碰其他主体。
func (k EntryTransfer) endBinding(ctx context.Context, tx *ent.Tx, r *ent.HcmPerEntryAccess) error {
	row, err := k.previousBinding(ctx, tx, r)
	if err != nil || row == nil {
		return err
	}
	return tx.HcmPersonBinding.UpdateOne(row).Where(binding.EndedAtIsNil(), binding.Version(row.Version)).
		SetEndedAt(k.Previous.At).AddVersion(1).Exec(ctx)
}

// reassign 不重建登记或原单，仅在已核的原版上替换本人依据和入口。
func (k EntryTransfer) reassign(ctx context.Context, tx *ent.Tx, r *ent.HcmPerEntryAccess) error {
	a := k.Original
	row, err := tx.HcmPerRegistration.UpdateOneID(r.RegistrationID).Where(reg.TenantID(r.TenantID), reg.IssueBookID(r.BookID),
		reg.Version(k.RegistrationVersion), reg.CaseID(r.CaseID), reg.RegKey(a.Key), reg.SubjectKey(k.PreviousSubject), reg.StateIn("ACCEPTED", "VERIFIED"),
		reg.CompanyKey(a.Company), reg.ScopeDigest(a.ScopeDigest), reg.BodyDigest(a.BodyDigest)).
		SetState("VERIFIED").SetSubjectKey(a.Subject).SetVerifiedRef(a.VerifiedRef).AddVersion(1).Save(ctx)
	if err != nil {
		return err
	}
	// 关联正式档案前先建立核准账号的入口，任一环节失败都回滚。
	if err = a.attach(ctx, tx, row); err != nil {
		return err
	}
	revision, err := a.currentRevision(ctx, tx)
	if err != nil {
		return err
	}
	if err = k.transferForm(ctx, tx, revision, r); err != nil {
		return err
	}
	return a.associate(ctx, tx, row, revision)
}

// previousBinding 暂停和最终停用均严格核实原登记的当前唯一绑定。
func (k EntryTransfer) previousBinding(ctx context.Context, tx *ent.Tx, r *ent.HcmPerEntryAccess) (*ent.HcmPersonBinding, error) {
	rows, err := tx.HcmPersonBinding.Query().Where(binding.UserID(r.UserID), binding.EndedAtIsNil()).ForUpdate().All(ctx)
	if err != nil {
		return nil, err
	}
	if r.State == "PENDING" && r.BindingID == nil && len(rows) == 0 {
		return nil, nil
	}
	if len(rows) != 1 || r.BindingID == nil || rows[0].ID != *r.BindingID || rows[0].PersonKey != k.PreviousSubject ||
		rows[0].BoundAt.After(k.Previous.At) {
		return nil, accountwrite.ErrConflict
	}
	return rows[0], nil
}
