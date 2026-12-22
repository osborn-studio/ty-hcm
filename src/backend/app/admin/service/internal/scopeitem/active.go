// 批量核对事项编码、菜单和二者之间的关系。
package scopeitem

import (
	"context"

	"entgo.io/ent/dialect"
	"entgo.io/ent/dialect/sql"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/menu"
	"go-wind-admin/app/admin/service/internal/data/ent/permission"
	"go-wind-admin/app/admin/service/internal/data/ent/permissionmenu"
	"go-wind-admin/app/admin/service/internal/roles"
)

// lock 在 PostgreSQL 修改目录时锁定同一行。内存 SQLite 由单连接串行执行。
func lock(s *sql.Selector) {
	// 加锁查询在 PostgreSQL 中不能附带 DISTINCT。
	if s.Dialect() == dialect.Postgres {
		s.SetDistinct(false).ForUpdate()
	}
}

// validPermission 全局业务权限点须启用且未删除。
func validPermission(p *ent.Permission) bool {
	return p != nil && p.ID > 0 && p.DeletedAt == nil && p.Status != nil && *p.Status == permission.StatusOn
}

// validMenu 路由名称与路径需要匹配同一个独立的根级目录。
func (k identity) validMenu(m *ent.Menu) bool {
	return m != nil && m.ID > 0 && m.DeletedAt == nil && m.Status != nil && *m.Status == menu.StatusOn &&
		m.ParentID == nil && m.Type != nil && *m.Type == menu.TypeCatalog && m.Name != nil && *m.Name == k.name && m.Path != nil && *m.Path == k.path
}

// validLink 映射需要同时匹配双方，禁止借用其他动作或已撤销的关系。
func validLink(r *ent.PermissionMenu, p, m uint32) bool {
	return r != nil && r.DeletedAt == nil && r.PermissionID != nil && *r.PermissionID == p && r.MenuID != nil && *r.MenuID == m
}

// Active 仅返回完整且有效的目录组合。目录读取不产生新授权。
func Active(ctx context.Context, db *ent.Client, items []Item) (map[Item]Link, error) {
	// 依赖不可用时必须上报，不能混同为目录没有数据。
	if db == nil {
		return nil, roles.ErrInvalid
	}
	keys := indexItems(items)
	// 过滤后的空集合可直接返回。
	if len(keys) == 0 {
		return map[Item]Link{}, nil
	}
	rows, err := read(ctx, db, keys)
	if err != nil {
		return nil, err
	}
	// 仅在内存中按稳定编码拼接，缺失和歧义均不匹配。
	out := make(map[Item]Link)
	for item, k := range keys {
		if link, ok := rows.resolve(k); ok {
			out[item] = link
		}
	}
	return out, nil
}

// indexItems 先剔除无效事项，保留调用方的名称供结果匹配。
func indexItems(items []Item) map[Item]identity {
	keys := make(map[Item]identity)
	// 同一请求内重复项目只保留一份。
	for _, item := range items {
		if item.valid() {
			keys[item] = item.key()
		}
	}
	return keys
}

// directory 只保存本次请求涉及的目录，以空指针表示多义结果。
type directory struct {
	permissions  map[string]*ent.Permission     // 编码到权限点
	names        map[string]*ent.Menu           // 名称到菜单
	paths        map[string]*ent.Menu           // 路径到菜单
	byPermission map[uint32]*ent.PermissionMenu // 权限关联的唯一菜单
	byMenu       map[uint32]*ent.PermissionMenu // 菜单关联的唯一权限
}

// add 同键出现多条记录时保留冲突标志，不依据数据库返回顺序取首条。
func add[K comparable, V any](index map[K]*V, key *K, row *V) {
	// 缺少任一端的编号时对应关系无效。
	if key == nil {
		return
	}
	// 重复命中统一记为无效。
	if _, exists := index[*key]; exists {
		row = nil
	}
	index[*key] = row
}

// resolve 要求两边索引命中同一行，避免同路径或重复关联产生歧义。
func (d directory) resolve(k identity) (Link, bool) {
	p, m := d.permissions[k.code], d.names[k.name]
	if !validPermission(p) || !k.validMenu(m) || m != d.paths[k.path] {
		return Link{}, false
	}
	// 权限与菜单仅在同一条关系内生效。
	r := d.byPermission[p.ID]
	if !validLink(r, p.ID, m.ID) || r != d.byMenu[m.ID] {
		return Link{}, false
	}
	return Link{int64(p.ID), int64(m.ID)}, true
}

// read 所有事项共享三次批量查询，不能从不完整结果推导权限。
func read(ctx context.Context, db *ent.Client, keys map[Item]identity) (directory, error) {
	var d directory
	var codes, names, paths []string
	// 构造每张表的匹配条件。
	for _, k := range keys {
		codes = append(codes, k.code)
		names = append(names, k.name)
		paths = append(paths, k.path)
	}
	// 权限点查询失败时终止，避免使用不完整的结果。
	pp, err := db.Permission.Query().Where(permission.CodeIn(codes...)).All(ctx)
	if err != nil {
		return d, err
	}
	// 名称或路径有一个相同即要检查冲突。
	mm, err := db.Menu.Query().Where(menu.Or(menu.NameIn(names...), menu.PathIn(paths...))).All(ctx)
	if err != nil {
		return d, err
	}
	// 索引填充完成后再将目录值交给查询者。
	err = d.index(ctx, db, pp, mm)
	return d, err
}

// index 同时收集两端编号，用来批量核验实际平台关联。
func (d *directory) index(ctx context.Context, db *ent.Client, pp []*ent.Permission, mm []*ent.Menu) error {
	d.permissions = make(map[string]*ent.Permission)
	var pids, mids []uint32
	// 权限点索引。
	for _, p := range pp {
		add(d.permissions, p.Code, p)
		pids = append(pids, p.ID)
	}
	d.names, d.paths = make(map[string]*ent.Menu), make(map[string]*ent.Menu)
	// 菜单同时按名称与路径建立索引。
	for _, m := range mm {
		add(d.names, m.Name, m)
		add(d.paths, m.Path, m)
		mids = append(mids, m.ID)
	}
	// 任一端没有记录都不必继续查关联。
	if len(pids) == 0 || len(mids) == 0 {
		return nil
	}
	return d.links(ctx, db, pids, mids)
}

// links 读取任一端命中的所有关联，拒绝一对多及多对一。
func (d *directory) links(ctx context.Context, db *ent.Client, pids, mids []uint32) error {
	rows, err := db.PermissionMenu.Query().Where(permissionmenu.Or(
		permissionmenu.PermissionIDIn(pids...), permissionmenu.MenuIDIn(mids...))).All(ctx)
	if err != nil {
		return err
	}
	d.byPermission = make(map[uint32]*ent.PermissionMenu)
	d.byMenu = make(map[uint32]*ent.PermissionMenu)
	// 两端索引共同指向同一条关联。
	for _, r := range rows {
		add(d.byPermission, r.PermissionID, r)
		add(d.byMenu, r.MenuID, r)
	}
	return nil
}
