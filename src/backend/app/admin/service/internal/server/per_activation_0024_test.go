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
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	epoch "go-wind-admin/app/admin/service/internal/data/ent/hcmaccountepoch"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperactivation"
	binding "go-wind-admin/app/admin/service/internal/data/ent/hcmpersonbinding"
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

// activationDraft24 同一次发单的企业、账套、经办和登录名。
type activationDraft24 struct {
	tenant int64           // 企业编号
	book   int64           // 办理账套
	owner  activationOwner // 登记经办
	login  string          // 待激活专号
}

// pendingActivation24 复用既有发单准备，建立待激活专号、核实登记和入口。
func pendingActivation24(t *testing.T, f *fixture, login string) uint32 {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	client := f.db.Client
	tenant := client.Tenant.Query().OnlyX(ctx)
	book := client.HcmBook.Query().OnlyX(ctx)
	owner := activationOwner24(t, f)
	// 原单与当前修订互相引用，必须同事务提交后才能通过延迟外键。
	draft := activationDraft24{tenant: int64(tenant.ID), book: book.ID, owner: owner, login: login}
	c := draft.activationCase24(t, client)
	draft.registerActivation24(t, client, c)
	row := client.HcmPerEntryAccess.Query().Where().Order(ent.Desc("id")).FirstX(ctx)
	return uint32(row.UserID)
}

// activationCase24 同事务建立原单和首修订。
func (d activationDraft24) activationCase24(t *testing.T, client *ent.Client) *ent.HcmCase {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	setup, err := client.Tx(ctx)
	ensure(t, err)
	c := setup.HcmCase.Create().SetTenantID(d.tenant).SetBookID(d.book).SetBusinessCode("PER").
		SetObjectKey("case-" + d.login).SetCompanyKey("co24").SetCurrentNo(1).SaveX(ctx)
	// 首修订只填最小经办身份，供激活登记关联。
	setup.HcmRevision.Create().SetTenantID(d.tenant).SetBookID(d.book).SetCaseID(c.ID).SetRevisionNo(1).
		SetOwnerMemberID(int64(d.owner.member)).SetOwnerBindingID(d.owner.binding).SetBusinessDate(time.Now()).
		SetFormKey("entry").SetFormVersion("1").SetPayload([]byte("{}")).SaveX(ctx)
	ensure(t, setup.Commit())
	return c
}

// registerActivation24 写入已当面核实的登记并生成待激活入口。
func (d activationDraft24) registerActivation24(t *testing.T, client *ent.Client, c *ent.HcmCase) {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	in := data.EntryRegistration{Tenant: uint32(d.tenant), Book: d.book, Case: c.ID, Command: 240, Issuer: d.owner.member,
		Company: "co24", Key: rand.Text(), Subject: "subject-" + d.login, VerifiedRef: "当面核对-" + d.login,
		BodyDigest: strings.Repeat("a", 64), ScopeDigest: strings.Repeat("b", 64), Login: d.login, Name: "合成待激活", At: time.Now().UTC()}
	tx, err := client.Tx(ctx)
	ensure(t, err)
	_, err = data.RegisterEntry(ctx, tx, in)
	ensure(t, err)
	ensure(t, tx.Commit())
}

// activationOwner24 取管理员成员和当前关联，供原单修订记录经办身份。
func activationOwner24(t *testing.T, f *fixture) activationOwner {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	client := f.db.Client
	tenant := client.Tenant.Query().OnlyX(ctx)
	member := client.Membership.Query().Where().Order(ent.Asc("id")).FirstX(ctx)
	owner := activationOwnerUser24(t, client, tenant.ID)
	return activationOwner{member: uint32(member.ID), binding: activationOwnerBinding24(t, client, owner.ID)}
}

// activationOwnerUser24 用独立占位账号承载修订经办关联，避免改动管理员会话。
func activationOwnerUser24(t *testing.T, client *ent.Client, tenant uint32) *ent.User {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	owner, err := client.User.Query().Where(user.Username("owner24"), user.TenantID(tenant)).Only(ctx)
	if ent.IsNotFound(err) {
		return client.User.Create().SetTenantID(tenant).SetUsername("owner24").SetRealname("合成经办").SetStatus("NORMAL").SaveX(ctx)
	}
	ensure(t, err)
	return owner
}

// activationOwnerBinding24 确保占位账号有最小控制行和有效人员绑定。
func activationOwnerBinding24(t *testing.T, client *ent.Client, ownerID uint32) int64 {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	if !client.HcmAccountEpoch.Query().Where(epoch.ID(int64(ownerID))).ExistX(ctx) {
		client.HcmAccountEpoch.Create().SetID(int64(ownerID)).ExecX(ctx)
	}
	binding, err := client.HcmPersonBinding.Query().Where(binding.UserID(int64(ownerID)), binding.EndedAtIsNil()).Only(ctx)
	if ent.IsNotFound(err) {
		binding, err = client.HcmPersonBinding.Create().SetUserID(int64(ownerID)).SetPersonKey("activation-owner").
			SetBoundAt(time.Now().UTC()).SetEvidenceRef("fixture").Save(ctx)
		ensure(t, err)
		return binding.ID
	}
	ensure(t, err)
	return binding.ID
}

