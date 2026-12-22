// 管理时段的目录核验：复用 Active 的目录和平台关联判定。
package adminscope

import (
	"context"

	"go-wind-admin/app/admin/service/internal/data/ent"
)

// directory 构造只含企业、角色与目录标识的读取器，复用既有小函数。
func (t *timeline) directory() *reader {
	return &reader{db: t.db, subject: Subject{TenantID: t.tenantID, RoleID: t.role},
		permission: t.permission, menu: t.menu}
}

// loadCatalog 定位真实、有效且唯一的权限和菜单目录。
func (t *timeline) loadCatalog(ctx context.Context) (bool, error) {
	r := t.directory()
	done, err := r.loadCatalog(ctx)
	// 目录读取失败不得返回部分结果。
	if err != nil || done {
		return done, err
	}
	t.permission, t.menu = r.permission, r.menu
	return false, nil
}

// loadRelations 核对权限菜单与本企业角色权限的真实平台关联。
func (t *timeline) loadRelations(ctx context.Context) (bool, error) {
	return t.directory().loadRelations(ctx)
}

// applicableGrant 管理授权须引用真实目录、形态固定且上限覆盖所在账套。
func (t *timeline) applicableGrant(g *ent.HcmGrant) bool {
	return g.PermissionID == int64(t.permission) && g.MenuID == int64(t.menu) && shaped(g) && covers(g)
}

// allowedGrant 允许授权还须开启入口。
func (t *timeline) allowedGrant(g *ent.HcmGrant) bool {
	return t.applicableGrant(g) && g.Effect == effectAllow && g.MenuEnabled
}

// deniedGrant 显式拒绝与允许使用相同目录和形态前提，但不要求开启入口。
func (t *timeline) deniedGrant(g *ent.HcmGrant) bool {
	return t.applicableGrant(g) && g.Effect == effectDeny
}
