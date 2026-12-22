// 身份仓储使用隔离的内存库，临时密钥及口令仅在测试进程中生成。
package identity

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"errors"
	"testing"
	"time"

	// 使用同一套平台凭据算法和数据模型。
	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	platformcrypto "github.com/tx7do/go-utils/crypto"
	"github.com/tx7do/go-utils/password"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/enttest"
	"go-wind-admin/pkg/entgo/viewer"
	_ "modernc.org/sqlite"
)

// fixture 保存本次测试的本地上下文。
type fixture struct {
	ctx      context.Context // 用例上下文。
	db       *ent.Client     // 测试内存库。
	manager  *Manager        // 独立会话管理器。
	key      string          // 动态平台密钥。
	name     string          // 合成账号。
	secret   string          // 仅用于本次测试的随机密码。
	tenantID uint32          // 企业。
	userID   uint32          // 用户。
	memberID uint32          // 成员。
}

// expect 核对业务错误，不输出原请求。
func expect(t *testing.T, err, want error) {
	t.Helper()
	// 保证拒绝原因符合约定。
	if !errors.Is(err, want) {
		t.Fatalf("结果为 %v，预期 %v", err, want)
	}
}

// memory 使用单连接，避免内存库在连接间分离。
func memory(t *testing.T) *ent.Client {
	t.Helper()
	db, err := sql.Open("sqlite", ":memory:?_pragma=foreign_keys(1)")
	expect(t, err, nil)
	db.SetMaxOpenConns(1)
	// 使用与应用相同的 Ent 模型。
	client := enttest.NewClient(t, enttest.WithOptions(ent.Driver(entsql.OpenDB(dialect.SQLite, db))))
	t.Cleanup(func() { expect(t, client.Close(), nil) })
	return client
}

// newFixture 创建当前企业和独立随机凭据。
func newFixture(t *testing.T) fixture {
	t.Helper()
	key, err := platformcrypto.GenerateAESKey(32)
	expect(t, err, nil)
	f := fixture{ctx: viewer.NewSystemViewerContext(t.Context()), db: memory(t), key: string(key), name: rand.Text(), secret: rand.Text()}
	// 提供真实的租户、用户和失效版本。
	f.tenantID = f.db.Tenant.Create().SetCode(rand.Text()).SetName(rand.Text()).SetStatus("ON").SaveX(f.ctx).ID
	f.userID = f.db.User.Create().SetTenantID(f.tenantID).SetUsername(f.name).SetRealname("测试人员").SetStatus("NORMAL").SaveX(f.ctx).ID
	f.db.HcmAccountEpoch.Create().SetID(int64(f.userID)).SetVersion(1).SaveX(f.ctx)
	f.createCredential(t)
	f.memberID = f.db.Membership.Create().SetTenantID(f.tenantID).SetUserID(f.userID).SetStatus("ACTIVE").SetIsPrimary(true).SaveX(f.ctx).ID
	f.manager = New(f.db, f.key)
	return f
}

// createCredential 测试降低 BCrypt 成本，不改变产品校验方式。
func (f fixture) createCredential(t *testing.T) {
	t.Helper()
	hash, err := password.NewBCryptCrypto(4).Encrypt(f.secret)
	expect(t, err, nil)
	// 写入原平台凭据行。
	f.db.UserCredential.Create().SetUserID(f.userID).SetTenantID(f.tenantID).
		SetIdentifier(f.name).SetCredentialType("PASSWORD_HASH").SetIdentityType("USERNAME").
		SetCredential(hash).SetStatus("ENABLED").SaveX(f.ctx)
}

// encrypt 显式使用密钥前 16 字节，与底座默认 IV 对照。
func (f fixture) encrypt(t *testing.T, secret string) string {
	t.Helper()
	raw, err := platformcrypto.AesEncrypt([]byte(secret), []byte(f.key), []byte(f.key[:16]))
	expect(t, err, nil)
	return base64.StdEncoding.EncodeToString(raw)
}

// login 登录并检查响应不缺少令牌及有效期。
func (f fixture) login(t *testing.T) Tokens {
	t.Helper()
	tok, err := f.manager.Login(f.ctx, f.name, f.encrypt(t, f.secret))
	expect(t, err, nil)
	// 两类令牌必须隔离。
	if tok.Access == "" || tok.Refresh == "" || tok.Access == tok.Refresh || tok.ExpiresIn <= 0 || tok.RefreshExpiresIn <= tok.ExpiresIn {
		t.Fatal("会话签发结果有误")
	}
	return tok
}

// TestLoginAccount 正常密码从平台凭据解析到账户，未获角色时没有管理权。
func TestLoginAccount(t *testing.T) {
	f := newFixture(t)
	tok := f.login(t)
	a, err := f.manager.Resolve(f.ctx, tok.Access)
	expect(t, err, nil)
	// 真实账号和成员必须匹配。
	if a.UserID != f.userID || a.TenantID != f.tenantID || a.MembershipID != f.memberID || a.Admin || len(a.Roles) > 0 || a.Username != f.name {
		t.Fatal("未匹配当前成员或存在默认权限")
	}
	// 不允许将刷新凭据当作登录会话。
	_, err = f.manager.Resolve(f.ctx, tok.Refresh)
	expect(t, err, ErrUnauthenticated)
}

// TestLoginReject 不允许明文、无效密文和错误密码，锁定账号不签发会话。
func TestLoginReject(t *testing.T) {
	f := newFixture(t)
	// 合成错误口令和非协议输入。
	for _, input := range []string{"", f.secret, f.encrypt(t, rand.Text())} {
		_, err := f.manager.Login(f.ctx, f.name, input)
		expect(t, err, ErrUnauthenticated)
	}
	// 已锁定账号即使密码正确也不能进入。
	f.db.User.UpdateOneID(f.userID).SetLockedUntil(time.Now().Add(time.Hour)).SaveX(f.ctx)
	_, err := f.manager.Login(f.ctx, f.name, f.encrypt(t, f.secret))
	expect(t, err, ErrUnauthenticated)
}
