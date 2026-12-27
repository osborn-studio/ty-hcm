// 当面激活从真实 HTTP 入口走完核人、发票、设密和结果回查，旧票和重放均不返密。
package server_test

import (
	"bytes"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/tx7do/go-utils/crypto"
	"github.com/tx7do/go-utils/password"
	"go-wind-admin/app/admin/service/internal/accountwrite"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperactivation"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperentryaccess"
	"go-wind-admin/app/admin/service/internal/data/ent/user"
	"go-wind-admin/app/admin/service/internal/data/ent/usercredential"
	"go-wind-admin/pkg/entgo/viewer"
)

// 当面激活的三个正式入口。
const (
	activationIssuePath   = "enterprise-personnel-activation/issue"
	activationConsumePath = "personnel-activation/consume"
	activationResultPath  = "enterprise-personnel-activation/result"
)

// pending24 已核登记经正式发单产生的待激活账号。
type pending24 struct {
	user         uint32 // 待激活账号
	registration int64  // 已核登记
}

// pendingActivation24 经正式发单入口建立待激活专号，不手插原单、登记或入口。
func pendingActivation24(t *testing.T, x *formal0037, login string) pending24 {
	t.Helper()
	x.manager0037(t)
	key := seedRegistration23(t, x)
	q := issueBody23(key, login, "合成待激活", x.day)
	q["terms"].(object)["supervisor"] = x.supervisor
	x.reader.call(t, issuePath, q, 200)
	u := x.db.Client.User.Query().Where(user.Username(login)).OnlyX(x.ctx)
	access := x.db.Client.HcmPerEntryAccess.Query().Where(hcmperentryaccess.UserID(int64(u.ID))).OnlyX(x.ctx)
	return pending24{user: u.ID, registration: access.RegistrationID}
}

// encoded24 按登录入口同一 AES 协议生成口令密文。
func encoded24(t *testing.T, f *fixture, password string) string {
	t.Helper()
	raw, err := crypto.AesEncrypt([]byte(password), []byte(f.key), []byte(f.key))
	ensure(t, err)
	return base64.StdEncoding.EncodeToString(raw)
}

// issue24 由当前管理员提交发行，返回发行序号和单次凭据。
func issue24(t *testing.T, f *fixture, user uint32, request string) (string, string) {
	t.Helper()
	out := f.call(t, activationIssuePath, object{"userId": user, "requestId": request}, 200)
	return out["issueNo"].(string), out["token"].(string)
}

// nonAdmin24 在同企业建立无角色账号，验证普通成员不能发行。
func nonAdmin24(t *testing.T, f *fixture, login, secret string) {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	tenant := f.db.Client.Tenant.Query().OnlyX(ctx)
	hash, err := password.NewBCryptCrypto().Encrypt(secret)
	ensure(t, err)
	tx, err := f.db.Client.Tx(ctx)
	ensure(t, err)
	_, err = accountwrite.Apply(ctx, tx, accountwrite.Input{TenantID: tenant.ID, Action: "CREATE", Username: login,
		Realname: "合成经办", PasswordHash: hash, At: time.Now().UTC()})
	ensure(t, err)
	ensure(t, tx.Commit())
}

// TestPER0024ActivationHTTP 管理员发行、本人设密、管理员回查；旧票、重放和未授权经办均失败。
func TestPER0024ActivationHTTP(t *testing.T) {
	x := startFormal0037(t)
	f := x.fixture
	joiner := pendingActivation24(t, x, "joiner24").user
	// 无用户管理权限的普通账号不能发行。
	_, secret := rand.Text()[:16], rand.Text()
	nonAdmin24(t, f, "hr24", secret)
	other := *f
	raw, err := crypto.AesEncrypt([]byte(secret), []byte(f.key), []byte(f.key))
	ensure(t, err)
	other.token = other.call(t, "login", object{"username": "hr24", "password": base64.StdEncoding.EncodeToString(raw), "grant_type": "password"}, 200)["access_token"].(string)
	code, body := activationRaw24(&other, activationIssuePath, object{"userId": joiner, "requestId": rand.Text()})
	if code != 403 {
		t.Fatalf("普通成员发行返回 %d %v", code, body)
	}
	// 管理员会话在夹具中有效，发行前先按同一令牌读当前身份。
	me := f.call(t, "me", nil, 200)
	// 经办人不得给自己发行，结果回查同样要求用户管理查看权。
	f.call(t, activationIssuePath, object{"userId": me["id"], "requestId": rand.Text()}, 403)
	other.call(t, activationResultPath, object{"userId": joiner}, 403)
	// 首次发行返回一次凭据，摘要不落原文。
	firstNo, firstToken := issue24(t, f, joiner, "issue-1")
	if firstNo != "1" || firstToken == "" {
		t.Fatal("首次发行未返回单次凭据")
	}
	cred := f.db.Client.UserCredential.Query().Where(usercredential.ActivateTokenHashNotNil()).OnlyX(viewer.NewSystemViewerContext(t.Context()))
	if cred.ActivateTokenHash != nil && *cred.ActivateTokenHash == firstToken {
		t.Fatal("凭据原文进入数据库")
	}
	// 同一请求重放不再返密。
	replay := f.call(t, activationIssuePath, object{"userId": joiner, "requestId": "issue-1"}, 200)
	if replay["token"] != "" || replay["issueNo"] != firstNo {
		t.Fatal("重放返回了旧凭据")
	}
	// 重发撤销旧票，旧票不能设密。
	secondNo, secondToken := issue24(t, f, joiner, "issue-2")
	if secondNo == firstNo || secondToken == firstToken {
		t.Fatal("重发未换票")
	}
	f.call(t, activationConsumePath, object{"issueNo": firstNo, "token": firstToken, "password": encoded24(t, f, "Jx7!mQ2#pL9a"), "requestId": "use-old"}, 403)
	// 新票由本人设密，重放只返回结果。
	f.call(t, activationConsumePath, object{"issueNo": secondNo, "token": secondToken, "password": encoded24(t, f, "Jx7!mQ2#pL9a"), "requestId": "use-1"}, 200)
	again := f.call(t, activationConsumePath, object{"issueNo": secondNo, "token": secondToken, "password": encoded24(t, f, "Jx7!mQ2#pL9a"), "requestId": "use-1"}, 200)
	if again["used"] != true {
		t.Fatal("重放未返回原结果")
	}
	f.call(t, activationConsumePath, object{"issueNo": secondNo, "token": secondToken, "password": encoded24(t, f, "Jx7!mQ2#pL9a"), "requestId": "use-2"}, 403)
	// 结果回查只返回状态和时刻。
	result := f.call(t, activationResultPath, object{"userId": joiner}, 200)
	if result["status"] != "NORMAL" || result["issueNo"] != secondNo || result["usedAt"] == "" {
		t.Fatalf("结果回查错误 %v", result)
	}
	if strings.Contains(result["usedAt"].(string), secondToken) {
		t.Fatal("结果含凭据")
	}
}