// activationOwner 原单修订所需的经办成员和关联。
type activationOwner struct {
	member  uint32 // 经办成员
	binding int64  // 关联标识
}

// encoded24 按登录入口同一 AES 协议生成口令密文。
func encoded24(t *testing.T, f *fixture, password string) string {
	t.Helper()
	raw, err := crypto.AesEncrypt([]byte(password), []byte(f.key), []byte(f.key))
	ensure(t, err)
	return base64.StdEncoding.EncodeToString(raw)
}

// issuedTicket24 一次发行的序号与凭据只能配对使用。
type issuedTicket24 struct {
	no    string // 发行序号
	token string // 单次凭据
}

// issue24 由当前管理员提交发行，返回发行序号和单次凭据。
func issue24(t *testing.T, f *fixture, user uint32, request string) issuedTicket24 {
	t.Helper()
	out := f.call(t, activationIssuePath, object{"userId": user, "requestId": request}, 200)
	return issuedTicket24{no: out["issueNo"].(string), token: out["token"].(string)}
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
	f := personnelFixture(t, policyCatalog11)
	joiner := pendingActivation24(t, f, "joiner24")
	// 无用户管理权限的普通账号不能发行，也不能回查结果。
	other := activationOther24(t, f)
	requireActivationDenied24(t, f, &other, joiner)
	// 首次发行返回一次凭据，摘要不落原文。
	first := issue24(t, f, joiner, "issue-1")
	if first.no != "1" || first.token == "" {
		t.Fatal("首次发行未返回单次凭据")
	}
	requireActivationTokenHashed24(t, f, first.token)
	second := requireActivationReissue24(t, f, joiner, first)
	requireActivationConsume24(t, f, joiner, second)
}

// activationOther24 建立普通同事账号并返回其独立会话夹具。
func activationOther24(t *testing.T, f *fixture) fixture {
	t.Helper()
	_, secret := rand.Text()[:16], rand.Text()
	nonAdmin24(t, f, "hr24", secret)
	other := *f
	raw, err := crypto.AesEncrypt([]byte(secret), []byte(f.key), []byte(f.key))
	ensure(t, err)
	other.token = other.call(t, "login", object{"username": "hr24", "password": base64.StdEncoding.EncodeToString(raw), "grant_type": "password"}, 200)["access_token"].(string)
	return other
}

// requireActivationDenied24 普通成员发行、管理员自发行和普通成员回查均被拒绝。
func requireActivationDenied24(t *testing.T, f *fixture, other *fixture, joiner uint32) {
	t.Helper()
	code, body := activationRaw24(other, activationIssuePath, object{"userId": joiner, "requestId": rand.Text()})
	if code != 403 {
		t.Fatalf("普通成员发行返回 %d %v", code, body)
	}
	// 管理员会话在夹具中有效，发行前先按同一令牌读当前身份。
	me := f.call(t, "me", nil, 200)
	// 经办人不得给自己发行，结果回查同样要求用户管理查看权。
	f.call(t, activationIssuePath, object{"userId": me["id"], "requestId": rand.Text()}, 403)
	other.call(t, activationResultPath, object{"userId": joiner}, 403)
}

// requireActivationTokenHashed24 发行凭据只存摘要，不落原文。
func requireActivationTokenHashed24(t *testing.T, f *fixture, token string) {
	t.Helper()
	cred := f.db.Client.UserCredential.Query().Where(usercredential.ActivateTokenHashNotNil()).OnlyX(viewer.NewSystemViewerContext(t.Context()))
	if cred.ActivateTokenHash != nil && *cred.ActivateTokenHash == token {
		t.Fatal("凭据原文进入数据库")
	}
}

// requireActivationReissue24 重放不返密，重发撤销旧票。
func requireActivationReissue24(t *testing.T, f *fixture, joiner uint32, first issuedTicket24) issuedTicket24 {
	t.Helper()
	// 同一请求重放不再返密。
	replay := f.call(t, activationIssuePath, object{"userId": joiner, "requestId": "issue-1"}, 200)
	if replay["token"] != "" || replay["issueNo"] != first.no {
		t.Fatal("重放返回了旧凭据")
	}
	// 重发撤销旧票，旧票不能设密。
	second := issue24(t, f, joiner, "issue-2")
	if second.no == first.no || second.token == first.token {
		t.Fatal("重发未换票")
	}
	f.call(t, activationConsumePath, object{"issueNo": first.no, "token": first.token, "password": encoded24(t, f, "Jx7!mQ2#pL9a"), "requestId": "use-old"}, 403)
	return second
}

