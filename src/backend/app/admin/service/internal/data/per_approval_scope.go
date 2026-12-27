// 同一企业内依次锁人员、组织、原单、审批、占用和附件。锁的范围不用于响应投影。
package data

import (
	"context"
	"slices"

	"go-wind-admin/app/admin/service/internal/data/ent"
	c "go-wind-admin/app/admin/service/internal/data/ent/hcmcase"
	e "go-wind-admin/app/admin/service/internal/data/ent/hcmexecution"
	f "go-wind-admin/app/admin/service/internal/data/ent/hcmfileref"
	k "go-wind-admin/app/admin/service/internal/data/ent/hcmperclaim"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	p "go-wind-admin/app/admin/service/internal/data/ent/hcmperperson"
	seat "go-wind-admin/app/admin/service/internal/data/ent/hcmperseat"
	b "go-wind-admin/app/admin/service/internal/data/ent/hcmpersonbinding"
	r "go-wind-admin/app/admin/service/internal/data/ent/hcmrevision"
	t "go-wind-admin/app/admin/service/internal/data/ent/hcmtask"
	"go-wind-admin/app/admin/service/internal/data/ent/orgunit"
)

// Lock 完成主库查键后才取业务锁，返回假表示必须全退重取，不能逆序补取依赖。
func (s *PERApprovalScope) Lock(ctx context.Context, tx *ent.Tx) (bool, error) {
	// 先锁人员与组织，没有原单时不再请求后续资源。
	if err := s.lockPeople(ctx, tx); err != nil {
		return false, err
	}
	if len(s.revisions) == 0 {
		return true, nil
	}
	// 锁前查到的范围若有变化，终止本轮事务并重新取键。
	ok, err := s.lockCaseRevisions(ctx, tx)
	if err != nil || !ok {
		return false, err
	}
	return s.lockApprovalRows(ctx, tx)
}

// lockApprovalRows 锁住原单和修订后，依次锁定审批状态、参与者及关联资源。
func (s *PERApprovalScope) lockApprovalRows(ctx context.Context, tx *ent.Tx) (bool, error) {
	if err := s.lockDecisions(ctx, tx); err != nil {
		return false, err
	}
	if err := s.lockParticipants(ctx, tx); err != nil {
		return false, err
	}
	return true, s.lockResources(ctx, tx)
}

// lockCaseRevisions 按原单、修订顺序批量锁定，并逐层核对锁前查得的完整集合。
func (s *PERApprovalScope) lockCaseRevisions(ctx context.Context, tx *ent.Tx) (bool, error) {
	roots, err := tx.HcmCase.Query().Where(c.TenantID(s.Tenant), c.BusinessCode("PER"), c.IDIn(s.cases...)).Order(ent.Asc(c.FieldID)).ForUpdate().IDs(ctx)
	if err != nil || !slices.Equal(roots, s.cases) {
		return false, err
	}
	// 查询这些原单的所有修订，包含查键后刚出现的后继。
	versions, err := tx.HcmRevision.Query().Where(r.TenantID(s.Tenant), r.CaseIDIn(s.cases...)).Order(ent.Asc(r.FieldID)).ForUpdate().IDs(ctx)
	return err == nil && slices.Equal(versions, s.revisions), err
}

// lockPeople 只按真实业务涉及的绑定和档案取键，先找根，再一次锁根与全部直接别名。
func (s *PERApprovalScope) lockPeople(ctx context.Context, tx *ent.Tx) error {
	bindings, err := tx.HcmPersonBinding.Query().Where(b.IDIn(s.bindings...)).Order(ent.Asc(b.FieldID)).ForUpdate().Select(b.FieldPersonKey).All(ctx)
	if err != nil {
		return err
	}
	keys := make([]string, 0, len(bindings))
	for _, row := range bindings {
		keys = append(keys, row.PersonKey)
	}
	// 人员锁完成后才锁组织依赖。
	if err = s.lockRoots(ctx, tx, keys); err != nil {
		return err
	}
	_, err = tx.OrgUnit.Query().Where(orgunit.TenantID(uint32(s.Tenant)), orgunit.IDIn(s.units...)).Order(ent.Asc(orgunit.FieldID)).ForShare().IDs(ctx)
	return err
}

// lockRoots 同一企业按主键锁住实际根和别名，拒绝通过跨企业关系取得其他档案。
func (s *PERApprovalScope) lockRoots(ctx context.Context, tx *ent.Tx, keys []string) error {
	rows, err := tx.HcmPerPerson.Query().Where(p.TenantID(s.Tenant), p.Or(p.IDIn(s.people...), p.PersonKeyIn(keys...))).Select(p.FieldID, p.FieldCanonicalID).All(ctx)
	if err != nil {
		return err
	}
	// 不从一条别名逐次向上补锁。
	for _, row := range rows {
		s.people = append(s.people, row.ID)
		if row.CanonicalID != nil {
			s.people = append(s.people, *row.CanonicalID)
		}
	}
	_, err = tx.HcmPerPerson.Query().Where(p.TenantID(s.Tenant), p.Or(p.IDIn(s.people...), p.CanonicalIDIn(s.people...))).Order(ent.Asc(p.FieldID)).ForUpdate().IDs(ctx)
	return err
}

// lockDecisions 待办与执行均按原单修订全集核验，跨店步骤也不能换序。
func (s *PERApprovalScope) lockDecisions(ctx context.Context, tx *ent.Tx) error {
	_, err := tx.HcmPerDocket.Query().Where(d.TenantID(s.Tenant), d.CaseIDIn(s.cases...)).Order(ent.Asc(d.FieldID)).ForUpdate().IDs(ctx)
	if err != nil {
		return err
	}
	_, err = tx.HcmTask.Query().Where(t.TenantID(s.Tenant), t.RevisionIDIn(s.revisions...)).Order(ent.Asc(t.FieldID)).ForUpdate().IDs(ctx)
	if err != nil {
		return err
	}
	_, err = tx.HcmExecution.Query().Where(e.TenantID(s.Tenant), e.RevisionIDIn(s.revisions...)).Order(ent.Asc(e.FieldID)).ForUpdate().IDs(ctx)
	return err
}

// lockResources 原来源、每个实际席位切片和材料逐类按主键取锁，禁止按三列假定只有一行。
func (s *PERApprovalScope) lockResources(ctx context.Context, tx *ent.Tx) error {
	_, err := tx.HcmPerClaim.Query().Where(k.TenantID(s.Tenant), k.RevisionIDIn(s.revisions...)).Order(ent.Asc(k.FieldID)).ForUpdate().IDs(ctx)
	if err != nil {
		return err
	}
	_, err = tx.HcmPerSeat.Query().Where(seat.TenantID(s.Tenant), seat.RevisionIDIn(s.revisions...)).Order(ent.Asc(seat.FieldID)).ForUpdate().IDs(ctx)
	if err != nil {
		return err
	}
	_, err = tx.HcmFileRef.Query().Where(f.TenantID(s.Tenant), f.RevisionIDIn(s.revisions...)).Order(ent.Asc(f.FieldID)).ForUpdate().IDs(ctx)
	return err
}
