// 限速用例共用的内存库、可推进时钟和请求替身，账号与口令每次随机生成。
package service

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"errors"
	"net/netip"
	"sync/atomic"
	"testing"
	"time"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	kerr "github.com/go-kratos/kratos/v2/errors"
	"github.com/go-kratos/kratos/v2/transport"
	"github.com/stretchr/testify/require"
	// 使用同一套平台凭据算法和数据模型。
	platformcrypto "github.com/tx7do/go-utils/crypto"
	"github.com/tx7do/go-utils/password"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/enttest"
	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/app/admin/service/internal/identity"
	"go-wind-admin/app/admin/service/internal/throttle"
	"go-wind-admin/pkg/entgo/viewer"
	_ "modernc.org/sqlite"
)

// 文档保留地址，分别代表本人和他人。
const (
	gateOwnerAddr = "203.0.113.1"
	gateOtherAddr = "198.51.100.1"
)

// gateCall 提供登录请求头并记下应答头，不发起网络请求。
type gateCall struct {
	transport.Transporter
	transport.Header
	token string // 当前访问令牌。
	retry string // 本次应答写入的重试秒数。
}

// RequestHeader 与 HTTP 使用同一 Authorization 入口。
func (c *gateCall) RequestHeader() transport.Header { return c }

// ReplyHeader 记录服务写入的应答头。
func (c *gateCall) ReplyHeader() transport.Header { return c }

// Get 只提供登录令牌。
func (c *gateCall) Get(name string) string {
	if name == "Authorization" {
		return "Bearer " + c.token
	}
	return ""
}

// Set 只关心重试秒数。
func (c *gateCall) Set(name, value string) {
	if name == "Retry-After" {
		c.retry = value
	}
}

// gateFixture 一份独立平台及其受控故障。
type gateFixture struct {
	db       *ent.Client  // 内存库。
	platform *Platform    // 被测平台。
	key      string       // 随机传输密钥。
	elapsed  atomic.Int64 // 时钟已推进的纳秒数。
	lookups  atomic.Int64 // 实际查询账号的次数，受限请求不应增加。
	broken   atomic.Bool  // 模拟数据库故障。
}

// newGateFixture 建立只有空表的平台，并替换为可推进的时钟。
func newGateFixture(t *testing.T) *gateFixture {
	t.Helper()
	conn, err := sql.Open("sqlite", ":memory:?_pragma=foreign_keys(1)")
	require.NoError(t, err)
	// 单连接避免内存库在连接间分离。
	conn.SetMaxOpenConns(1)
	client := enttest.NewClient(t, enttest.WithOptions(ent.Driver(entsql.OpenDB(dialect.SQLite, conn))))
	t.Cleanup(func() { require.NoError(t, client.Close()) })
	f := &gateFixture{db: client, key: rand.Text()[:16]}
	client.User.Intercept(f.watch(&f.lookups))
	client.UserCredential.Intercept(f.watch(new(atomic.Int64)))
	auth := identity.New(client, f.key)
	f.platform = NewPlatform(auth, nil, nil, Management{Directory: directory.NewWithMode(client, auth, directory.LegacyMode)})
	// 正式装配必须自带限速，随后才替换时钟。
	require.NotNil(t, f.platform.gate)
	start := time.Date(2027, 1, 1, 9, 0, 0, 0, time.UTC)
	f.platform.gate = throttle.NewGate(func() time.Time { return start.Add(time.Duration(f.elapsed.Load())) })
	return f
}

// watch 统计查询次数，并按开关返回受控故障。
func (f *gateFixture) watch(count *atomic.Int64) ent.Interceptor {
	return ent.InterceptFunc(func(next ent.Querier) ent.Querier {
		return ent.QuerierFunc(func(ctx context.Context, q ent.Query) (ent.Value, error) {
			count.Add(1)
			if f.broken.Load() {
				return nil, errors.New("synthetic-database-failure")
			}
			return next.Query(ctx, q)
		})
	})
}

// advance 推进限速时钟。
func (f *gateFixture) advance(d time.Duration) { f.elapsed.Add(int64(d)) }

