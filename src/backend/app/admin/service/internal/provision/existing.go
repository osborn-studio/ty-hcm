// 只接受核准的存量稳定编号。核对失败回滚整个申请，禁止猜测或覆盖企业资料。
package provision

import (
	"context"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmbook"
	"go-wind-admin/app/admin/service/internal/data/ent/orgunit"
	"go-wind-admin/app/admin/service/internal/data/ent/tenant"
	"go-wind-admin/app/admin/service/internal/data/ent/user"
	"go-wind-admin/app/admin/service/internal/roles"
)

// existing 先与原目录入口共用账号及权限锁，再锁企业，避免相反顺序的等待。
func (s *opening) existing(ctx context.Context) error {
	in := s.in
	if in.InitialBookID > 0 {
		a := roles.Actor{TenantID: in.TenantID, UserID: in.AdminUserID}
		if err := roles.LockDirectory(ctx, s.tx, a, roles.AccountOperation{}); err != nil {
			return err
		}
	}
	t, err := s.tx.Tenant.Query().Where(tenant.Or(tenant.ID(in.TenantID), tenant.NameEqualFold(in.Name),
		tenant.CodeEqualFold(in.CustomerKey))).ForUpdate().Only(ctx)
	if err != nil {
		return err
	}
	if !s.approvedTenant(t) {
		return ErrReview
	}
	s.result.TenantID = int64(t.ID)
	return s.existingRoot(ctx)
}

// approvedTenant 存量企业必须启用、核准且未过期。已登记的管理员不能由开通申请替换。
func (s *opening) approvedTenant(t *ent.Tenant) bool {
	in := s.in
	return t.ID == in.TenantID && t.Code != nil && *t.Code == in.CustomerKey && t.Name != nil && *t.Name == in.Name &&
		t.Status != nil && *t.Status == tenant.StatusOn && t.AuditStatus != nil && *t.AuditStatus == tenant.AuditStatusApproved &&
		t.DeletedAt == nil && (t.ExpiredAt == nil || t.ExpiredAt.After(s.now)) &&
		(t.AdminUserID == nil && in.AdminUserID == 0 || t.AdminUserID != nil && *t.AdminUserID == in.AdminUserID)
}

// existingRoot 无组织才允许补建，已有根只能按同企业核准编号复用。
func (s *opening) existingRoot(ctx context.Context) error {
	in := s.in
	rows, err := s.tx.OrgUnit.Query().Where(orgunit.TenantID(in.TenantID), orgunit.DeletedAtIsNil()).All(ctx)
	if err != nil {
		return err
	}
	if len(rows) == 0 && in.RootOrgID == 0 {
		return s.newRoot(ctx)
	}
	// 已有节点不能通过补根掩盖断链或冲突。
	if !s.validTree(rows) {
		return errTreeReview
	}
	return nil
}

// rootMatches 根可以保留自己的历史外码，严禁按同名或外码补全编号。
func (s *opening) rootMatches(o *ent.OrgUnit) bool {
	if o.ID != s.in.RootOrgID || o.Status == nil || *o.Status != orgunit.StatusOn ||
		o.Type == nil || *o.Type != orgunit.TypeCompany || o.Name == nil || *o.Name != s.in.Name {
		return false
	}
	s.result.RootOrgID = int64(o.ID)
	return true
}

// emptyCustomer 只有无账号、无账套的空客户可以核准建立第一名管理员。
func (s *opening) emptyCustomer(ctx context.Context) error {
	used, err := s.tx.User.Query().Where(user.TenantID(s.in.TenantID)).Exist(ctx)
	if err != nil {
		return err
	}
	if used {
		return ErrReview
	}
	book, err := s.tx.HcmBook.Query().Where(hcmbook.TenantID(s.result.TenantID)).Exist(ctx)
	if err != nil {
		return err
	}
	if book {
		return ErrReview
	}
	return s.freeLogin(ctx)
}
