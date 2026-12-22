// 业务模板跨账套共享事项编码。预览只读，确认时批量创建尚未使用的全新目录。
package scopeitem

import (
	"context"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/menu"
	"go-wind-admin/app/admin/service/internal/data/ent/permission"
	"go-wind-admin/app/admin/service/internal/data/ent/permissionmenu"
	"go-wind-admin/app/admin/service/internal/roles"
	"slices"
	"strings"
)

// Candidates 只返回完整关联与全新事项。后者以零值表示等待创建。
func Candidates(ctx context.Context, db *ent.Client, items []Item) (map[Item]Link, error) {
	if db == nil {
		return nil, roles.ErrInvalid
	}
	keys := indexItems(items)
	out := make(map[Item]Link)
	if len(keys) == 0 {
		return out, nil
	}
	// 仍由平台目录按编码、名称和路径共同验证。
	d, err := read(ctx, db, keys)
	if err != nil {
		return nil, err
	}
	for item, k := range keys {
		// 不能通过重新创建绕过已停用或缺损的记录。
		if link, ok := d.resolve(k); ok || d.vacant(k) {
			out[item] = link
		}
	}
	return out, nil
}

// vacant 即使目录有歧义导致索引值为空，也不能作为新事项使用。
func (d directory) vacant(k identity) bool {
	_, p := d.permissions[k.code]
	_, n := d.names[k.name]
	_, r := d.paths[k.path]
	return !p && !n && !r
}

// EnsureBatch 先核实整批候选，再按权限编码去重写入。
func EnsureBatch(ctx context.Context, tx *ent.Tx, items []Item) (map[Item]Link, error) {
	if tx == nil {
		return nil, roles.ErrInvalid
	}
	rows, err := Candidates(ctx, tx.Client(), items)
	if err != nil {
		return nil, err
	}
	// 按固定顺序锁定已有目录并插入新目录。
	batch := catalogBatch{ctx: ctx, tx: tx}
	if err = batch.prepare(items, rows); err != nil {
		return nil, err
	}
	if err = batch.write(); err != nil {
		return nil, err
	}
	// 回读各个账套自己的展示键。
	current, err := Active(ctx, tx.Client(), items)
	if err == nil && len(current) != len(rows) {
		return nil, roles.ErrConflict
	}
	return current, err
}

// catalogBatch 不保留跨事务状态。
type catalogBatch struct {
	ctx   context.Context // 调用方授权视图
	tx    *ent.Tx         // 由上层提交
	fresh []identity      // 按动作去重后的新目录
	pids  []uint32        // 已有权限
	mids  []uint32        // 已有菜单
}

// prepare 不从其他事项拼接目录编号。
func (b *catalogBatch) prepare(items []Item, rows map[Item]Link) error {
	seen := map[identity]bool{}
	for _, it := range items {
		if !it.valid() {
			return roles.ErrInvalid
		}
		row, ok := rows[it]
		if !ok {
			return roles.ErrConflict
		}
		// 展示名不影响同一动作。
		k := it.key()
		if seen[k] {
			continue
		}
		seen[k] = true
		b.collect(k, row)
	}
	return nil
}

// collect 全新权限等待批量插入，已有权限只需锁定和复核关联。
func (b *catalogBatch) collect(k identity, row Link) {
	if row.PermissionID == 0 {
		b.fresh = append(b.fresh, k)
	} else {
		b.pids = append(b.pids, uint32(row.PermissionID))
		b.mids = append(b.mids, uint32(row.MenuID))
	}
}

// hold 与单项入口保持相同锁顺序，确认前重新读取目录。
func (b *catalogBatch) hold() error {
	if len(b.pids) == 0 {
		return nil
	}
	p := b.tx.Permission.Query().Where(permission.IDIn(b.pids...)).Order(ent.Asc(permission.FieldID))
	p.Modify(lock)
	if _, err := p.All(b.ctx); err != nil {
		return err
	}
	// 菜单及关联也须保持可用。
	m := b.tx.Menu.Query().Where(menu.IDIn(b.mids...)).Order(ent.Asc(menu.FieldID))
	m.Modify(lock)
	if _, err := m.All(b.ctx); err != nil {
		return err
	}
	r := b.tx.PermissionMenu.Query().Where(permissionmenu.PermissionIDIn(b.pids...)).Order(ent.Asc(permissionmenu.FieldID))
	r.Modify(lock)
	_, err := r.All(b.ctx)
	return err
}

// write 相同动作跨企业并发新建时沿用平台唯一约束，由上层统一回滚。
func (b *catalogBatch) write() error {
	if err := b.hold(); err != nil || len(b.fresh) == 0 {
		return err
	}
	slices.SortFunc(b.fresh, func(a, c identity) int { return strings.Compare(a.code, c.code) })
	var pp []*ent.PermissionCreate
	var mm []*ent.MenuCreate
	// 名称和编码均由稳定标识生成。
	for _, k := range b.fresh {
		pp = append(pp, b.tx.Permission.Create().SetCode(k.code).SetName(k.code).SetStatus(permission.StatusOn))
		mm = append(mm, b.tx.Menu.Create().SetName(k.name).SetPath(k.path).SetType(menu.TypeCatalog).SetStatus(menu.StatusOn))
	}
	ps, err := b.tx.Permission.CreateBulk(pp...).Save(b.ctx)
	if err != nil {
		return err
	}
	ms, err := b.tx.Menu.CreateBulk(mm...).Save(b.ctx)
	if err != nil {
		return err
	}
	return b.link(ps, ms)
}

// link 使用同一批构建器返回的稳定标识。
func (b *catalogBatch) link(ps []*ent.Permission, ms []*ent.Menu) error {
	rows := make([]*ent.PermissionMenuCreate, len(ps))
	for i, p := range ps {
		rows[i] = b.tx.PermissionMenu.Create().SetPermissionID(p.ID).SetMenuID(ms[i].ID)
	}
	return b.tx.PermissionMenu.CreateBulk(rows...).Exec(b.ctx)
}
