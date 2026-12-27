// 拆回以已批准合并的真实生效时间为界，连同两方跨账套的新事实一起复核。
package data

import (
	"context"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	e "go-wind-admin/app/admin/service/internal/data/ent/hcmexecution"
	effect "go-wind-admin/app/admin/service/internal/data/ent/hcmpereffect"
	exitrow "go-wind-admin/app/admin/service/internal/data/ent/hcmperexitcurrent"
	h "go-wind-admin/app/admin/service/internal/data/ent/hcmperresolution"
	r "go-wind-admin/app/admin/service/internal/data/ent/hcmrevision"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
)

// SplitCheck 当前申请和已锁定的原始清单，原合并执行时间不从申请传入。
type SplitCheck struct {
	Case    *ent.HcmCase            // 本次拆回原单
	History []*ent.HcmPerResolution // 逐项反向清单
	PriorID int64                   // 被更正的合并修订
}

// splitHistory 只在人员办理锁内使用一次。
type splitHistory struct {
	SplitCheck
	*ResolutionFacts
	ctx context.Context // 事务上下文
	tx  *ent.Tx         // 已取双方人员锁的事务
	at  time.Time       // 实际合并生效时刻
}

// Unchanged 先校验反向清单及归属，再查合并后的每一类变动。
func (f *ResolutionFacts) Unchanged(ctx context.Context, tx *ent.Tx, q SplitCheck) (bool, error) {
	if q.Case == nil || q.Case.CorrectionOfID == nil || len(q.History) == 0 || q.PriorID <= 0 {
		return false, roles.ErrConflict
	}
	f.BlockingRevision = 0
	s := splitHistory{SplitCheck: q, ResolutionFacts: f, ctx: ctx, tx: tx}
	if err := s.original(); err != nil {
		return false, err
	}
	// 先查双根锁内已有的工作和原单，再读退出及其他指令。
	if s.workChanged() || s.docketChanged() {
		return false, nil
	}
	for _, check := range []func() (bool, error){s.exitChanged, s.executionChanged} {
		changed, err := check()
		if err != nil || changed {
			return false, err
		}
	}
	return true, nil
}

// original 拒绝错单、当前别名来源之外的旧合并和伪造的反向项目。
func (s *splitHistory) original() error {
	a := s.Case
	original, err := s.tx.HcmRevision.Query().Where(r.TenantID(a.TenantID), r.BookID(a.BookID), r.ID(s.PriorID),
		r.CaseID(*a.CorrectionOfID), r.FormKey("resolution"), r.ApprovalState("APPROVED")).ForShare().Exist(s.ctx)
	if err != nil {
		return err
	}
	if !original {
		return roles.ErrConflict
	}
	return s.latestMerge()
}

// latestMerge 仅库中最后一次原归属变更可撤销，不能由输入清单自证。
func (s *splitHistory) latestMerge() error {
	a := s.Case
	rows, err := s.tx.HcmPerResolution.Query().Where(h.TenantID(a.TenantID), h.Kind("MERGE"), h.OldPersonID(s.To.ID)).
		Order(ent.Desc(h.FieldID)).Limit(1).ForShare().All(s.ctx)
	if err != nil {
		return err
	}
	if len(rows) != 1 || rows[0].RevisionID != s.PriorID {
		return roles.ErrConflict
	}
	// 对照原清单的每一项，而非只检查两个档案号。
	prior, err := s.tx.HcmPerResolution.Query().Where(h.TenantID(a.TenantID), h.BookID(a.BookID), h.RevisionID(s.PriorID)).
		Order(ent.Asc(h.FieldOrdinal)).ForShare().All(s.ctx)
	if err != nil {
		return err
	}
	if err = perstore.CheckResolutionHistory(s.History, prior); err != nil {
		return err
	}
	return s.applied()
}

// applied 只有已办成且有回执的原合并才有可拆回的起算点。
func (s *splitHistory) applied() error {
	a := s.Case
	row, err := s.tx.HcmExecution.Query().Where(e.TenantID(a.TenantID), e.BookID(a.BookID), e.RevisionID(s.PriorID),
		e.State("APPLIED"), e.ReceiptKeyNotNil(), e.FinishedAtNotNil()).ForShare().Only(s.ctx)
	if ent.IsNotFound(err) {
		return roles.ErrConflict
	}
	if err != nil {
		return err
	}
	s.at = *row.FinishedAt
	return nil
}

