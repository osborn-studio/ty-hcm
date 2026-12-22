// 组织负责人按版本记录的标识批量取名，不使用当前节点或跨企业资料。
package directory

import (
	"context"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	wire "go-wind-admin/api/gen/go/identity/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/user"
)

// namedTree 仅在原管理授权通过且具有用户查看资格时读取姓名。
func (h *orgHistory) namedTree(ctx context.Context, day string, codes []string) (*api.OrgTree, error) {
	tree, err := h.tree(day)
	if err != nil || !Allowed(codes, "user", false) {
		return tree, err
	}
	return tree, snapshotLeaders(ctx, h.Tx.Client(), h.Actor.TenantID, tree.Items)
}

// snapshotLeaders 找不到历史用户时保留缺资料状态，禁止按姓名或现任人员替换。
func snapshotLeaders(ctx context.Context, db *ent.Client, tenant uint32, rows []*api.OrgSnapshot) error {
	ids := make([]uint32, 0, len(rows))
	items := make([]*wire.DirectoryItem, 0, len(rows))
	for _, row := range rows {
		if id := row.GetNode().GetLeaderId(); id != 0 {
			ids = append(ids, id)
			items = append(items, row.Node)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	users, err := db.User.Query().Where(user.TenantID(tenant), user.DeletedAtIsNil(), user.IDIn(ids...)).
		Select(user.FieldID, user.FieldRealname).All(ctx)
	if err != nil {
		return err
	}
	orgFillLeaders(items, users)
	return nil
}
