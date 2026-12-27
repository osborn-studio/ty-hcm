// 锁内离职安排核查只从原单、具体雇佣、在用截止和原批准取得事实。
package perstore

import (
	"context"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	x "go-wind-admin/app/admin/service/internal/data/ent/hcmexecution"
	j "go-wind-admin/app/admin/service/internal/data/ent/hcmperemployment"
	c "go-wind-admin/app/admin/service/internal/data/ent/hcmperexitcurrent"
	r "go-wind-admin/app/admin/service/internal/data/ent/hcmrevision"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/flowstore"
	"go-wind-admin/app/admin/service/internal/roles"
)

// ExitPage 从上一次签署读取的有效安排和截止版本，不接受另选工作。
type ExitPage struct {
	ID      int64  // 安排号
	Version int64  // 有效版本
	Epoch   int64  // 截止代
	State   string // 待确认或已确认
}

// LockedExit 当次同一事务的查证结果，不能替代后续的核权和查验。
type LockedExit struct {
	job       *ent.HcmPerEmployment  // 具体工作
	cut       *ent.HcmPerExitCurrent // 在用安排
	revision  *ent.HcmRevision       // 原批准依据
	execution *ent.HcmExecution      // 对应的实际执行
	person    string                 // 原单的人员根
}

// exitEmployment 以锁内原单限定本人和雇主，不能用同人的另一份工作补齐空引用。
func exitEmployment(ctx context.Context, tx *ent.Tx, d *ent.HcmPerDocket) (*ent.HcmPerEmployment, error) {
	if tx == nil || d == nil || d.Kind != "EXIT" || d.EmploymentID == nil || d.PersonID == nil {
		return nil, roles.ErrConflict
	}
	job, err := tx.HcmPerEmployment.Query().Where(j.TenantID(d.TenantID), j.ID(*d.EmploymentID), j.PersonID(*d.PersonID), j.EmployerKey(d.CompanyKey)).ForUpdate().Only(ctx)
	if err != nil {
		return nil, exitReadError(err)
	}
	return job, nil
}

// Load 调用前先按原单核实企业和完整关联账号。已关闭的旧版不能凭相同日期复用。
func (q ExitPage) Load(ctx context.Context, tx *ent.Tx, d *ent.HcmPerDocket) (*LockedExit, error) {
	if q.ID <= 0 || q.Epoch < 1 || q.Version < 1 {
		return nil, roles.ErrConflict
	}
	if q.State != "PENDING" && q.State != "CONFIRMED" {
		return nil, roles.ErrConflict
	}
	job, err := exitEmployment(ctx, tx, d)
	if err != nil {
		return nil, err
	}
	// 在同一工作的当前代核对截止及停权，不借同人的另一份工作。
	cut, err := tx.HcmPerExitCurrent.Query().Where(c.TenantID(d.TenantID), c.BookID(d.BookID), c.EmploymentID(job.ID), c.RevisionID(d.RevisionID),
		c.ID(q.ID), c.Version(q.Version), c.CutoffEpoch(q.Epoch), c.State(q.State), c.ClosedAtIsNil()).ForUpdate().Only(ctx)
	if err != nil {
		return nil, exitReadError(err)
	}
	v := &LockedExit{job: job, cut: cut, person: d.SubjectKey}
	if err = v.approval(ctx, tx, d); err != nil {
		return nil, err
	}
	return v, nil
}