// workChanged 按实际写入时间识别补录、跨店调任、换岗、再入职、退出及新交接。
func (s *splitHistory) workChanged() bool {
	for _, j := range s.Jobs {
		if j.CreatedAt.After(s.at) || j.UpdatedAt.After(s.at) {
			return s.blocked(j.RevisionID)
		}
	}
	for _, seg := range s.Segments {
		if seg.CreatedAt.After(s.at) || seg.UpdatedAt.After(s.at) {
			return s.blocked(seg.RevisionID)
		}
	}
	// 原合并本身产生的更正交接不算后续新业务。
	for _, x := range s.Handoffs {
		if x.RevisionID == s.PriorID && x.Kind == "CORRECTION" {
			continue
		}
		if x.CreatedAt.After(s.at) || x.UpdatedAt.After(s.at) {
			return s.blocked(x.RevisionID)
		}
	}
	return false
}

// blocked 保留触发判断的修订号，避免事后按最新一单猜测来源。
func (s *splitHistory) blocked(revision int64) bool {
	s.BlockingRevision = revision
	return true
}

// docketChanged 当前在办冲突由双方现况核实。取消或终止的稿件不以最后更新时间冒充生效。
func (s *splitHistory) docketChanged() bool {
	for _, d := range s.Dockets {
		if d.CaseID == s.Case.ID || d.RevisionID == s.PriorID || d.Stage != "COMPLETED" && d.Stage != "APPLIED" {
			continue
		}
		switch d.Kind {
		case "ENTRY", "MOVE", "TRANSFER", "SECONDMENT", "TERM", "EXIT":
			if d.CreatedAt.After(s.at) || d.UpdatedAt.After(s.at) {
				return s.blocked(d.RevisionID)
			}
		}
	}
	return false
}

// exitChanged 退出交接生成时工作可能尚未关停，不能仅看工作终止日。
func (s *splitHistory) exitChanged() (bool, error) {
	ids := make([]int64, 0, len(s.Jobs))
	for _, j := range s.Jobs {
		ids = append(ids, j.ID)
	}
	row, err := s.tx.HcmPerExitCurrent.Query().Where(exitrow.TenantID(s.Case.TenantID), exitrow.EmploymentIDIn(ids...),
		exitrow.Or(exitrow.CreatedAtGT(s.at), exitrow.UpdatedAtGT(s.at))).Order(exitrow.ByID()).First(s.ctx)
	if ent.IsNotFound(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return s.blocked(row.RevisionID), nil
}

// relatedRevisions 兼顾按人和按工作办理的各账套修订，避免漏掉旧单后执行。
func (s *splitHistory) relatedRevisions() ([]int64, error) {
	var cases, ids []int64
	for _, d := range s.Dockets {
		cases = append(cases, d.CaseID)
	}
	for _, j := range s.Jobs {
		ids = append(ids, j.RevisionID)
	}
	for _, x := range s.Segments {
		ids = append(ids, x.RevisionID)
	}
	for _, x := range s.Handoffs {
		ids = append(ids, x.RevisionID)
	}
	// 单号与修订号均不代表生效先后，先取全量引用再按执行时刻过滤。
	return s.tx.HcmRevision.Query().Where(r.TenantID(s.Case.TenantID), r.CaseIDNEQ(s.Case.ID), r.IDNEQ(s.PriorID),
		r.Or(r.SubjectKeyIn(s.From.PersonKey, s.To.PersonKey), r.CaseIDIn(cases...), r.IDIn(ids...))).IDs(s.ctx)
}

// executionChanged 待执行和执行结果未明也不能放行，另查已采用的来源记录。
func (s *splitHistory) executionChanged() (bool, error) {
	ids, err := s.relatedRevisions()
	if err != nil || len(ids) == 0 {
		return false, err
	}
	tenant := s.Case.TenantID
	row, err := s.tx.HcmExecution.Query().Where(e.TenantID(tenant), e.RevisionIDIn(ids...),
		e.Or(e.StateIn("READY", "CHECKING", "BLOCKED"), e.And(e.State("APPLIED"), e.FinishedAtGT(s.at)))).Order(e.ByID()).First(s.ctx)
	if err == nil {
		return s.blocked(row.RevisionID), nil
	}
	if !ent.IsNotFound(err) {
		return false, err
	}
	return s.effectChanged(tenant, ids)
}

// effectChanged 采用记录独立于原单终态，回查已生效事实不能只看原单更新时间。
func (s *splitHistory) effectChanged(tenant int64, ids []int64) (bool, error) {
	applied, err := s.tx.HcmPerEffect.Query().Where(effect.TenantID(tenant), effect.RevisionIDIn(ids...), effect.AppliedAtGT(s.at)).Order(effect.ByID()).First(s.ctx)
	if ent.IsNotFound(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return s.blocked(applied.RevisionID), nil
}
