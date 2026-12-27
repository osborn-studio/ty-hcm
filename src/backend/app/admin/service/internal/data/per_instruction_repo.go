// 改期落实只在原执行上封旧代、立新代，改期执行、新有效日和依据由已批准事务给出。
package data

import (
	"context"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmexecution"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperinstruction"
	"go-wind-admin/app/admin/service/internal/flow"
)

// InstructionSwitch 由改期落实事务在已锁原执行上构造，不从请求直接反序列化。
type InstructionSwitch struct {
	Tenant    int64     // 企业
	Book      int64     // 办理账套
	Execution int64     // 原入职执行
	Amend     int64     // 已批准并落实的改期执行
	Day       time.Time // 新有效日，公司当地自然日
	Basis     string    // 本次改期依据摘要
	At        time.Time // 事务内业务时刻，留空取服务器时刻
}

// valid 只接受同账套的已核编号、非空日期和完整依据摘要。
func (s InstructionSwitch) valid() bool {
	return s.Tenant > 0 && s.Book > 0 && s.Execution > 0 && s.Amend > 0 && s.Amend != s.Execution && !s.Day.IsZero() && len(s.Basis) == 64
}

// at 显式时刻优先，未给时按服务器时刻封代，不使用调用方可控的旧时间。
func (s InstructionSwitch) at() time.Time {
	if s.At.IsZero() {
		return time.Now().UTC()
	}
	return s.At
}

// SwitchInstruction 同事务核对原执行与改期执行后封旧代并立新代，重复提交回读同一代。
func SwitchInstruction(ctx context.Context, tx *ent.Tx, s InstructionSwitch) (*ent.HcmPerInstruction, error) {
	if tx == nil || !s.valid() {
		return nil, flow.ErrInvalid
	}
	entry, err := s.lockExecution(ctx, tx, s.Execution)
	if err != nil {
		return nil, err
	}
	// 改期执行必须已批准且分属另一条修订。
	if err = s.checkAmend(ctx, tx, entry); err != nil {
		return nil, err
	}
	open, err := s.openInstruction(ctx, tx)
	if err != nil {
		return nil, err
	}
	return s.switchFromOpen(ctx, tx, entry, open)
}

// switchFromOpen 同一改期重放按原代回读，改日视为篡改；另一笔改期在其前一代之上再立一代。
func (s InstructionSwitch) switchFromOpen(ctx context.Context, tx *ent.Tx, entry *ent.HcmExecution, open *ent.HcmPerInstruction) (*ent.HcmPerInstruction, error) {
	if open.AmendID != nil && *open.AmendID == s.Amend {
		if open.EffectiveDay.Equal(s.Day) {
			return open, nil
		}
		return nil, flow.ErrConflict
	}
	if err := s.rebindCheck(ctx, tx); err != nil {
		return nil, err
	}
	return s.switchOpen(ctx, tx, entry, open)
}

// lockExecution 原执行须可继续办理，已生效或已终止的不能再切代。
func (s InstructionSwitch) lockExecution(ctx context.Context, tx *ent.Tx, id int64) (*ent.HcmExecution, error) {
	row, err := tx.HcmExecution.Query().Where(hcmexecution.TenantID(s.Tenant), hcmexecution.BookID(s.Book), hcmexecution.ID(id)).ForUpdate().Only(ctx)
	if ent.IsNotFound(err) {
		return nil, flow.ErrConflict
	}
	if err != nil {
		return nil, err
	}
	if row.State != "READY" && row.State != "BLOCKED" {
		return nil, flow.ErrConflict
	}
	return row, nil
}

// checkAmend 改期执行必须已批准且与原执行分属两条修订，不能借用原执行的修订。
func (s InstructionSwitch) checkAmend(ctx context.Context, tx *ent.Tx, entry *ent.HcmExecution) error {
	amend, err := s.lockExecution(ctx, tx, s.Amend)
	if err != nil {
		return err
	}
	if amend.RevisionID == entry.RevisionID {
		return flow.ErrConflict
	}
	return nil
}

// openInstruction 每执行至多一条未封代，缺失或多条均不能决定新代。
func (s InstructionSwitch) openInstruction(ctx context.Context, tx *ent.Tx) (*ent.HcmPerInstruction, error) {
	row, err := tx.HcmPerInstruction.Query().Where(hcmperinstruction.TenantID(s.Tenant), hcmperinstruction.BookID(s.Book),
		hcmperinstruction.ExecutionID(s.Execution), hcmperinstruction.SealedAtIsNil()).ForUpdate().Only(ctx)
	if ent.IsNotFound(err) || ent.IsNotSingular(err) {
		return nil, flow.ErrConflict
	}
	return row, err
}

// rebindCheck 该改期执行只能绑定一代，历史已封代也不得再改。
func (s InstructionSwitch) rebindCheck(ctx context.Context, tx *ent.Tx) error {
	n, err := tx.HcmPerInstruction.Query().Where(hcmperinstruction.TenantID(s.Tenant), hcmperinstruction.BookID(s.Book),
		hcmperinstruction.AmendID(s.Amend)).Count(ctx)
	if err != nil {
		return err
	}
	if n != 0 {
		return flow.ErrConflict
	}
	return nil
}

// switchOpen 先按版本封住旧代，再立下一代并带走原冻结输入，避免两代同时驱动执行。
func (s InstructionSwitch) switchOpen(ctx context.Context, tx *ent.Tx, entry *ent.HcmExecution, open *ent.HcmPerInstruction) (*ent.HcmPerInstruction, error) {
	at := s.at()
	sealed, err := tx.HcmPerInstruction.Update().Where(hcmperinstruction.ID(open.ID), hcmperinstruction.Version(open.Version),
		hcmperinstruction.SealedAtIsNil()).SetSealedAt(at).SetUpdatedAt(at).AddVersion(1).Save(ctx)
	if err != nil || sealed != 1 {
		return nil, flow.ErrConflict
	}
	return tx.HcmPerInstruction.Create().SetTenantID(s.Tenant).SetBookID(s.Book).SetExecutionID(s.Execution).
		SetGeneration(open.Generation + 1).SetAmendID(s.Amend).SetEffectiveDay(s.Day).SetDueAt(entry.DueAt).
		SetInputDigest(entry.InputDigest).SetBasisDigest(s.Basis).SetCreatedAt(at).SetUpdatedAt(at).Save(ctx)
}

// InstructionAmendQuery 按企业账套和已落实改期执行回读指令代。
type InstructionAmendQuery struct {
	Tenant int64 // 企业
	Book   int64 // 账套
	Amend  int64 // 已落实的改期执行
}

// ReadInstructionByAmend 按已落实的改期执行回读指令代，未知改期不得返回其他代。
func ReadInstructionByAmend(ctx context.Context, db *ent.Client, q InstructionAmendQuery) (*ent.HcmPerInstruction, error) {
	row, err := db.HcmPerInstruction.Query().Where(hcmperinstruction.TenantID(q.Tenant), hcmperinstruction.BookID(q.Book),
		hcmperinstruction.AmendID(q.Amend)).Only(ctx)
	if ent.IsNotFound(err) || ent.IsNotSingular(err) {
		return nil, flow.ErrConflict
	}
	return row, err
}
