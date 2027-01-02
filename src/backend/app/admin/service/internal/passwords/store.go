// Package passwords 本人改密码、管理员当面发重置凭据、本人用凭据设新密码。
// 三种办理都先锁账号代次行，再复核，最后在同一事务改口令记录并写业务记录。
package passwords

import (
	"context"
	"errors"
	"time"

	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	cred "go-wind-admin/app/admin/service/internal/data/ent/usercredential"
	"go-wind-admin/app/admin/service/internal/identity"
	"go-wind-admin/app/admin/service/internal/roles"
)

// 业务拒绝，文字即日志中的原因。
var (
	ErrInvalid  = errors.New("invalid")  // 缺项或过长。
	ErrWeak     = errors.New("weak")     // 新密码不合规则。
	ErrSame     = errors.New("same")     // 新旧密码相同。
	ErrTicket   = errors.New("ticket")   // 凭据不能用，不区分原因。
	ErrSelf     = errors.New("self")     // 管理员给自己发凭据。
	ErrDisabled = errors.New("disabled") // 账号已停用。
	ErrDeparted = errors.New("departed") // 本人已离职。
	ErrAdmin    = errors.New("admin")    // 对方也是系统管理员。
	ErrMissing  = errors.New("missing")  // 没有可以重置的登录账号。
)

// Store 口令记录的读写。口令、凭据和摘要都不写日志。
type Store struct {
	db   *ent.Client       // 平台数据源。
	auth *identity.Manager // 生成散列，并在锁内复核本人。
}

// New 与登录共用同一数据源和会话管理器。
func New(db *ent.Client, auth *identity.Manager) *Store { return &Store{db: db, auth: auth} }

// Hash 按首次设密码的同一规则核对并生成散列：12 到 72 字节，不能全是空白。
func (s *Store) Hash(encoded string) (string, error) {
	hash, err := s.auth.OnboardPassword(encoded)
	// 这里没有身份可言，不能当成登录失效。
	if errors.Is(err, identity.ErrUnauthenticated) {
		return "", ErrWeak
	}
	return hash, err
}

// account 正在办理的账号，口令记录按它的登录名查。
type account struct {
	tenant uint32 // 企业。
	user   uint32 // 账号。
	name   string // 登录名。
}

// credential 账号的口令记录。查询条件与登录相同，只是不要求已启用。
func (a account) credential(q *ent.UserCredentialQuery) *ent.UserCredentialQuery {
	return q.Where(cred.TenantID(a.tenant), cred.UserID(a.user), cred.Identifier(a.name),
		cred.IdentityTypeEQ(cred.IdentityTypeUsername), cred.CredentialTypeEQ(cred.CredentialTypePasswordHash), cred.DeletedAtIsNil())
}

// endLogins 账号升一代，此前签发的登录、飞书登录和 AI 工具的令牌全部失效，还在途中的写入也会被拒绝。
// 有效的入职单先跟着升代，本人重新登录后仍能接着填。
func (a account) endLogins(ctx context.Context, tx *ent.Tx, at time.Time) error {
	if err := data.KeepEntries(ctx, tx, int64(a.tenant), []int64{int64(a.user)}); err != nil {
		return err
	}
	return tx.HcmAccountEpoch.UpdateOneID(int64(a.user)).AddVersion(1).SetInvalidatedAt(at).Exec(ctx)
}

// databaseTime 有效期和失效时间都按数据库时间算，不受多台机器时钟差影响。
func databaseTime(ctx context.Context, tx *ent.Tx, tenant uint32) (time.Time, error) {
	return roles.CurrentTime(ctx, tx, tenant)
}
