// 只在新建开发库生成首个管理成员，密码仅存 BCrypt。
package localdb

import (
	"context"
	"errors"
	"go-wind-admin/app/admin/service/internal/cleanup"
	"go-wind-admin/app/admin/service/internal/loginname"
	"go-wind-admin/pkg/entgo/viewer"

	"github.com/tx7do/go-utils/password"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/membershiprole"
	"go-wind-admin/app/admin/service/internal/data/ent/role"
	"go-wind-admin/app/admin/service/internal/data/ent/tenant"
)

// Account 表示已建立的企业成员。
type Account struct {
	TenantID     uint32 // 本地企业
	UserID       uint32 // 平台账号
	MembershipID uint32 // 企业成员
}

// Account 保留给只需要未授权账号的独立数据库验收。
func (d *Database) Account(ctx context.Context, name, secret string) (Account, error) {
	ctx = viewer.NewSystemViewerContext(ctx)
	tx, err := d.Client.Tx(ctx)
	// 连接失败时不写入任何身份。
	if err != nil {
		return Account{}, err
	}
	defer cleanup.Finish(tx.Rollback)
	a, err := AccountInTx(ctx, tx, name, secret)
	// 初始化失败时不暴露账号信息。
	if err != nil {
		return Account{}, err
	}
	return a, tx.Commit()
}

// AccountInTx 由外层统一提交账号、预设、管理范围和初始审计。
func AccountInTx(ctx context.Context, tx *ent.Tx, name, secret string) (Account, error) {
	// 仅接受显式初始化的有效输入。
	if !loginname.Valid(name) || len(secret) < 12 || len(secret) > 72 {
		return Account{}, errors.New("初始化账号无效")
	}
	exists, err := tx.Tenant.Query().Exist(ctx)
	// 原有企业不允许通过初始化再次分配管理员。
	if err != nil {
		return Account{}, err
	}
	if exists {
		return Account{}, errors.New("该库已存在企业，禁止重复初始化")
	}
	hash, err := password.NewBCryptCrypto().Encrypt(secret)
	// 必须在保存账号前完成加密。
	if err != nil {
		return Account{}, err
	}
	return createAccount(ctx, tx, name, hash)
}

// 以同一事务创建账号、凭据、成员和失效版本。
func createAccount(ctx context.Context, tx *ent.Tx, name, hash string) (Account, error) {
	var a Account
	org, err := tx.Tenant.Create().SetName("本地验收企业").SetCode("plat-local").
		SetStatus(tenant.StatusOn).SetAuditStatus(tenant.AuditStatusApproved).Save(ctx)
	if err != nil {
		return a, err
	}
	// 租户创建后再建立管理员平台账号。
	a.TenantID = org.ID
	u, err := tx.User.Create().SetTenantID(org.ID).SetUsername(name).SetRealname("平台管理员").Save(ctx)
	if err != nil {
		return a, err
	}
	a.UserID = u.ID
	err = tx.UserCredential.Create().SetTenantID(org.ID).SetUserID(u.ID).SetIdentifier(name).
		SetIsPrimary(true).SetCredential(hash).Exec(ctx)
	if err != nil {
		return a, err
	}
	return bindMember(ctx, tx, a)
}

// bindMember 初始化同一个账号的失效版本和企业成员关系。
func bindMember(ctx context.Context, tx *ent.Tx, a Account) (Account, error) {
	if err := tx.HcmAccountEpoch.Create().SetID(int64(a.UserID)).Exec(ctx); err != nil {
		return a, err
	}
	// 身份与该企业的当前主成员必须对应。
	m, err := tx.Membership.Create().SetTenantID(a.TenantID).SetUserID(a.UserID).SetIsPrimary(true).Save(ctx)
	if err == nil {
		a.MembershipID = m.ID
	}
	return a, err
}

// BindAdmin 为隔离测试建立平台关系，本身不授予任何账套。
func (d *Database) BindAdmin(ctx context.Context, a Account) error {
	ctx = viewer.NewSystemViewerContext(ctx)
	tx, err := d.Client.Tx(ctx)
	// 不可分开写入管理员关系与企业主账号。
	if err != nil {
		return err
	}
	defer cleanup.Finish(tx.Rollback)
	if _, err = BindInTx(ctx, tx, a); err != nil {
		return err
	}
	return tx.Commit()
}

// BindInTx 在调用方事务中绑定首名成员并返回受保护角色标识。
func BindInTx(ctx context.Context, tx *ent.Tx, a Account) (uint32, error) {
	r, err := tx.Role.Query().Where(role.TenantIDEQ(a.TenantID), role.IsProtectedEQ(true), role.CodeEQ("platform:admin")).Only(ctx)
	// 角色目录缺失或歧义时不允许绑定。
	if err != nil {
		return 0, err
	}
	err = tx.MembershipRole.Create().SetTenantID(a.TenantID).SetMembershipID(a.MembershipID).
		SetRoleID(r.ID).SetStatus(membershiprole.StatusActive).SetIsPrimary(true).Exec(ctx)
	// 关联成功后再写企业管理员，任何一步失败由调用方回滚。
	if err != nil {
		return 0, err
	}
	return r.ID, tx.Tenant.UpdateOneID(a.TenantID).SetAdminUserID(a.UserID).Exec(ctx)
}