// TestPER0024ActivationConcurrent 两个不同请求号同时消费同一张票，只有一张成功。
func TestPER0024ActivationConcurrent(t *testing.T) {
	x := startFormal0037(t)
	f := x.fixture
	joiner := pendingActivation24(t, x, "race24").user
	no, token := issue24(t, f, joiner, "race-issue")
	body := func(request string) object {
		return object{"issueNo": no, "token": token, "password": encoded24(t, f, "Jx7!mQ2#pL9a"), "requestId": request}
	}
	run := func(request string) int {
		code, _ := activationRaw24(f, activationConsumePath, body(request))
		return code
	}
	var wait sync.WaitGroup
	codes := make(chan int, 2)
	for _, request := range []string{"race-use-1", "race-use-2"} {
		wait.Add(1)
		go func(request string) { defer wait.Done(); codes <- run(request) }(request)
	}
	wait.Wait()
	close(codes)
	ok := 0
	for code := range codes {
		if code == 200 {
			ok++
		}
	}
	if ok != 1 {
		t.Fatalf("同一张票成功 %d 次", ok)
	}
	ctx := viewer.NewSystemViewerContext(t.Context())
	if n := f.db.Client.HcmPerActivation.Query().Where(hcmperactivation.Kind("USED")).CountX(ctx); n != 1 {
		t.Fatalf("设密事件 %d 条", n)
	}
}

// TestPER0024ActivationUnverified 没有当面核实登记时不得发行，页面不能自带结论。
func TestPER0024ActivationUnverified(t *testing.T) {
	x := startFormal0037(t)
	f := x.fixture
	pending := pendingActivation24(t, x, "unverified24")
	// 撤销登记核实引用和已核状态，模拟未经当面核实的待激活账号。
	f.db.Client.HcmPerRegistration.UpdateOneID(pending.registration).ClearVerifiedRef().SetState("DRAFT").ExecX(x.ctx)
	f.call(t, activationIssuePath, object{"userId": pending.user, "requestId": rand.Text()}, 403)
}

// TestPER0024ActivationExpired 超过平台期限的凭据不能设密。
func TestPER0024ActivationExpired(t *testing.T) {
	x := startFormal0037(t)
	f := x.fixture
	joiner := pendingActivation24(t, x, "late24").user
	no, token := issue24(t, f, joiner, "late-issue")
	past := time.Now().UTC().Add(-time.Minute)
	f.db.Client.UserCredential.Update().Where(usercredential.UserID(joiner)).SetActivateTokenExpiresAt(past).ExecX(viewer.NewSystemViewerContext(t.Context()))
	f.call(t, activationConsumePath, object{"issueNo": no, "token": token, "password": encoded24(t, f, "Jx7!mQ2#pL9a"), "requestId": "late-use"}, 403)
	u := f.db.Client.User.GetX(viewer.NewSystemViewerContext(t.Context()), joiner)
	if u.Status == nil || string(*u.Status) != "PENDING" {
		t.Fatal("过期凭据改变了账号状态")
	}
}

// TestPER0024ActivationForeignTenant 不能给其他企业的账号发行。
func TestPER0024ActivationForeignTenant(t *testing.T) {
	f := startFormal0037(t).fixture
	ctx := viewer.NewSystemViewerContext(t.Context())
	tenant := f.db.Client.Tenant.Create().SetCode("other24").SetName("其他企业").SetStatus("ON").SaveX(ctx)
	u := f.db.Client.User.Create().SetTenantID(tenant.ID).SetUsername("foreign24").SetStatus("PENDING").SaveX(ctx)
	f.call(t, activationIssuePath, object{"userId": u.ID, "requestId": rand.Text()}, 403)
}

// activationRaw24 在并发用例中直接发送 HTTP，不从子协程调用测试失败。
func activationRaw24(f *fixture, path string, input object) (int, object) {
	raw, _ := json.Marshal(input)
	req := httptest.NewRequest(http.MethodPost, "/admin/v1/"+path, bytes.NewReader(raw))
	req.Header.Set("Content-Type", "application/json")
	if f.token != "" {
		req.Header.Set("Authorization", "Bearer "+f.token)
	}
	out := httptest.NewRecorder()
	f.http.ServeHTTP(out, req)
	var got object
	_ = json.Unmarshal(out.Body.Bytes(), &got)
	return out.Code, got
}
