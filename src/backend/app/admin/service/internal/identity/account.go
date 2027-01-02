// Package identity 用平台证据解析账号和企业成员。内部错误只返回安全分类，不外传凭据。
package identity

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"go-wind-admin/app/admin/service/internal/loginname"

	platformcrypto "github.com/tx7do/go-utils/crypto"
	"github.com/tx7do/go-utils/password"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/membership"
	_ "go-wind-admin/app/admin/service/internal/data/ent/runtime" // 注册底座校验器及默认值。
	"go-wind-admin/app/admin/service/internal/data/ent/tenant"
	"go-wind-admin/app/admin/service/internal/data/ent/user"
	"go-wind-admin/app/admin/service/internal/data/ent/usercredential"
)

var (
	// ErrUnauthenticated 统一处理身份、凭据、令牌和账号状态拒绝。
	ErrUnauthenticated = errors.New("IDENTITY_UNAUTHENTICATED")
	// ErrUnavailable 由服务入口记录受限错误类别，禁止输出数据源和凭据。
	ErrUnavailable = errors.New("IDENTITY_UNAVAILABLE")
)

// Actor 保存当前请求获准使用的账号上下文。业务授权仍须逐笔核验。
type Actor struct {
	entryOnly          bool         // 仅供签发时记录用途，不向普通调用者授予此身份。
	SelectionEnabled   bool         // 整合装配开启本人选账。
	Books              []BookOption // 管理资格或实际可办业务形成的候选。
	MustReselect       bool         // 已选资格失效后禁止自动切换。
	Choice             *BookContext // 随当前会话轮换失效的选账依据。
	ManagementState    string       // 受保护预设的实际范围状态，仅用于页面提示。
	ManagementBookName string       // 当前账套名称仅供本人显示。
	BookID             int64        // 当前有效账套，无选择时为零。
	Epoch              int64        // 已由会话验证的账号失效版本。
	UserID             uint32       // 当前平台账号。
	TenantID           uint32       // 当前企业。
	MembershipID       uint32       // 无唯一有效成员时为零。
	Username           string       // 平台登录名。
	Realname           string       // 账号显示名。
	Roles              []string     // 当前有效的角色稳定编码。
	Admin              bool         // 系统配置权限，不自动开放业务数据。
}

// account 只在当前调用中持有查到的凭据。
type account struct {
	actor Actor  // 当前身份。
	hash  string // 平台 BCrypt 密文。
}

// queryError 账号缺失、歧义统一拒绝，底层连接错误不泄露给调用者。
func queryError(err error) error {
	// 仅把明确的身份查询失败映射为未登录。
	if ent.IsNotFound(err) || ent.IsNotSingular(err) {
		return ErrUnauthenticated
	}
	return ErrUnavailable
}

// loginAccount 只按平台用户名取对应的企业账号。
func (m *Manager) loginAccount(ctx context.Context, name string) (account, error) {
	// 不允许配置异常时回退到明文验证。
	if m.db == nil || !m.validKey() {
		return account{}, ErrUnavailable
	}
	// 登录名按输入精确匹配。
	if !loginname.Valid(name) {
		return account{}, ErrUnauthenticated
	}
	u, err := m.db.User.Query().Where(user.UsernameEQ(name), user.DeletedAtIsNil(), user.StatusEQ("NORMAL")).Only(ctx)
	// 仅支持唯一、未删除的用户名。
	if err != nil {
		return account{}, queryError(err)
	}
	return m.accountFor(ctx, u)
}

// signIn 在校验口令前记录原始绑定，避免续接到校验期间变更的身份。
func (m *Manager) signIn(ctx context.Context, name, encoded string) (session, error) {
	a, err := m.loginAccount(ctx, name)
	// 只接受平台有效账号。
	if err != nil {
		return session{}, err
	}
	version, err := m.loadStamp(ctx, a.actor.UserID)
	// 缺失撤销依据的账号不能签发会话。
	if err != nil {
		return session{}, err
	}
	// 不允许空口令、非法密文或超长输入。
	if len(encoded) > 128 || !m.verify(encoded, a.hash) {
		return session{}, ErrUnauthenticated
	}
	return session{userID: a.actor.UserID, tenantID: a.actor.TenantID, hash: a.signature(), stamp: version}, nil
}

// validKey 解密密钥由部署环境按应用实例注入。
func (m *Manager) validKey() bool {
	n := len(m.key)
	return n == 16 || n == 24 || n == 32
}

// verify 拒绝无效密文、空口令或超过 BCrypt 上限的输入。
func (m *Manager) verify(encoded, hash string) bool {
	plain := m.passwordBytes(encoded)
	defer clear(plain)
	// 登录延续现有账号规则。
	if len(plain) == 0 {
		return false
	}
	ok, err := password.NewBCryptCrypto().Verify(string(plain), hash)
	return err == nil && ok
}

