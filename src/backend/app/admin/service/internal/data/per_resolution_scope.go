// 逐类锁定相关工作、主号、在办单据及受限资料用途，不转移历史记录。
package data

import (
	"context"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	docket "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	work "go-wind-admin/app/admin/service/internal/data/ent/hcmperemployment"
	handoff "go-wind-admin/app/admin/service/internal/data/ent/hcmperhandoff"
	profile "go-wind-admin/app/admin/service/internal/data/ent/hcmperprofile"
	retention "go-wind-admin/app/admin/service/internal/data/ent/hcmperretention"
	review "go-wind-admin/app/admin/service/internal/data/ent/hcmperreview"
	secret "go-wind-admin/app/admin/service/internal/data/ent/hcmpersecret"
	segment "go-wind-admin/app/admin/service/internal/data/ent/hcmpersegment"
	owner "go-wind-admin/app/admin/service/internal/data/ent/hcmperstaffowner"
	use "go-wind-admin/app/admin/service/internal/data/ent/hcmperstaffuse"
	"go-wind-admin/app/admin/service/internal/roles"
)

// jobs 换过公司或离职的工作都纳入对照。
func (l *resolutionLock) jobs() error {
	rows, err := l.tx.HcmPerEmployment.Query().Where(work.TenantID(l.Tenant), work.PersonIDIn(l.From, l.To)).
		Order(ent.Asc(work.FieldID)).ForUpdate().All(l.ctx)
	if err != nil {
		return err
	}
	// 已离职的正式工作同样属于核查清单。
	seen := map[int64]bool{}
	for _, j := range rows {
		seen[j.PersonID] = true
	}
	if !seen[l.From] || !seen[l.To] {
		return roles.ErrConflict
	}
	l.facts.Jobs = rows
	return nil
}

// jobIDs 已按雇佣号锁定的全部工作。
func (l *resolutionLock) jobIDs() []int64 {
	ids := make([]int64, 0, len(l.facts.Jobs))
	for _, j := range l.facts.Jobs {
		ids = append(ids, j.ID)
	}
	return ids
}

// workDetails 涵盖每段任职及受影响交接，工资和考勤原账本不变。
func (l *resolutionLock) workDetails() error {
	ids := l.jobIDs()
	rows, err := l.tx.HcmPerSegment.Query().Where(segment.TenantID(l.Tenant), segment.EmploymentIDIn(ids...)).
		Order(ent.Asc(segment.FieldID)).ForUpdate().All(l.ctx)
	if err != nil {
		return err
	}
	l.facts.Segments = rows
	l.facts.Handoffs, err = l.tx.HcmPerHandoff.Query().Where(handoff.TenantID(l.Tenant), handoff.EmploymentIDIn(ids...)).
		Order(ent.Asc(handoff.FieldID)).ForUpdate().All(l.ctx)
	return err
}

// dockets 锁定指向任一方或其工作的原单，冲突判定由原流程按单据状态完成。
func (l *resolutionLock) dockets() error {
	rows, err := l.tx.HcmPerDocket.Query().Where(docket.TenantID(l.Tenant), docket.Or(docket.PersonIDIn(l.From, l.To),
		docket.EmploymentIDIn(l.jobIDs()...), docket.SubjectKeyIn(l.facts.From.PersonKey, l.facts.To.PersonKey))).
		Select(docket.FieldID, docket.FieldCaseID, docket.FieldRevisionID, docket.FieldKind, docket.FieldStage, docket.FieldVersion, docket.FieldCreatedAt, docket.FieldUpdatedAt).
		Order(ent.Asc(docket.FieldID)).ForUpdate().All(l.ctx)
	l.facts.Dockets = rows
	if err != nil {
		return err
	}
	return l.pendingReviews(rows)
}

