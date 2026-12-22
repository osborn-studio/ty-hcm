// 通用用户关系与企业权限树只核实既有投影，不产生任何业务授权。
package rolepolicy

import (
	"context"
	"slices"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmroleprofile"
	"go-wind-admin/app/admin/service/internal/data/ent/role"
	"go-wind-admin/app/admin/service/internal/data/ent/rolepermission"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/pkg/entgo/viewer"
)

// VerifyProjections 在调用者锁定的事务中批量核准通用目录以外的全部关联。
func VerifyProjections(ctx context.Context, db *ent.Client, q Query, links []*ent.RolePermission) error {
	if db == nil || q.TenantID == 0 || q.UserID == 0 || q.At.IsZero() {
		return roles.ErrInvalid
	}
	if len(links) == 0 {
		return nil
	}
	// 账套和角色只取实际企业权限关联的来源，不信任外部候选。
	q.BookIDs = nil
	v := projectionCheck{snapshot: snapshot{ctx: viewer.NewSystemViewerContext(ctx), db: db, Query: q}, pairs: map[pair]uint32{}}
	if err := v.collect(links); err != nil {
		return err
	}
	if err := v.checkLinks(); err != nil {
		return err
	}
	if err := v.checkProfiles(); err != nil {
		return err
	}
	return v.checkSources()
}

// pair 同一权限允许由不同角色独立持有，不能借用另一角色的上限。
type pair struct {
	role       int64 // 自定义角色
	permission int64 // 业务权限点
}

// projectionCheck 核验采用实际事务视图，两组编号仅用于批量预筛。
type projectionCheck struct {
	snapshot                      // 共用账套、自然人及目录核验
	pairs         map[pair]uint32 // 角色权限对与原始关联编号
	ids           []uint32        // 权限关联编号
	roleIDs       []uint32        // 平台角色编号
	profileIDs    []int64         // 企业角色编号
	permissionIDs []int64         // 平台权限点编号
}

// collect 未明确允许的权限、外企数据和重复条目一律拒绝。
func (v *projectionCheck) collect(rows []*ent.RolePermission) error {
	for _, r := range rows {
		if !validProjection(r, v.TenantID) {
			return roles.ErrForbidden
		}
		k := pair{int64(*r.RoleID), int64(*r.PermissionID)}
		if v.pairs[k] != 0 {
			return roles.ErrForbidden
		}
		// 在内存中保留完整组合，避免两个集合的交叉匹配。
		v.pairs[k] = r.ID
		v.ids = append(v.ids, r.ID)
		v.roleIDs = append(v.roleIDs, *r.RoleID)
		v.profileIDs = append(v.profileIDs, k.role)
		v.permissionIDs = append(v.permissionIDs, k.permission)
	}
	slices.Sort(v.profileIDs)
	v.profileIDs = slices.Compact(v.profileIDs)
	return nil
}

// validProjection 只接纳当前企业未移除的启用允许关联。
func validProjection(r *ent.RolePermission, tenant uint32) bool {
	return r != nil && r.ID != 0 && r.TenantID != nil && *r.TenantID == tenant && r.DeletedAt == nil &&
		r.RoleID != nil && *r.RoleID != 0 && r.PermissionID != nil && *r.PermissionID != 0 &&
		r.Status != nil && *r.Status == rolepermission.StatusOn && r.Effect != nil && *r.Effect == rolepermission.EffectAllow
}

// checkLinks 复核传入的每一条权限关联仍对应原角色及权限。
func (v *projectionCheck) checkLinks() error {
	rows, err := v.db.RolePermission.Query().Where(rolepermission.TenantID(v.TenantID), rolepermission.IDIn(v.ids...)).All(v.ctx)
	if err != nil {
		return err
	}
	if len(rows) != len(v.ids) {
		return roles.ErrForbidden
	}
	// 过期的允许视图不能替代真实的拒绝或删除。
	for _, r := range rows {
		if !validProjection(r, v.TenantID) || v.pairs[pair{int64(*r.RoleID), int64(*r.PermissionID)}] != r.ID {
			return roles.ErrForbidden
		}
	}
	return nil
}

// checkProfiles 核对非保护的企业自定义角色。能否新增成员仍由通用用户入口判断。
func (v *projectionCheck) checkProfiles() error {
	n, err := v.db.Role.Query().Where(role.TenantID(v.TenantID), role.TypeEQ(role.TypeTenant), role.IDIn(v.roleIDs...),
		role.CodeNEQ("platform:admin"), role.IsProtectedEQ(false), role.DeletedAtIsNil()).Count(v.ctx)
	if err != nil {
		return err
	}
	if n != len(v.profileIDs) {
		return roles.ErrForbidden
	}
	// 权限树也允许维护同一企业的草稿和停用角色。
	n, err = v.db.HcmRoleProfile.Query().Where(hcmroleprofile.TenantID(int64(v.TenantID)), hcmroleprofile.IDIn(v.profileIDs...),
		hcmroleprofile.Kind("CUSTOM"), hcmroleprofile.StateIn("DRAFT", "ENABLED", "DISABLED"), hcmroleprofile.ArchivedAtIsNil()).Count(v.ctx)
	if err != nil {
		return err
	}
	if n != len(v.profileIDs) {
		return roles.ErrForbidden
	}
	return nil
}
