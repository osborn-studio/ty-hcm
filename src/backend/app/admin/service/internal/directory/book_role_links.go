// 业务权限点由独立核准的模板维护，不能当作 Holo 的通用目录权限授给成员。
package directory

import (
	"context"
	"errors"
	"time"

	api "go-wind-admin/api/gen/go/identity/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/rolepolicy"
	"go-wind-admin/app/admin/service/internal/roles"
)

// checkRoleLinks 仅在已核准的企业管理上下文内区分通用关系和业务模板投影。
func (op *Operation) checkRoleLinks(ctx context.Context, db *ent.Client, catalog []*api.DirectoryItem, links []*ent.RolePermission) error {
	if !op.Workspace || op.BookID <= 0 || !op.Admin {
		return checkOldPermissions(op, catalog, links)
	}
	common, templates := partitionLinks(catalog, links)
	if err := checkOldPermissions(op, catalog, common); err != nil || len(templates) == 0 {
		return err
	}
	// 原有目录规则仍全量校验，任何来源不明的业务项都拒绝本次变更。
	q := rolepolicy.Query{TenantID: op.TenantID, UserID: op.ActorID, At: time.Now().UTC()}
	err := rolepolicy.VerifyProjections(ctx, db, q, templates)
	if errors.Is(err, roles.ErrForbidden) || errors.Is(err, roles.ErrInvalid) || errors.Is(err, roles.ErrConflict) {
		return ErrForbidden
	}
	return err
}

// partitionLinks 先按目录中真实权限编号拆分，保留每条关系的角色归属和拒绝标记。
func partitionLinks(catalog []*api.DirectoryItem, links []*ent.RolePermission) (common, templates []*ent.RolePermission) {
	directory := map[uint32]bool{}
	for _, row := range catalog {
		directory[row.Id] = true
	}
	for _, link := range links {
		if link != nil && link.PermissionID != nil && directory[*link.PermissionID] {
			common = append(common, link)
		} else {
			templates = append(templates, link)
		}
	}
	return
}
