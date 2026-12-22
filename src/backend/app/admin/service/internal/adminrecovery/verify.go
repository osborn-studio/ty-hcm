// 本机受控恢复所需的行锁、时钟、人员和转授目录。
package adminrecovery

import (
	"context"
	"time"

	"entgo.io/ent/dialect/sql"
	"go-wind-admin/app/admin/service/internal/accounts"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmaccountepoch"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmbook"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpersonbinding"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmtenantguard"
	"go-wind-admin/app/admin/service/internal/data/ent/membership"
	"go-wind-admin/app/admin/service/internal/data/ent/role"
	"go-wind-admin/app/admin/service/internal/data/ent/user"
	"go-wind-admin/app/admin/service/internal/data/ent/usercredential"
	"go-wind-admin/app/admin/service/internal/loginname"
	"go-wind-admin/app/admin/service/internal/scopecatalog"
	"golang.org/x/crypto/bcrypt"
)

// lock 先锁账号失效版本，再依次锁定企业配置和目标账套。
func (op *operation) lock(ctx context.Context) error {
	// 各锁均持有至整笔事务结束。
	e, err := op.tx.HcmAccountEpoch.Query().Where(hcmaccountepoch.ID(int64(op.UserID))).Modify(exclusive).Only(ctx)
	// 缺失失效版本时不补建。
	if err != nil {
		return err
	}
	g, err := op.tx.HcmTenantGuard.Query().Where(hcmtenantguard.ID(int64(op.TenantID))).Modify(exclusive).Only(ctx)
	if err != nil {
		return err
	}
	op.epoch, op.version = e.Version, g.Version
	return op.lockBook(ctx)
}

// exclusive PostgreSQL 行锁按固定顺序获取。
func exclusive(q *sql.Selector) { q.ForUpdate() }

// lockBook 只允许既有的启用账套。
func (op *operation) lockBook(ctx context.Context) error {
	// 账套与企业必须匹配且已启用。
	b, err := op.tx.HcmBook.Query().Where(hcmbook.ID(op.BookID), hcmbook.TenantID(int64(op.TenantID)), hcmbook.Status("ENABLED")).Modify(exclusive).Only(ctx)
	if err != nil {
		return err
	}
	op.zone, err = time.LoadLocation(b.TimeZone)
	// 本机时区不能作为企业日历依据。
	if err != nil || b.TimeZone == "" || b.TimeZone == "Local" {
		return ErrForbidden
	}
	return op.clock(ctx)
}

// clockRow 持锁后查询企业控制版本及数据库时刻。
type clockRow struct {
	Version int64     // 企业控制行版本
	Stamp   time.Time // 当前数据库时刻
}

// clock 在锁全部取得后才读取 PostgreSQL 的真实时刻。
func (op *operation) clock(ctx context.Context) error {
	var rows []clockRow
	err := op.tx.HcmTenantGuard.Query().Where(hcmtenantguard.ID(int64(op.TenantID))).Select(hcmtenantguard.FieldVersion).
		Modify(func(q *sql.Selector) { q.AppendSelectAs("clock_timestamp()", "stamp") }).Scan(ctx, &rows)
	// 读取失败或控制行缺失时不使用应用时钟。
	if err != nil {
		return err
	}
	if len(rows) != 1 || rows[0].Stamp.IsZero() || rows[0].Version != op.version {
		return ErrForbidden
	}
	op.at = rows[0].Stamp.UTC()
	// 等待锁期间已经失效的批准不得使用。
	if !op.Until.After(op.at) {
		return ErrInvalid
	}
	return nil
}

// verify 先核准账号、成员、受保护预设和本账套登记，不从目录代建人员。
func (op *operation) verify(ctx context.Context) error {
	if err := op.loginReady(ctx); err != nil {
		return err
	}
	if err := op.memberRole(ctx); err != nil {
		return err
	}
	// 两类受任人均须由独立的账套目录确认人员键。
	c, err := scopecatalog.Load(op.TenantID, op.BookID)
	if err != nil || c.ManagerKey(op.UserID) != op.PersonKey {
		return ErrForbidden
	}
	op.catalog = c.Version
	return op.verifyIdentity(ctx)
}