// passwordBytes 统一解析平台口令传输格式。由调用方在使用后清零。
func (m *Manager) passwordBytes(encoded string) []byte {
	// 先限制解码前长度。
	if len(encoded) == 0 || len(encoded) > 128 {
		return nil
	}
	raw, err := base64.StdEncoding.Strict().DecodeString(encoded)
	if err != nil || encoded != base64.StdEncoding.EncodeToString(raw) {
		return nil
	}
	// 兼容平台既有传输配置，不回显传输内容。
	plain, err := platformcrypto.AesDecrypt(raw, m.key, nil)
	if err != nil || len(plain) > 72 {
		clear(plain)
		return nil
	}
	return plain
}

// OnboardPassword 在预览时完成慢散列，确认阶段无需保留明文或传输密文。
func (m *Manager) OnboardPassword(encoded string) (string, error) {
	plain := m.passwordBytes(encoded)
	defer clear(plain)
	// 初设口令按字节核验，保留有意义的空白。
	if len(plain) < 12 || len(bytes.TrimSpace(plain)) == 0 {
		return "", ErrUnauthenticated
	}
	return password.NewBCryptCrypto().Encrypt(string(plain))
}

// SamePassword 比较两段传输密文里的口令是否相同，任何一段不合规则都算不同。
func (m *Manager) SamePassword(one, two string) bool {
	a, b := m.passwordBytes(one), m.passwordBytes(two)
	defer clear(a)
	defer clear(b)
	return len(a) > 0 && subtle.ConstantTimeCompare(a, b) == 1
}

// accountFor 由账号反查同一企业下的有效用户名凭据。
func (m *Manager) accountFor(ctx context.Context, u *ent.User) (account, error) {
	// 复核身份、锁定和企业归属。
	if u.Username == nil || u.TenantID == nil || *u.TenantID == 0 || u.LockedUntil != nil && m.now().Before(*u.LockedUntil) {
		return account{}, ErrUnauthenticated
	}
	a := Actor{UserID: u.ID, TenantID: *u.TenantID, Username: *u.Username}
	// 真实姓名为空时允许空显示值。
	if u.Realname != nil {
		a.Realname = *u.Realname
	}
	// 账号启用不能替代企业范围检查。
	if err := m.checkTenant(ctx, a.TenantID); err != nil {
		return account{}, err
	}
	return m.withCredential(ctx, a)
}

// checkTenant 在登录及后续请求按当前企业状态复验。
func (m *Manager) checkTenant(ctx context.Context, id uint32) error {
	t, err := m.db.Tenant.Query().Where(tenant.IDEQ(id), tenant.DeletedAtIsNil(), tenant.StatusEQ("ON")).Only(ctx)
	// 未启用或已失效的企业不可继续使用会话。
	if err != nil {
		return queryError(err)
	}
	// 到期时刻不再允许访问。
	if t.ExpiredAt != nil && !m.now().Before(*t.ExpiredAt) {
		return ErrUnauthenticated
	}
	return nil
}

// withCredential 仅选择用户名对应的一条企业内有效口令凭据。
func (m *Manager) withCredential(ctx context.Context, a Actor) (account, error) {
	c, err := m.db.UserCredential.Query().Where(usercredential.TenantID(a.TenantID),
		usercredential.UserID(a.UserID), usercredential.IdentifierEQ(a.Username),
		usercredential.IdentityTypeEQ("USERNAME"), usercredential.CredentialTypeEQ("PASSWORD_HASH"),
		usercredential.DeletedAtIsNil(), usercredential.StatusEQ("ENABLED")).Only(ctx)
	// 多凭据歧义或空散列拒绝使用。
	if err != nil {
		return account{}, queryError(err)
	}
	// 空凭据不允许通过。
	if c.Credential == nil || *c.Credential == "" {
		return account{}, ErrUnauthenticated
	}
	return account{actor: a, hash: *c.Credential}, nil
}

// currentMember 仅返回当前有效且唯一可选的成员关系，零表示受限上下文。
func (m *Manager) currentMember(ctx context.Context, a Actor) (uint32, error) {
	now := m.now()
	ids, err := m.db.Membership.Query().Where(membership.UserID(a.UserID), membership.TenantID(a.TenantID),
		membership.StatusEQ("ACTIVE"), membership.DeletedAtIsNil(),
		membership.Or(membership.StartAtIsNil(), membership.StartAtLTE(now)),
		membership.Or(membership.EndAtIsNil(), membership.EndAtGT(now))).Limit(2).IDs(ctx)
	// 依赖故障不得退回历史成员。
	if err != nil {
		return 0, queryError(err)
	}
	// 企业内应只有一条成员关系，缺失或有歧义都不开放管理范围。
	if len(ids) != 1 {
		return 0, nil
	}
	return ids[0], nil
}

// signature 仅在内存中保存凭据变更标识，不保存原始口令及散列文本。
func (a account) signature() [32]byte { return sha256.Sum256([]byte(a.hash)) }

// CheckCredential 仅核验原登录方式是否仍可用，开通服务不能取得凭据或签发会话。
func CheckCredential(ctx context.Context, db *ent.Client, a Actor) error {
	if db == nil || a.TenantID == 0 || a.UserID == 0 || a.Username == "" {
		return ErrUnauthenticated
	}
	_, err := (&Manager{db: db}).withCredential(ctx, a)
	return err
}
