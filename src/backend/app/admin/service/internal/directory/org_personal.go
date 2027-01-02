// 分账套的企业里，没有管理资格的人只看组织查看授权点名的组织。组织、岗位的列表、下拉和维护共用这一份范围。
package directory

import (
	"context"
	"maps"
	"slices"
	"strconv"
	"time"

	hcm "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/position"
	"go-wind-admin/app/admin/service/internal/identity"
	"go-wind-admin/app/admin/service/internal/scopecatalog"
)

// narrow 补上本人获准的组织。管理员按账套范围看，不分账套的旧模式没有逐店授权，两者都原样返回。
func (v directoryView) narrow(ctx context.Context, db *ent.Client, a identity.Actor) (directoryView, error) {
	if !a.SelectionEnabled || a.Admin {
		return v, nil
	}
	q := orgReader{db: db, actor: a, now: time.Now(), scope: v, out: &hcm.VisibleOrgTree{}}
	// 授权对照企业今天的组织，和组织页同一天。
	if err := q.calendar(ctx, ""); err != nil {
		return v, err
	}
	nodes, err := q.nodes(ctx)
	if err != nil {
		return v, err
	}
	v.own, err = q.directoryGrants(ctx, nodes)
	return v, err
}

// sees 账套范围和本人获准的组织取交集。本人没有另外裁剪时只看账套范围。
func (v directoryView) sees(tr *orgTree) map[uint32]bool {
	visible := v.visible(tr)
	if v.own == nil {
		return visible
	}
	// 只删不加，授权里的编号不能带出账套以外的组织。
	maps.DeleteFunc(visible, func(id uint32, ok bool) bool { return !ok || !v.own[id] })
	return visible
}

// plainScope 还没有登记组织版本时没有种类可以核对，沿用核准目录给出的组织类对象，编号须逐字相同。
func plainScope(o scopecatalog.Object, id uint32) bool {
	kinds := []string{"GROUP", "COMPANY", "STORE", "DEPARTMENT"}
	return id != 0 && o.Group == "" && o.Key == strconv.FormatUint(uint64(id), 10) && slices.Contains(kinds, o.Kind)
}

// guardScope 没有管理资格的人只能维护看得到的岗位和用户，看不到的一律按不存在处理。
func (c *command) guardScope(ctx context.Context, db *ent.Client, a identity.Actor, v directoryView) error {
	if c.kind != "position" && c.kind != "user" {
		return nil
	}
	s, err := v.scopeUsers(ctx, db, a)
	if err != nil || s == nil {
		return err
	}
	if c.kind == "user" {
		return c.guardUser(ctx, db, s)
	}
	return c.guardPosition(ctx, db, s.orgs)
}

// guardPosition 岗位只能建在获准的组织里，改归属时新旧组织都要在范围内。
func (c *command) guardPosition(ctx context.Context, db *ent.Client, visible map[uint32]bool) error {
	// 没有填写归属时交给后面的必填检查。
	if id := c.op.Data.OrgUnitId; id != 0 && c.op.Has("orgUnitId") && !visible[id] {
		return ErrNotFound
	}
	return c.positionSeen(ctx, db, visible)
}

// positionSeen 在核对版本以前判断要改的岗位看不看得到，答复不透露它是否存在。新建时没有旧岗位。
func (c *command) positionSeen(ctx context.Context, db *ent.Client, visible map[uint32]bool) error {
	if c.op.ID == 0 {
		return nil
	}
	ok, err := db.Position.Query().Where(position.ID(c.op.ID), position.TenantID(c.op.TenantID), position.DeletedAtIsNil(),
		position.OrgUnitIDIn(slices.Collect(maps.Keys(visible))...)).Exist(ctx)
	if err == nil && !ok {
		return ErrNotFound
	}
	return err
}
