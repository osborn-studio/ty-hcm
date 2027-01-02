// 账套视图先核对映射，再用于菜单、查询、统计和写入。
package directory

import (
	"context"
	api "go-wind-admin/api/gen/go/identity/service/v1"
	"go-wind-admin/app/admin/service/internal/bookopening"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmbook"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmbookorg"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmprovision"
	"go-wind-admin/app/admin/service/internal/identity"
	"go-wind-admin/app/admin/service/internal/orgactivation"
	"slices"
	"time"
)

// directoryView 子账套只读取映射内的组织，企业级共享配置从核准的初始账套办理。
type directoryView struct {
	shared bool              // 是否具有企业级目录资格
	root   uint32            // 受控开通的唯一根
	links  []*ent.HcmBookOrg // 当前选择的有效组织范围
	own    map[uint32]bool   // 本人获准的组织，空值表示不按本人裁剪
}

// viewFor 只查当前企业的有效映射，未完成开通不能从旧目录取得全量数据。
func viewFor(ctx context.Context, db *ent.Client, a identity.Actor) (directoryView, error) {
	if !a.SelectionEnabled {
		return directoryView{shared: true}, nil
	}
	if !a.ContextCurrent() {
		return directoryView{}, nil
	}
	if err := identity.RecheckBook(ctx, db, a); err != nil {
		if err == identity.ErrBookForbidden {
			return directoryView{}, ErrForbidden
		}
		return directoryView{}, err
	}
	if err := orgactivation.Check(ctx, db, a.TenantID); err != nil {
		return directoryView{}, ErrConflict
	}
	return activeView(ctx, db, a)
}

// activeView 只接受当前业务时刻的有效组织映射。
func activeView(ctx context.Context, db *ent.Client, a identity.Actor) (directoryView, error) {
	p, err := db.HcmProvision.Query().Where(hcmprovision.TenantID(int64(a.TenantID)), hcmprovision.State("ACTIVE")).Only(ctx)
	if ent.IsNotFound(err) {
		return directoryView{}, nil
	}
	if err != nil {
		return directoryView{}, err
	}
	now := time.Now()
	rows, err := db.HcmBookOrg.Query().Where(hcmbookorg.TenantID(p.TenantID), hcmbookorg.BookID(a.BookID), hcmbookorg.Business("HR"),
		hcmbookorg.ValidFromLTE(now), hcmbookorg.Or(hcmbookorg.ValidUntilIsNil(), hcmbookorg.ValidUntilGT(now))).All(ctx)
	v := directoryView{root: uint32(p.RootOrgID), links: rows}
	if err != nil || a.BookID != p.InitialBookID || !v.coversTree() {
		return v, err
	}
	v.shared, err = allBooks(ctx, db, a)
	return v, err
}

// coversTree 只有整个有效根包含下级时才允许维护共享目录。
func (v directoryView) coversTree() bool {
	return slices.ContainsFunc(v.links, func(r *ent.HcmBookOrg) bool { return r.OrgID == int64(v.root) && r.IncludeChildren })
}

// allBooks 多账套共用企业级配置时，验证每一本有效账套的管理资格。
func allBooks(ctx context.Context, db *ent.Client, a identity.Actor) (bool, error) {
	ids, err := db.HcmBook.Query().Where(hcmbook.TenantID(int64(a.TenantID)), hcmbook.Status("ENABLED")).IDs(ctx)
	if err != nil || len(ids) == 0 {
		return false, err
	}
	if len(ids) == 1 {
		return ids[0] == a.BookID, nil
	}
	allowed := map[int64]bool{}
	for _, b := range a.Books {
		allowed[b.ID] = b.Admin
	}
	for _, id := range ids {
		if !allowed[id] {
			return false, nil
		}
	}
	return true, nil
}

// restrict 配置权和汇总可见权分开，企业自定义角色不能绕过账套边界。
func (v directoryView) restrict(codes []string) []string {
	if v.shared {
		return codes
	}
	if len(v.links) > 0 && Allowed(codes, "org", false) {
		return []string{"directory:org:read"}
	}
	return nil
}

// scopedRows 剪掉不可见父路径和负责人等明细，不返回兄弟账套统计。
func (v directoryView) scopedRows(ctx context.Context, db *ent.Client, a identity.Actor, q *api.DirectoryQuery) (*api.DirectoryList, error) {
	tr, err := orgLoad(ctx, db, a.TenantID)
	if err != nil {
		return nil, err
	}
	// 看不到的组织和不存在的组织答复相同。
	visible := v.sees(tr)
	if q.OrgUnitId != 0 && !visible[q.OrgUnitId] {
		return nil, ErrNotFound
	}
	nodes, err := tr.branch(q.OrgUnitId)
	if err != nil {
		return nil, err
	}
	return orgResults(scopedNodes(nodes, visible), q), nil
}

// scopedNodes 仅保留组织结构字段，不暴露隐藏上级。
func scopedNodes(nodes []*orgNode, visible map[uint32]bool) []*orgNode {
	rows := make([]*orgNode, 0, len(nodes))
	for _, n := range nodes {
		if !visible[n.Id] {
			continue
		}
		row := &api.DirectoryItem{Id: n.Id, Name: n.Name, Code: n.Code, Type: n.Type, Status: n.Status, SortOrder: n.SortOrder}
		if visible[n.ParentId] {
			row.ParentId = n.ParentId
		}
		rows = append(rows, &orgNode{DirectoryItem: row})
	}
	return rows
}

// visible 只展开没有断链、属于开通根且当前启用的分支。
func (v directoryView) visible(tr *orgTree) map[uint32]bool {
	origins, subtree := map[uint32]bool{}, map[uint32]bool{}
	for _, r := range v.links {
		id := uint32(r.OrgID)
		origins[id] = true
		subtree[id] = subtree[id] || r.IncludeChildren
	}
	ok, visible := map[uint32]bool{}, map[uint32]bool{}
	for _, n := range orgPreorder(tr.roots) {
		ok[n.Id] = n.Status == "ON" && (n.Id == v.root && n.ParentId == 0 || ok[n.ParentId])
		visible[n.Id] = ok[n.Id] && (origins[n.Id] || subtree[n.ParentId])
		subtree[n.Id] = subtree[n.Id] || subtree[n.ParentId]
	}
	return visible
}

// guardRoot 开通后不可另建根或改变根标识，顶层共同名称由组织管理维护。
func guardRoot(op *Operation, row *api.DirectoryItem, tr *orgTree) error {
	if op.BookID == 0 {
		return nil
	}
	if row.Id != op.RootID {
		if row.ParentId == 0 {
			return ErrConflict
		}
		return nil
	}
	before := tr.nodes[op.RootID]
	if before == nil || row.ParentId != 0 || row.Status != "ON" || row.Type != before.Type || row.Code != before.Code {
		return ErrConflict
	}
	return nil
}

// checkTreeChange 写锁持有期间核对变更后的实际映射，冲突与目录修改一并回滚。
func (c *command) checkTreeChange(ctx context.Context, tx *ent.Tx) error {
	if c.kind != "org" || c.op.BookID == 0 {
		return nil
	}
	err := bookopening.CheckTree(ctx, tx.Client(), c.op.TenantID)
	if err == bookopening.ErrConflict {
		return ErrConflict
	}
	return err
}