// approval 指令和截止分别由原批准、最新安排约束，不因后续改期改写原受理。
func (v *LockedExit) approval(ctx context.Context, tx *ent.Tx, d *ent.HcmPerDocket) error {
	rev, err := tx.HcmRevision.Query().Where(r.TenantID(d.TenantID), r.BookID(d.BookID), r.CaseID(d.CaseID), r.ID(d.RevisionID),
		r.FormKey("exit"), r.ApprovalState("APPROVED"), r.AcceptNoNotNil()).ForShare().Only(ctx)
	if err != nil {
		return exitReadError(err)
	}
	// 另立安排可能由另一张批准修订产生，该批准必须确实存在。
	if v.cut.ApprovalID != rev.ID {
		if _, err = tx.HcmRevision.Query().Where(r.TenantID(d.TenantID), r.BookID(d.BookID), r.ID(v.cut.ApprovalID), r.ApprovalState("APPROVED")).ForShare().OnlyID(ctx); err != nil {
			return exitReadError(err)
		}
	}
	e, err := tx.HcmExecution.Query().Where(x.TenantID(d.TenantID), x.BookID(d.BookID), x.RevisionID(rev.ID), x.HandlerCode("PER_TERM")).ForUpdate().Only(ctx)
	if err != nil {
		return exitReadError(err)
	}
	// 截止前可核实或改期，已确认必须有实际收权凭据。
	if v.cut.State == "CONFIRMED" && v.cut.CutAt == nil || e.InitiatorBindingID != v.cut.SubmitBindingID || e.State == "TERMINATED" || (v.cut.State == "CONFIRMED") != (e.State == "APPLIED") {
		return roles.ErrConflict
	}
	v.execution, v.revision = e, rev
	return nil
}

// exitReadError 过期请求与不唯一安排均不返回任何部分结果，数据库可重试错误保留。
func exitReadError(err error) error {
	if ent.IsNotFound(err) || ent.IsNotSingular(err) {
		return roles.ErrConflict
	}
	return err
}

// source 验证当前安排、截止代、人员及工作没有被替代或换版。
func (v *LockedExit) source(s exitSource) (flow.Execution, error) {
	a, c := s.arrangement, v.cut
	if c.RevisionID != a.RevisionID || c.CutoffEpoch != a.CutoffEpoch || c.State != a.State || c.LastDay.Format(time.DateOnly) != a.LastDay || c.SubmitBindingID != a.SubmitBindingID {
		return flow.Execution{}, roles.ErrConflict
	}
	if c.TenantID != int64(a.Tenant) || v.job.EmploymentNo != a.Employment || v.job.EmployerKey != s.company || v.person != s.employee || s.submitter.BindingID != a.SubmitBindingID {
		return flow.Execution{}, roles.ErrConflict
	}
	e, err := flowstore.Read(v.execution, s.submitter.PersonKey)
	if err != nil || e.Identity != s.effect {
		return flow.Execution{}, roles.ErrConflict
	}
	return e, nil
}

// confirmation 已实际收权并核对相同截止后，复用工作段及实占判定。
func (v *LockedExit) confirmation(q exitConfirmation, f exitConfirmationView) (exitConfirmationPlan, error) {
	e, err := v.source(q.source)
	if err != nil || v.cut.State != "PENDING" || v.cut.CutAt == nil || !v.cut.CutAt.Equal(f.cut.at) || e.Version != q.version {
		return exitConfirmationPlan{}, roles.ErrConflict
	}
	status, err := q.source.arrangement.At(f.duty.at)
	if err != nil || f.cut.at.Before(status.Cutoff) {
		return exitConfirmationPlan{}, roles.ErrConflict
	}
	// 经另审改期后，仅用当前截止做派发日期校验。旧指令仍按原批准保留。
	if v.cut.ApprovalID > 0 && v.cut.ApprovalID != v.cut.RevisionID {
		e.DueAt = status.Cutoff
	}
	f.execution = e
	return q.plan(f)
}

// correction 只在同一已完成执行及冻结受理下交给更正判定，不另行确定审批步数。
func (v *LockedExit) correction(q exitCorrection, f exitRestoreView) exitRestoreDecision {
	_, err := v.source(q.original.source)
	k := q.original.issue
	if err != nil || v.cut.State != "CONFIRMED" || v.revision.AcceptNo == nil || *v.revision.AcceptNo != k.acceptance || k.caseID != v.revision.CaseID ||
		k.revisionID != v.revision.ID || k.executionID != v.execution.ID || v.execution.ReceiptKey == nil || *v.execution.ReceiptKey != q.original.receipt {
		return exitRestoreDecision{action: "REJECT"}
	}
	return q.decide(f)
}
