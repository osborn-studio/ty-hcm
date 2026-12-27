package scopeproof

import (
	"context"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmbook"
	"go-wind-admin/app/admin/service/internal/data/ent/role"
	"go-wind-admin/app/admin/service/internal/data/ent/tenant"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/app/admin/service/internal/scopecatalog"
	"go-wind-admin/pkg/entgo/viewer"
	"time"
)

// Colleague 已核验的唯一账号、成员与有效绑定。个人授予不产生角色。
type Colleague struct {
	UserID       uint32   // 登录账号
	MembershipID uint32   // 唯一企业成员
	BindingID    int64    // 当前关联
	Person       string   // 稳定自然人标识
	Name         string   // 候选人展示名称
	Roles        []uint32 // 参与正式指派的角色
	Rows         []Row    // 独立完整权限来源
}

// Team 限定在一个企业和账套内，禁止直接作为客户端响应。
type Team struct {
	Members     map[uint32]*Colleague // 仅纳入有效账号与成员
	Book        *ent.HcmBook          // 当前账套
	Catalog     scopecatalog.Catalog  // 经组织范围过滤的可用事项
	Roles       map[int64]string      // 已启用业务角色
	CompanyKeys map[string]string     // 当前可核的公司编码到企业组织号，仅供匹配独立的公司范围授权。
}

// teamReader 仅在一次锁内读取期间存在。
type teamReader struct {
	reader                                    // 共用角色、菜单和组织依据
	out      Team                             // 内存投影
	readers  map[int64]*reader                // 每名成员独立计算
	accounts map[uint32]*ent.User             // 有效账号
	epochs   map[uint32]int64                 // 当前代次
	bindings map[uint32]*ent.HcmPersonBinding // 当前绑定
	expiry   *time.Time                       // 企业截止时刻
}

// TeamAt 只供事务内按固定规则计算可办范围，不切换当前账号。
func TeamAt(ctx context.Context, db *ent.Client, k Key) (Team, error) {
	if ctx == nil || db == nil || k.At.IsZero() || k.BookID <= 0 || k.UserID == 0 || k.TenantID == 0 || k.Choice != nil && !k.Choice.Current(k.BookID) {
		return Team{}, roles.ErrForbidden
	}
	x := teamReader{reader: reader{ctx: viewer.NewSystemViewerContext(ctx), db: db, k: k}}
	for _, load := range []func() error{x.source, x.users, x.staff, x.grantRoles, x.business, x.directs, x.project} {
		if err := load(); err != nil {
			return Team{}, err
		}
	}
	if k.Choice != nil && !k.Choice.Current(k.BookID) {
		return Team{}, roles.ErrForbidden
	}
	return x.out, nil
}

// source 先复核原登录、账套和企业，再读核准名单。
func (x *teamReader) source() error {
	k := x.k
	if ok, err := x.verifyAccount(); err != nil || !ok {
		return roles.ErrForbidden
	}
	if ok, err := x.verifyMember(); err != nil || !ok {
		return roles.ErrForbidden
	}
	// 核实企业配置后才允许使用该企业的组织范围。
	org, err := x.db.Tenant.Query().Where(tenant.ID(k.TenantID)).Only(x.ctx)
	if err != nil {
		return err
	}
	x.expiry = org.ExpiredAt
	x.book, err = x.db.HcmBook.Query().Where(hcmbook.TenantID(int64(k.TenantID)), hcmbook.ID(k.BookID), hcmbook.Status("ENABLED")).Only(x.ctx)
	if err != nil {
		return err
	}
	x.out.Book = x.book
	return x.loadCatalog()
}

// businessRoles 没有成员的启用角色也可供管理员配置，受保护管理员不能充当业务角色。
func (x *teamReader) businessRoles() error {
	ids, err := x.db.Role.Query().Where(role.TenantID(x.k.TenantID), role.DeletedAtIsNil(), role.StatusEQ(role.StatusOn)).IDs(x.ctx)
	if err != nil {
		return err
	}
	if err = x.loadRoles(ids); err != nil {
		return err
	}
	x.out.Roles = x.roleNames
	return nil
}

// loadCatalog 使用当期组织重算可用目录。
func (x *teamReader) loadCatalog() error {
	k := x.k
	var err error
	if err = x.loadOrganizations([]int64{k.BookID}); err != nil {
		return err
	}
	cat, err := scopecatalog.Load(k.TenantID, k.BookID)
	if err != nil {
		return err
	}
	x.out.Catalog = x.organizations.Catalog(cat)
	x.out.CompanyKeys = x.organizations.CompanyKeys(x.out.Catalog)
	return nil

}