// requireActivationConsume24 新票设密成功，重放只读结果，换请求号重放拒绝。
func requireActivationConsume24(t *testing.T, f *fixture, joiner uint32, second issuedTicket24) {
	t.Helper()
	// 新票由本人设密，重放只返回结果。
	f.call(t, activationConsumePath, object{"issueNo": second.no, "token": second.token, "password": encoded24(t, f, "Jx7!mQ2#pL9a"), "requestId": "use-1"}, 200)
	again := f.call(t, activationConsumePath, object{"issueNo": second.no, "token": second.token, "password": encoded24(t, f, "Jx7!mQ2#pL9a"), "requestId": "use-1"}, 200)
	if again["used"] != true {
		t.Fatal("重放未返回原结果")
	}
	f.call(t, activationConsumePath, object{"issueNo": second.no, "token": second.token, "password": encoded24(t, f, "Jx7!mQ2#pL9a"), "requestId": "use-2"}, 403)
	// 结果回查只返回状态和时刻。
	result := f.call(t, activationResultPath, object{"userId": joiner}, 200)
	if result["status"] != "NORMAL" || result["issueNo"] != second.no || result["usedAt"] == "" {
		t.Fatalf("结果回查错误 %v", result)
	}
	if strings.Contains(result["usedAt"].(string), second.token) {
		t.Fatal("结果含凭据")
	}
}

// TestPER0024ActivationConcurrent 两个不同请求号同时消费同一张票，只有一张成功。
func TestPER0024ActivationConcurrent(t *testing.T) {
	f := personnelFixture(t, policyCatalog11)
	joiner := pendingActivation24(t, f, "race24")
	ticket := issue24(t, f, joiner, "race-issue")
	ok := activationRace24(t, f, ticket)
	if ok != 1 {
		t.Fatalf("同一张票成功 %d 次", ok)
	}
	ctx := viewer.NewSystemViewerContext(t.Context())
	if n := f.db.Client.HcmPerActivation.Query().Where(hcmperactivation.Kind("USED")).CountX(ctx); n != 1 {
		t.Fatalf("设密事件 %d 条", n)
	}
}

// activationRace24 并发提交两个请求号并统计成功次数。
func activationRace24(t *testing.T, f *fixture, ticket issuedTicket24) int {
	t.Helper()
	var wait sync.WaitGroup
	codes := make(chan int, 2)
	for _, request := range []string{"race-use-1", "race-use-2"} {
		wait.Add(1)
		// 每个请求独立编码口令并并发调用正式消费入口。
		go func(request string) {
			defer wait.Done()
			body := object{"issueNo": ticket.no, "token": ticket.token, "password": encoded24(t, f, "Jx7!mQ2#pL9a"), "requestId": request}
			code, _ := activationRaw24(f, activationConsumePath, body)
			codes <- code
		}(request)
	}
	wait.Wait()
	close(codes)
	return activationSuccesses24(codes)
}

// activationSuccesses24 只统计正式消费接口返回成功的请求。
func activationSuccesses24(codes <-chan int) int {
	ok := 0
	for code := range codes {
		if code == 200 {
			ok++
		}
	}
	return ok
}

// TestPER0024ActivationUnverified 没有当面核实登记时不得发行，页面不能自带结论。
func TestPER0024ActivationUnverified(t *testing.T) {
	f := personnelFixture(t, policyCatalog11)
	joiner := pendingActivation24(t, f, "unverified24")
	ctx := viewer.NewSystemViewerContext(t.Context())
	access := f.db.Client.HcmPerEntryAccess.Query().Where().Order(ent.Desc("id")).FirstX(ctx)
	// 撤销登记核实引用和已核状态，模拟未经当面核实的待激活账号。
	f.db.Client.HcmPerRegistration.UpdateOneID(access.RegistrationID).ClearVerifiedRef().SetState("DRAFT").ExecX(ctx)
	f.call(t, activationIssuePath, object{"userId": joiner, "requestId": rand.Text()}, 403)
}

// TestPER0024ActivationExpired 超过平台期限的凭据不能设密。
func TestPER0024ActivationExpired(t *testing.T) {
	f := personnelFixture(t, policyCatalog11)
	joiner := pendingActivation24(t, f, "late24")
	ticket := issue24(t, f, joiner, "late-issue")
	past := time.Now().UTC().Add(-time.Minute)
	f.db.Client.UserCredential.Update().Where(usercredential.UserID(joiner)).SetActivateTokenExpiresAt(past).ExecX(viewer.NewSystemViewerContext(t.Context()))
	f.call(t, activationConsumePath, object{"issueNo": ticket.no, "token": ticket.token, "password": encoded24(t, f, "Jx7!mQ2#pL9a"), "requestId": "late-use"}, 403)
	u := f.db.Client.User.GetX(viewer.NewSystemViewerContext(t.Context()), joiner)
	if u.Status == nil || string(*u.Status) != "PENDING" {
		t.Fatal("过期凭据改变了账号状态")
	}
}

// TestPER0024ActivationForeignTenant 不能给其他企业的账号发行。
func TestPER0024ActivationForeignTenant(t *testing.T) {
	f := personnelFixture(t, policyCatalog11)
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