// account 建立可以正常登录的合成账号，返回其口令。
func (f *gateFixture) account(t *testing.T, name string) string {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	secret := rand.Text()
	// 测试降低 BCrypt 成本，不改变产品校验方式。
	hash, err := password.NewBCryptCrypto(4).Encrypt(secret)
	require.NoError(t, err)
	tenant := f.db.Tenant.Create().SetCode(rand.Text()).SetName(rand.Text()).SetStatus("ON").SaveX(ctx).ID
	id := f.db.User.Create().SetTenantID(tenant).SetUsername(name).SetRealname("测试人员").SetStatus("NORMAL").SaveX(ctx).ID
	f.db.HcmAccountEpoch.Create().SetID(int64(id)).SetVersion(1).SaveX(ctx)
	f.db.UserCredential.Create().SetUserID(id).SetTenantID(tenant).SetIdentifier(name).SetCredentialType("PASSWORD_HASH").
		SetIdentityType("USERNAME").SetCredential(hash).SetStatus("ENABLED").SaveX(ctx)
	f.db.Membership.Create().SetTenantID(tenant).SetUserID(id).SetStatus("ACTIVE").SetIsPrimary(true).SaveX(ctx)
	return secret
}

// seal 按平台协议加密口令。
func (f *gateFixture) seal(t *testing.T, secret string) string {
	t.Helper()
	raw, err := platformcrypto.AesEncrypt([]byte(secret), []byte(f.key), []byte(f.key))
	require.NoError(t, err)
	return base64.StdEncoding.EncodeToString(raw)
}

// gateAnswer 调用方能看到的全部结果。
type gateAnswer struct {
	code    int32  // 状态码，成功为零。
	reason  string // 原因码。
	message string // 提示。
	retry   string // 重试秒数。
}

// gateContext 组合来源地址和请求替身，空地址表示取不到来源。
func gateContext(t *testing.T, addr string, call *gateCall) context.Context {
	t.Helper()
	ctx := transport.NewServerContext(t.Context(), call)
	if addr == "" {
		return ctx
	}
	return throttle.With(ctx, netip.MustParseAddr(addr))
}

// answer 汇总错误和应答头。
func answer(err error, call *gateCall) gateAnswer {
	if err == nil {
		return gateAnswer{retry: call.retry}
	}
	e := kerr.FromError(err)
	return gateAnswer{code: e.Code, reason: e.Reason, message: e.Message, retry: call.retry}
}

// login 以指定来源提交一次口令登录。
func (f *gateFixture) login(t *testing.T, addr, name, sealed string) (*api.TokenReply, gateAnswer) {
	t.Helper()
	call := &gateCall{}
	out, err := f.platform.Login(gateContext(t, addr, call), &api.LoginRequest{GrantType: "password", Username: name, Password: sealed})
	return out, answer(err, call)
}

// wrong 连续提交错误口令，返回各状态码出现的次数。
func (f *gateFixture) wrong(t *testing.T, addr, name string, times int) map[int32]int {
	t.Helper()
	codes := map[int32]int{}
	sealed := f.seal(t, rand.Text())
	for range times {
		_, got := f.login(t, addr, name, sealed)
		codes[got.code]++
	}
	return codes
}

// refresh 以指定来源续期一次。
func (f *gateFixture) refresh(t *testing.T, addr, token string) (*api.TokenReply, gateAnswer) {
	t.Helper()
	call := &gateCall{}
	out, err := f.platform.Refresh(gateContext(t, addr, call), &api.RefreshRequest{GrantType: "refresh_token", RefreshToken: token})
	return out, answer(err, call)
}

// consume 以指定来源提交一次合成激活票据。
func (f *gateFixture) consume(t *testing.T, addr, number string) gateAnswer {
	t.Helper()
	call := &gateCall{}
	_, err := f.platform.ConsumeActivation(gateContext(t, addr, call), &api.ActivationConsumeRequest{
		IssueNo: number, Token: rand.Text(), Password: f.seal(t, rand.Text()), RequestId: rand.Text()})
	return answer(err, call)
}
