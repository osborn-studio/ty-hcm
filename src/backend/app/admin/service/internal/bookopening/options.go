// 可用开账批准按稳定标识批量关联，未在目录内的主体不会向前端披露。
package bookopening

import (
	"context"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmbookorg"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmprovision"
	"go-wind-admin/app/admin/service/internal/data/ent/orgunit"
	"go-wind-admin/app/admin/service/internal/data/ent/user"
	"go-wind-admin/app/admin/service/internal/identity"
	"go-wind-admin/pkg/entgo/viewer"
	"time"
)

// Options 获取已开通企业中尚未消费的批准项，权限失败不返回部分名单。
func (s *Store) Options(ctx context.Context, a identity.Actor) ([]*api.BookApproval, error) {
	rows, err := available(a)
	if err != nil || len(rows) == 0 {
		return nil, err
	}
	ctx = viewer.NewSystemViewerContext(ctx)
	origin, err := provision(ctx, s.db, a.TenantID)
	if err != nil {
		return nil, err
	}
	tree, err := loadTree(ctx, s.db, a.TenantID)
	if err != nil {
		return nil, err
	}
	return s.optionsFor(ctx, tree, origin, rows)
}

// optionsFor 排除失效人员和已消费的申请。
func (s *Store) optionsFor(ctx context.Context, tree tree, origin *ent.HcmProvision, rows []approval) ([]*api.BookApproval, error) {
	rows, err := verifiedRecipients(ctx, s.db, rows)
	if err != nil || len(rows) == 0 {
		return nil, err
	}
	names, err := adminNames(ctx, s.db, uint32(origin.TenantID), rows)
	if err != nil {
		return nil, err
	}
	used, err := consumed(ctx, s.db, uint32(origin.TenantID))
	if err != nil {
		return nil, err
	}
	return tree.options(origin, rows, names, used), nil
}

// provision 增开账套只面向已完成受控开通的企业。
func provision(ctx context.Context, db *ent.Client, id uint32) (*ent.HcmProvision, error) {
	p, err := db.HcmProvision.Query().Where(hcmprovision.TenantID(int64(id)), hcmprovision.State("ACTIVE")).Only(ctx)
	if ent.IsNotFound(err) {
		return nil, ErrForbidden
	}
	return p, err
}

// adminNames 只读取核准列表关联的本企业启用账号。
func adminNames(ctx context.Context, db *ent.Client, id uint32, rows []approval) (map[uint32]string, error) {
	ids := make([]uint32, 0, len(rows))
	for _, r := range rows {
		ids = append(ids, r.AdminID)
	}
	users, err := db.User.Query().Where(user.TenantID(id), user.IDIn(ids...), user.StatusEQ(user.StatusNormal),
		user.DeletedAtIsNil(), user.Or(user.LockedUntilIsNil(), user.LockedUntilLTE(time.Now()))).All(ctx)
	names := map[uint32]string{}
	for _, u := range users {
		if u.Realname != nil {
			names[u.ID] = *u.Realname
		}
	}
	return names, err
}

// consumed 仅传递一次性批准编号集合。
func consumed(ctx context.Context, db *ent.Client, id uint32) (map[string]bool, error) {
	ids, err := db.HcmBookOrg.Query().Where(hcmbookorg.TenantID(int64(id)), hcmbookorg.ApprovalIDNotNil()).
		Select(hcmbookorg.FieldApprovalID).Strings(ctx)
	used := map[string]bool{}
	for _, v := range ids {
		used[v] = true
	}
	return used, err
}

// tree 同一企业启用组织的稳定标识索引。
type tree map[uint32]*ent.OrgUnit

// loadTree 一次查出有效组织及父子关系，禁止按名称、外码匹配。
func loadTree(ctx context.Context, db *ent.Client, id uint32) (tree, error) {
	rows, err := db.OrgUnit.Query().Where(orgunit.TenantID(id), orgunit.StatusEQ(orgunit.StatusOn), orgunit.DeletedAtIsNil()).All(ctx)
	out := tree{}
	for _, v := range rows {
		out[v.ID] = v
	}
	return out, err
}

// contains 仅可选择本企业核准根下未断链、无环的组织。
func (t tree) contains(root, id uint32) bool {
	for i := 0; i < len(t); i++ {
		n := t[id]
		if n == nil {
			return false
		}
		if n.ParentID == nil {
			return id == root
		}
		id = *n.ParentID
	}
	return false
}

// options 组织和首管显示名均来自当前源记录。
func (t tree) options(p *ent.HcmProvision, rows []approval, names map[uint32]string, used map[string]bool) []*api.BookApproval {
	result := []*api.BookApproval{}
	for _, r := range rows {
		if used[r.ID] || names[r.AdminID] == "" || !t.contains(uint32(p.RootOrgID), r.OrgID) {
			continue
		}
		if n := t[r.OrgID]; n.Name != nil {
			result = append(result, r.option(*n.Name, names[r.AdminID]))
		}
	}
	return result
}
