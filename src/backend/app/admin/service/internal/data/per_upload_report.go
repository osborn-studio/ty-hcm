// 各模板先按自己的字典生成清单，再在同一上传事务内登记临时用途和密文。
package data

import (
	"bytes"
	"context"
	"fmt"
	"maps"

	"go-wind-admin/app/admin/service/internal/data/ent"
	batch "go-wind-admin/app/admin/service/internal/data/ent/hcmperbatch"
	u "go-wind-admin/app/admin/service/internal/data/ent/hcmperretention"
	s "go-wind-admin/app/admin/service/internal/data/ent/hcmpersecret"
	up "go-wind-admin/app/admin/service/internal/data/ent/hcmperupload"
	"go-wind-admin/app/admin/service/internal/perfile"
)

// reportScope 同一上传的预检报告复用同一键，改错另有尝试号但截止不变。
func reportScope(id int64) string {
	return fmt.Sprintf("import/%d/report", id)
}

// reportOrigin 上传尝试以受理命令为主键。Workbook 已锁行，回调中可能刚刚完成归批。
func (r SecretRepo) reportOrigin(ctx context.Context, tx *ent.Tx, w *secretOrigin) (SecretRef, error) {
	use := w.Use
	if use.Due == nil || use.Case != 0 || use.Person != 0 || use.Scope != reportScope(use.Command) {
		return SecretRef{}, errSecret
	}
	row, err := tx.HcmPerUpload.Query().Where(up.TenantID(use.Tenant), up.BookID(use.Book), up.ID(use.Command),
		up.CommandID(use.Command), up.MemberID(int64(r.Session.MembershipID)), up.ActorKey(use.Subject), up.State("RECEIVING")).Only(ctx)
	if err != nil || use.Due.After(row.Deadline) || !r.reportBatch(ctx, tx, row, use) {
		return SecretRef{}, errSecret
	}
	// 只认原命令已有的唯一报告。封闭、错挂和重复登记均不能当成未处理。
	w.batch = row.BatchID
	prior, err := tx.HcmPerSecret.Query().Where(s.TenantID(use.Tenant), s.CommandID(use.Command), s.Item("REPORT")).Only(ctx)
	if ent.IsNotFound(err) {
		return SecretRef{}, nil
	}
	if err != nil || !r.sameReport(ctx, tx, prior, w.SecretWrite) {
		return SecretRef{}, errSecret
	}
	return reportReference(ctx, tx, prior, row.BatchID)
}

// reportBatch 预检可早于建批，已有归属时逐项核同一收件账套、上传命令、经办与时限。
func (r SecretRepo) reportBatch(ctx context.Context, tx *ent.Tx, row *ent.HcmPerUpload, use SecretUse) bool {
	if row.BatchID == nil {
		return true
	}
	ok, err := tx.HcmPerBatch.Query().Where(batch.ID(*row.BatchID), batch.TenantID(row.TenantID), batch.BookID(row.BookID),
		batch.CommandID(row.CommandID), batch.Kind("IMPORT"), batch.OwnerID(int64(r.Session.UserID)), batch.BindingID(row.BindingID),
		batch.ExpiresAtGTE(*use.Due)).Exist(ctx)
	return err == nil && ok
}

// sameReport 重放只返回本件仍有效且内容一致的原引用，不能靠重试恢复过期、封闭或已经清除的记录。
func (r SecretRepo) sameReport(ctx context.Context, tx *ent.Tx, row *ent.HcmPerSecret, w SecretWrite) bool {
	if row.CaseID != nil || row.PersonID != nil || row.EraseState != "OPEN" || row.EraseEpoch != 0 || row.PurgedAt != nil || row.ObjectKey != nil {
		return false
	}
	use := w.Use
	prior, err := tx.HcmPerRetention.Query().Where(u.TenantID(use.Tenant), u.SecretID(row.ID), u.BookID(use.Book), u.ScopeKey(use.Scope),
		u.SubjectKey(use.Subject), u.CompanyKey(use.Company), u.CaseIDIsNil(), u.State("OPEN"), u.ClosedAtIsNil(), u.DueAtLTE(*use.Due)).Only(ctx)
	if err != nil || !usable(prior) {
		return false
	}
	// 压缩包内各部件顺序可变，必须核对部件名及其实际内容。
	raw, err := r.Keys.verify(row)
	if err != nil {
		return false
	}
	defer clear(raw)
	old, err := perfile.Unpack(raw)
	if err != nil {
		return false
	}
	next, err := perfile.Unpack(w.Plain)
	return err == nil && maps.EqualFunc(old, next, bytes.Equal)
}

// reportReference 首次预检后才建批时只补上已核实的关联，不更改密文和原截止。
func reportReference(ctx context.Context, tx *ent.Tx, row *ent.HcmPerSecret, id *int64) (SecretRef, error) {
	if row.BatchID != nil && (id == nil || *id != *row.BatchID) {
		return SecretRef{}, errSecret
	}
	if id != nil && row.BatchID == nil {
		saved, err := tx.HcmPerSecret.UpdateOne(row).Where(s.TenantID(row.TenantID), s.Version(row.Version), s.BatchIDIsNil(), s.EraseState("OPEN")).
			SetBatchID(*id).AddVersion(1).Save(ctx)
		if err != nil {
			return SecretRef{}, errSecret
		}
		return reference(saved), nil
	}
	return reference(row), nil
}
