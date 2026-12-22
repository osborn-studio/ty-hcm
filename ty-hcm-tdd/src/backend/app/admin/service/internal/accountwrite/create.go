// 新建账号：平台账号、主凭据、失效版本和有效主成员，不含角色和任何业务权限。
package accountwrite

import (
	"context"
	"strings"
	"unicode/utf8"

	crudViewer "github.com/tx7do/go-crud/viewer"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/membership"
	"go-wind-admin/app/admin/service/internal/data/ent/tenant"
	"go-wind-admin/app/admin/service/internal/data/ent/user"
	"go-wind-admin/app/admin/service/internal/data/ent/usercredential"
	"go-wind-admin/app/admin/service/internal/loginname"
	entViewer "go-wind-admin/pkg/entgo/viewer"
	"golang.org/x/crypto/bcrypt"
)

// create 在调用方事务内依次写入账号、主凭据、失效版本和主成员，返回数据库分配的账号标识。
func create(ctx context.Context, tx *ent.Tx, in Input) (uint32, error) {
	// 所有前置核验均在首笔写入之前完成。
	if err := validateCreate(ctx, tx, in); err != nil {
		return 0, err
	}
	u, err := newUser(ctx, tx, in)
	// 账号未建立时不写入任何附属记录。
	if err != nil {
		return 0, err
	}
	// 附属记录任一失败都交由调用方整体回滚。
	if err = newCredential(ctx, tx, in, u.ID); err != nil {
		return 0, err
	}
	if err = tx.HcmAccountEpoch.Create().SetID(int64(u.ID)).Exec(ctx); err != nil {
		return 0, err
	}
	return u.ID, newMembership(ctx, tx, in, u.ID)
}

// validateCreate 按固定开户契约检查输入、视图、企业和登录名。
func validateCreate(ctx context.Context, tx *ent.Tx, in Input) error {
	// 输入和视图先于数据库访问核验。
	if !createInputOK(tx, in) {
		return ErrInvalid
	}
	if !createViewOK(ctx, in.TenantID) {
		return ErrForbidden
	}
	if err := checkTenant(ctx, tx, in); err != nil {
		return err
	}
	// 全局判重不能受成员视图的数据过滤影响。
	return checkDuplicate(ctx, tx, in.Username)
}

// createInputOK 拒绝开户夹带其他动作的标识、版本或人员字段。
func createInputOK(tx *ent.Tx, in Input) bool {
	// 姓名按字符计数，登录名沿用统一登录入口的字节规则。
	nameOK := strings.TrimSpace(in.Realname) == in.Realname && in.Realname != "" &&
		utf8.ValidString(in.Realname) && !strings.ContainsRune(in.Realname, 0) && utf8.RuneCountInString(in.Realname) <= 64
	return tx != nil && in.Action == "CREATE" && in.TenantID != 0 && !in.At.IsZero() &&
		in.UserID == 0 && in.MembershipID == 0 && in.ExpectedVersion == 0 && in.PersonKey == "" && in.EvidenceRef == "" &&
		loginname.Valid(in.Username) && nameOK && bcryptOK(in.PasswordHash)
}

// bcryptOK 严格检查散列长度、版本、成本和 Base64 字符集。
func bcryptOK(hash string) bool {
	prefix := strings.HasPrefix(hash, "$2a$") || strings.HasPrefix(hash, "$2b$") || strings.HasPrefix(hash, "$2y$")
	_, err := bcrypt.Cost([]byte(hash))
	// 标准 BCrypt 散列固定为 60 字节，盐与摘要共 53 字节。
	if len(hash) != 60 || !prefix || err != nil {
		return false
	}
	for i := 7; i < len(hash); i++ {
		// 非 BCrypt Base64 字符一律拒绝。
		if !bcryptChar(hash[i]) {
			return false
		}
	}
	return true
}

// bcryptChar 判断一个字节是否属于 BCrypt Base64 字符集。
func bcryptChar(b byte) bool {
	return b >= 'A' && b <= 'Z' || b >= 'a' && b <= 'z' || b >= '0' && b <= '9' || b == '.' || b == '/'
}

// createViewOK 成员视图只能向本企业写入，系统视图由外层受控流程提供。
func createViewOK(ctx context.Context, tenantID uint32) bool {
	v := crudViewer.MustFromContext(ctx)
	return !v.IsTenantContext() || v.TenantID() == uint64(tenantID)
}

// checkTenant 只允许在现存、启用、未删除且未到期的企业办理账号写入。
func checkTenant(ctx context.Context, tx *ent.Tx, in Input) error {
	t, err := tx.Tenant.Get(entViewer.NewSystemViewerContext(ctx), in.TenantID)
	// 不存在和不可用均不暴露额外企业信息。
	if ent.IsNotFound(err) {
		return ErrForbidden
	}
	if err != nil {
		return err
	}
	valid := t.DeletedAt == nil && t.Status != nil && *t.Status == tenant.StatusOn &&
		(t.ExpiredAt == nil || t.ExpiredAt.After(in.At))
	if !valid {
		return ErrForbidden
	}
	return nil
}

// checkDuplicate 检查所有企业内未删除账号的精确登录名。
func checkDuplicate(ctx context.Context, tx *ent.Tx, name string) error {
	exists, err := tx.User.Query().Where(user.UsernameEQ(name), user.DeletedAtIsNil()).Exist(entViewer.NewSystemViewerContext(ctx))
	if err != nil {
		return err
	}
	// 同名占用统一按冲突处理，不返回占用者资料。
	if exists {
		return ErrConflict
	}
	return nil
}

// newUser 在指定企业建立正常状态的平台账号，登录名和姓名取自显式输入。
func newUser(ctx context.Context, tx *ent.Tx, in Input) (*ent.User, error) {
	return tx.User.Create().SetTenantID(in.TenantID).SetUsername(in.Username).SetRealname(in.Realname).
		SetStatus(user.StatusNormal).Save(ctx)
}

// newCredential 写入以登录名为标识的用户名口令主凭据，启用且保存传入的散列。
func newCredential(ctx context.Context, tx *ent.Tx, in Input, uid uint32) error {
	return tx.UserCredential.Create().SetTenantID(in.TenantID).SetUserID(uid).SetIdentifier(in.Username).
		SetIdentityType(usercredential.IdentityTypeUsername).SetCredentialType(usercredential.CredentialTypePasswordHash).
		SetCredential(in.PasswordHash).SetIsPrimary(true).SetStatus(usercredential.StatusEnabled).Exec(ctx)
}

// newMembership 在该企业建立自办理时刻起生效、没有截止的主成员。
func newMembership(ctx context.Context, tx *ent.Tx, in Input, uid uint32) error {
	return tx.Membership.Create().SetTenantID(in.TenantID).SetUserID(uid).SetIsPrimary(true).
		SetStatus(membership.StatusActive).SetStartAt(in.At).SetAssignedAt(in.At).Exec(ctx)
}