// pendingReviews 批量核对待办换卡，办结登记不妨碍后续合并。
func (l *resolutionLock) pendingReviews(rows []*ent.HcmPerDocket) error {
	ids := make([]int64, 0, len(rows))
	for _, row := range rows {
		if row.Kind == "CARD" {
			ids = append(ids, row.RevisionID)
		}
	}
	l.facts.PendingReviews = map[int64]bool{}
	// 一次批量读取全部换卡待办，避免逐单查询。
	reviews, err := l.tx.HcmPerReview.Query().Where(review.TenantID(l.Tenant), review.RevisionIDIn(ids...), review.StateIn("PENDING", "BLOCKED")).All(l.ctx)
	if err != nil {
		return err
	}
	for _, row := range reviews {
		l.facts.PendingReviews[row.RevisionID] = true
	}
	return nil
}

// numbers 号码用途按人员和工作追溯，原号主不重写。
func (l *resolutionLock) numbers() error {
	rows, err := l.tx.HcmPerStaffUse.Query().Where(use.TenantID(l.Tenant), use.Or(use.PersonIDIn(l.From, l.To), use.EmploymentIDIn(l.jobIDs()...))).
		Order(ent.Asc(use.FieldID)).ForUpdate().All(l.ctx)
	if err != nil || len(rows) == 0 {
		return err
	}
	ids := make([]int64, 0, len(rows))
	for _, r := range rows {
		ids = append(ids, r.OwnerID)
	}
	l.facts.Uses = rows
	l.facts.Owners, err = l.tx.HcmPerStaffOwner.Query().Where(owner.TenantID(l.Tenant), owner.IDIn(ids...)).
		Order(ent.Asc(owner.FieldID)).ForUpdate().All(l.ctx)
	return err
}

// profiles 历史版本和使用权分别加载，不读取密文或恢复已清材料。
func (l *resolutionLock) profiles() error {
	rows, err := l.tx.HcmPerProfile.Query().Where(profile.TenantID(l.Tenant), profile.PersonIDIn(l.From, l.To)).
		Order(ent.Asc(profile.FieldID)).ForUpdate().All(l.ctx)
	if err != nil {
		return err
	}
	ids := make([]int64, 0, len(rows))
	for _, r := range rows {
		ids = append(ids, r.ID)
	}
	l.facts.Profiles = rows
	// 资料清除和合拆均先按密文编号锁定，再查工作用途。
	if err = l.lockMaterials(rows); err != nil {
		return err
	}
	l.facts.Retentions, err = l.tx.HcmPerRetention.Query().Where(retention.TenantID(l.Tenant), retention.Or(
		retention.ProfileIDIn(ids...), retention.EmploymentIDIn(l.jobIDs()...))).Order(ent.Asc(retention.FieldID)).ForUpdate().All(l.ctx)
	return err
}

// ActiveWorks 合拆必须保留双方历史，活动工作仍按各自账套和退出截止批量重算。
func (f *ResolutionFacts) ActiveWorks(ctx context.Context, tx *ent.Tx, at time.Time) ([]ProfileUse, error) {
	if f == nil || tx == nil || f.From == nil || f.To == nil || at.IsZero() || len(f.Jobs) == 0 {
		return nil, roles.ErrInvalid
	}
	q := ProfileWorkQuery{Tenant: f.From.TenantID, At: at}
	return q.loadCutoffs(ctx, tx, f.Jobs)
}

// lockMaterials 只锁本次双档现用证卡，不读取内容，也不为已清资料另开用途。拆回可能恢复合并前的卡，历次整卡一并按编号锁定。
func (l *resolutionLock) lockMaterials(rows []*ent.HcmPerProfile) error {
	var keys []int64
	for _, p := range rows {
		past := l.Kind == "SPLIT" && p.FieldCode == "CARD"
		if p.SecretID != nil && (past || p.ActiveUntil == nil && (p.FieldCode == "CARD" || p.FieldCode == "ID")) {
			keys = append(keys, *p.SecretID)
		}
	}
	if len(keys) == 0 {
		return nil
	}
	_, err := l.tx.HcmPerSecret.Query().Where(secret.TenantID(l.Tenant), secret.IDIn(keys...)).Select(secret.FieldID).Order(secret.ByID()).ForUpdate().All(l.ctx)
	return err
}
