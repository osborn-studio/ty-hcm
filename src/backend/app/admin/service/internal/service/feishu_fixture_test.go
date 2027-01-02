// 飞书用例共用的平台、模拟飞书和日志捕获，沿用限速用例的内存库。
package service

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"log"
	"testing"

	klog "github.com/go-kratos/kratos/v2/log"
	"github.com/stretchr/testify/require"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	// 账号和口令沿用限速用例的内存库。
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/user"
	"go-wind-admin/app/admin/service/internal/feishu"
	"go-wind-admin/app/admin/service/internal/feishu/feishutest"
	"go-wind-admin/pkg/entgo/viewer"
)

// feishuFixture 已开启飞书登录的平台，含一个可以用口令登录的本人账号。
type feishuFixture struct {
	*gateFixture
	remote *feishutest.Server // 模拟飞书。
	config feishu.Config      // 当前配置。
	userID uint32             // 本人账号。
	sealed string             // 本人加密后的口令。
	secret string             // 本人口令原文，只用来搜日志。
}

// newFeishuFixture 建立账号后再按其企业开启飞书登录。
func newFeishuFixture(t *testing.T) *feishuFixture {
	t.Helper()
	f := &feishuFixture{gateFixture: newGateFixture(t), remote: feishutest.New(t)}
	f.secret = f.account(t, "owner")
	f.sealed = f.seal(t, f.secret)
	owner := f.db.User.Query().Where(user.Username("owner")).OnlyX(f.system(t))
	f.userID = owner.ID
	f.config = feishu.Config{AppID: feishutest.AppID, Secret: feishu.Secret(f.remote.Secret), TenantKey: feishutest.TenantKey,
		TenantID: *owner.TenantID, PublicURL: feishutest.PublicURL}
	f.platform.Feishu = feishu.New(f.db, f.config, f.remote)
	return f
}

// system 测试准备数据使用的系统上下文。
func (f *feishuFixture) system(t *testing.T) context.Context {
	t.Helper()
	return viewer.NewSystemViewerContext(t.Context())
}

// person 合成的本公司飞书成员。
func person() feishutest.Person {
	return feishutest.Person{OpenID: "ou_" + rand.Text(), TenantKey: feishutest.TenantKey, Name: "示例甲"}
}

// link 直接写入一条有效绑定，平台标识与当前应用一致。
func (f *feishuFixture) link(t *testing.T, userID uint32, openID string) uint32 {
	t.Helper()
	return f.db.UserCredential.Create().SetTenantID(f.config.TenantID).SetUserID(userID).SetIdentityType("ENTERPRISE_SSO").
		SetCredentialType("SSO_TOKEN").SetProvider("feishu-" + feishu.Digest(feishutest.AppID)[:12]).SetProviderAccountID(openID).
		SetIdentifier(openID).SetIsPrimary(false).SetStatus("ENABLED").SaveX(f.system(t)).ID
}

// begin 取一个客户端方式的校验值。
func (f *feishuFixture) begin(t *testing.T) string {
	t.Helper()
	out, err := f.platform.BeginFeishu(gateContext(t, gateOwnerAddr, &gateCall{}), &api.FeishuBeginRequest{Mode: feishu.ModeClient})
	require.NoError(t, err)
	return out.State
}

// open 以客户端方式完整走一次飞书登录，可带上当前令牌。
func (f *feishuFixture) open(t *testing.T, p feishutest.Person, held string) (*api.FeishuLoginReply, gateAnswer) {
	t.Helper()
	call := &gateCall{token: held}
	out, err := f.platform.LoginFeishu(gateContext(t, gateOwnerAddr, call), &api.FeishuLoginRequest{Code: f.remote.Issue(p), State: f.begin(t)})
	return out, answer(err, call)
}

// bindPage 没有绑定的飞书身份取得绑定页凭据。
func (f *feishuFixture) bindPage(t *testing.T, p feishutest.Person) string {
	t.Helper()
	out, got := f.open(t, p, "")
	require.Zero(t, got.code)
	return out.BindPage.Ticket
}

// bind 从指定来源提交一次绑定。
func (f *feishuFixture) bind(t *testing.T, source, ticket, password string) (*api.FeishuLoginReply, gateAnswer) {
	t.Helper()
	call := &gateCall{}
	out, err := f.platform.BindFeishu(gateContext(t, source, call), &api.FeishuBindRequest{Ticket: ticket, Username: "owner", Password: password})
	return out, answer(err, call)
}

// captureLogs 收集标准日志和框架日志，测试结束后恢复。
func captureLogs(t *testing.T) *bytes.Buffer {
	t.Helper()
	out, before, framework := &bytes.Buffer{}, log.Writer(), klog.GetLogger()
	log.SetOutput(out)
	klog.SetLogger(klog.NewStdLogger(out))
	t.Cleanup(func() {
		log.SetOutput(before)
		klog.SetLogger(framework)
	})
	return out
}

// s256 计算 PKCE 摘要，与浏览器端算法一致。
func s256(verifier string) string {
	sum := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

// failMutation 让写入失败，用来验证业务记录写不进去时的处理。
func failMutation(ent.Mutator) ent.Mutator {
	return ent.MutateFunc(func(context.Context, ent.Mutation) (ent.Value, error) { return nil, errors.New("synthetic") })
}
