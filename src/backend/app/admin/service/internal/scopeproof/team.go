package scopeproof

import (
	"context"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmbook"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/app/admin/service/internal/scopecatalog"
	"go-wind-admin/pkg/entgo/viewer"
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
	reader                    // 共用角色、菜单和组织依据
	out     Team              // 内存投影
	readers map[int64]*reader // 每名成员独立计算
}

// TeamAt 只供事务内按固定规则计算可办范围，不切换当前账号。
func TeamAt(ctx context.Context, db *ent.Client, k Key) (Team, error) {
	if ctx == nil || db == nil || k.At.IsZero() || k.BookID <= 0 || k.UserID == 0 || k.TenantID == 0 || k.Choice != nil && !k.Choice.Current(k.BookID) {
		return Team{}, roles.ErrForbidden
	}
	x := teamReader{reader: reader{ctx: viewer.NewSystemViewerContext(ctx), db: db, k: k}}
	// 当前身份核实后才能装配团队授权。
	if err := x.assemble(x.source); err != nil {
		return Team{}, err
	}
	if k.Choice != nil && !k.Choice.Current(k.BookID) {
		return Team{}, roles.ErrForbidden
	}
	return x.out, nil
}

// assemble 来源核过以后按固定次序装配名单和授权，登录办理和后台核对共用。
func (x *teamReader) assemble(source func() error) error {
	for _, load := range []func() error{source, x.staff, x.grantRoles, x.business, x.directs, x.project} {
		if err := load(); err != nil {
			return err
		}
	}
	return nil
}

// source 先复核原登录、账套和企业，再读核准名单。
func (x *teamReader) source() error {
	if ok, err := x.verifyMember(false); err != nil || !ok {
		return roles.ErrForbidden
	}
	return x.enabledBook()
}

// enabledBook 核实企业配置后才允许使用该企业的组织范围。
func (x *teamReader) enabledBook() error {
	k := x.k
	var err error
	x.book, err = x.db.HcmBook.Query().Where(hcmbook.TenantID(int64(k.TenantID)), hcmbook.ID(k.BookID), hcmbook.Status("ENABLED")).Only(x.ctx)
	if err != nil {
		return err
	}
	x.out.Book = x.book
	return x.loadCatalog()
}

// businessRoles 没有成员的启用角色也可供管理员配置，受保护管理员不能充当业务角色。
func (x *teamReader) businessRoles() error {
	if err := x.loadRoles(nil); err != nil {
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