// verifyIdentity 仅从未绑定过人员的原首管可使用独立登记。历史、当前和预约记录均排除该入口。
func (op *operation) verifyIdentity(ctx context.Context) error {
	history, err := op.tx.HcmPersonBinding.Query().Where(hcmpersonbinding.UserID(int64(op.UserID))).Exist(ctx)
	if err != nil {
		return err
	}
	if history {
		return op.verifiedBinding(ctx)
	}
	return op.verifyRegistration(ctx)
}

// memberRole 核对唯一成员和系统管理员预设，两者必须来自目标企业。
func (op *operation) memberRole(ctx context.Context) error {
	// 成员须与登录时的唯一有效成员一致。
	member, err := op.tx.Membership.Query().Where(membership.TenantID(op.TenantID), membership.UserID(op.UserID),
		membership.StatusEQ(membership.StatusActive), membership.DeletedAtIsNil(),
		membership.Or(membership.StartAtIsNil(), membership.StartAtLTE(op.at)),
		membership.Or(membership.EndAtIsNil(), membership.EndAtGT(op.at))).OnlyID(ctx)
	if err != nil {
		return err
	}
	// 只引用本企业受保护系统管理员预设。
	r, err := op.tx.Role.Query().Where(role.TenantID(op.TenantID), role.Code("platform:admin"), role.IsProtected(true),
		role.StatusEQ(role.StatusOn), role.TypeEQ(role.TypeTenant), role.DeletedAtIsNil()).OnlyID(ctx)
	op.member, op.role = member, r
	return err
}

// verifiedBinding 独立核对本账套的人员目录、绑定核验依据和可转授账号。
func (op *operation) verifiedBinding(ctx context.Context) error {
	p, err := accounts.VerifiedPerson(op.TenantID, op.BookID, op.PersonKey)
	// 人员目录与本次独立批准不得混用。
	if err != nil || p.EvidenceRef == op.Approval {
		return ErrForbidden
	}
	id, err := op.tx.HcmPersonBinding.Query().Where(hcmpersonbinding.UserID(int64(op.UserID)), hcmpersonbinding.EndedAtIsNil(),
		hcmpersonbinding.BoundAtLTE(op.at), hcmpersonbinding.PersonKey(op.PersonKey), hcmpersonbinding.EvidenceRef(p.EvidenceRef)).OnlyID(ctx)
	op.binding = id
	return err
}

// loginReady 核对与实际登录入口匹配的唯一企业口令，损坏的非空摘要不能用作恢复证据。
func (op *operation) loginReady(ctx context.Context) error {
	u, err := op.tx.User.Query().Where(user.ID(op.UserID), user.TenantID(op.TenantID), user.StatusEQ(user.StatusNormal),
		user.DeletedAtIsNil(), user.Or(user.LockedUntilIsNil(), user.LockedUntilLTE(op.at))).Only(ctx)
	if err != nil {
		return err
	}
	if u.Username == nil || !loginname.Valid(*u.Username) {
		return ErrForbidden
	}
	return op.credential(ctx, *u.Username)
}

// credential 核实登录入口所使用的唯一有效凭据。
func (op *operation) credential(ctx context.Context, name string) error {
	c, err := op.tx.UserCredential.Query().Where(usercredential.TenantID(op.TenantID), usercredential.UserID(op.UserID),
		usercredential.Identifier(name), usercredential.IdentityTypeEQ(usercredential.IdentityTypeUsername),
		usercredential.CredentialTypeEQ(usercredential.CredentialTypePasswordHash), usercredential.DeletedAtIsNil(),
		usercredential.StatusEQ(usercredential.StatusEnabled)).Only(ctx)
	if err != nil {
		return err
	}
	// 只核验结构，不尝试口令或改写凭据。
	if c.Credential == nil || len(*c.Credential) != 60 {
		return ErrForbidden
	}
	if _, err = bcrypt.Cost([]byte(*c.Credential)); err != nil {
		return ErrForbidden
	}
	return nil
}
