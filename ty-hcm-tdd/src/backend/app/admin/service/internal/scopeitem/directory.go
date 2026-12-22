// Package scopeitem 维护业务范围事项与平台权限目录的独立映射。
// 仅接受上层已核准的事项，表单展示名称不影响授权身份。
package scopeitem

import (
	"context"
	"crypto/sha256"
	"fmt"
	"regexp"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/menu"
	"go-wind-admin/app/admin/service/internal/data/ent/permission"
	"go-wind-admin/app/admin/service/internal/data/ent/permissionmenu"
	"go-wind-admin/app/admin/service/internal/roles"
)

// Item 是服务端核准的一项业务动作。
type Item struct {
	Resource string // 业务资源编码
	Action   string // 原子动作
	Name     string // 企业内展示名称，不写入全局平台目录
}

// Link 是写入授权修订时应固定的目录编号。
type Link struct {
	PermissionID int64 // 平台权限点主键
	MenuID       int64 // 对应业务菜单主键
}

// identity 只由稳定编码派生。
type identity struct {
	code string // 业务专用权限码
	name string // 菜单路由名称
	path string // 独立目录路径
}

// 资源和动作不接受分隔符冒号，保留平台管理资源命名空间。
var (
	codePattern = regexp.MustCompile(`^[a-zA-Z0-9._-]{1,48}$`)
	reserved    = regexp.MustCompile(`(?i)^(plat|platform|iam|admin)([._-]|$)`)
)

// valid 编码不合法时拒绝拼接目录标识。
func (item Item) valid() bool {
	return codePattern.MatchString(item.Resource) && codePattern.MatchString(item.Action) && !reserved.MatchString(item.Resource)
}

// key 以权限码的摘要命名路由，保留稳定的原始权限码便于审计。
func (item Item) key() identity {
	code := "hcm:scope:" + item.Resource + ":" + item.Action
	digest := sha256.Sum256([]byte(code))
	short := fmt.Sprintf("%x", digest[:16])
	return identity{code, "HcmScope" + short, "/hcm/scopes/" + short}
}

// Ensure 仅在调用方授权事务内获取或新建业务目录，不隐式授予角色。
func Ensure(ctx context.Context, tx *ent.Tx, item Item) (Link, error) {
	// 无效事项或缺少写事务一律不办理。
	if tx == nil || !item.valid() {
		return Link{}, roles.ErrInvalid
	}
	k := item.key()
	p, err := k.ensurePermission(ctx, tx)
	// 核实权限后才允许使用菜单。
	if err != nil {
		return Link{}, err
	}
	m, err := k.ensureMenu(ctx, tx)
	if err != nil {
		return Link{}, err
	}
	return ensureLink(ctx, tx, p.ID, m.ID)
}

// ensurePermission 对已撤销权限不予接管，全局同一编码最多一条。
func (k identity) ensurePermission(ctx context.Context, tx *ent.Tx) (*ent.Permission, error) {
	q := tx.Permission.Query().Where(permission.Code(k.code))
	q.Modify(lock)
	p, err := q.Only(ctx)
	// 目录不存在才创建，避免停用的权限点因保存角色重新启用。
	if ent.IsNotFound(err) {
		return tx.Permission.Create().SetCode(k.code).SetName(k.code).SetStatus(permission.StatusOn).Save(ctx)
	}
	// 不能把歧义、停用或已删除的权限当作新目录。
	if ent.IsNotSingular(err) || err == nil && !validPermission(p) {
		return nil, roles.ErrConflict
	}
	return p, err
}

// ensureMenu 采用独立的根级目录，避免复用平台管理菜单。
func (k identity) ensureMenu(ctx context.Context, tx *ent.Tx) (*ent.Menu, error) {
	q := tx.Menu.Query().Where(menu.Or(menu.Name(k.name), menu.Path(k.path)))
	q.Modify(lock)
	m, err := q.Only(ctx)
	// 仅当目录不存在时写入。
	if ent.IsNotFound(err) {
		return tx.Menu.Create().SetName(k.name).SetPath(k.path).SetType(menu.TypeCatalog).SetStatus(menu.StatusOn).Save(ctx)
	}
	// 拒绝仅名称或仅路径相同的菜单。
	if ent.IsNotSingular(err) || err == nil && !k.validMenu(m) {
		return nil, roles.ErrConflict
	}
	return m, err
}

// ensureLink 只在当前事务内建立业务权限和菜单的独立映射。
func ensureLink(ctx context.Context, tx *ent.Tx, p, m uint32) (Link, error) {
	q := tx.PermissionMenu.Query().Where(permissionmenu.Or(permissionmenu.PermissionID(p), permissionmenu.MenuID(m)))
	q.Modify(lock)
	row, err := q.Only(ctx)
	// 只允许唯一、未删除且对应本事项的关联。
	if ent.IsNotSingular(err) || err == nil && !validLink(row, p, m) {
		return Link{}, roles.ErrConflict
	}
	// 无既有关联时才允许补建。
	if ent.IsNotFound(err) {
		err = tx.PermissionMenu.Create().SetPermissionID(p).SetMenuID(m).Exec(ctx)
	}
	if err != nil {
		return Link{}, err
	}
	return Link{int64(p), int64(m)}, nil
}
