// 真实企业用户编辑事务和受理事实对照。
package server_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"entgo.io/ent/dialect/sql"
	"errors"
	"fmt"
	// 装配同库的独立令牌与审批缓存。
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/accounts"
	"go-wind-admin/app/admin/service/internal/adminchange"
	"go-wind-admin/app/admin/service/internal/allocation"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/directorychange"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmtenantguard"
	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/app/admin/service/internal/identity"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/app/admin/service/internal/server"
	"go-wind-admin/app/admin/service/internal/service"
	"go-wind-admin/pkg/entgo/viewer"
	// 验证原请求摘要。
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"net/http/httptest"
	"reflect"
	"sync/atomic"
	"testing"
	"time"
)

// TestORG01TransactionReplay 预演不产生事实，确认后同号同义只回读。
func TestORG01TransactionReplay(t *testing.T) {
	c := prepareTransaction(t)
	in := c.request(t, "a")
	before := c.state(t)
	c.call(t, editorPath+"/preview", in, 200)
	if c.state(t) != before {
		t.Fatal("预演有写入")
	}
	// 原回执、确认后计数和重放后计数分别核验。
	accepted := c.call(t, editorPath+"/apply", in, 200)
	after := c.state(t)
	after.once(t, before)
	if c.call(t, editorPath+"/apply", in, 200)["version"] != accepted["version"] || c.state(t) != after {
		t.Fatal("重复受理")
	}
	c.verifyDifferent(t, in, after)
}

// verifyDifferent 同键异义保留首次受理的唯一事实。
func (c *transactionCase) verifyDifferent(t *testing.T, in object, after transactionState) {
	in["reason"] = "改变含义"
	c.call(t, editorPath+"/apply", in, 409)
	if c.state(t) != after {
		t.Fatal("异义请求留下业务事实")
	}
}

// transactionCase 原经办与已绑定的成员目标。
type transactionCase struct {
	allocationCase     // 当前账套和角色。
	id             any // 受理回执中的目标编号。
}

// prepareTransaction 每次使用独立企业、账号和角色。
func prepareTransaction(t *testing.T) *transactionCase {
	f := templateFixture(t)
	id, _ := bindEditor(t, f)
	return &transactionCase{allocationCase: allocationCase{fixture: f, roleID: enterpriseMemberRole(t, f)}, id: id}
}

// request 不携带响应中的展示字段。
func (c *transactionCase) request(t *testing.T, store string) object {
	in := editExisting(t, c.fixture, c.id)
	in["allocations"] = []object{editorAllocation(c.roleID, store)}
	return in
}

// transactionState 以真实已提交行核对申请。
type transactionState struct {
	allocationCounts     // 授权、版本、投影和审计。
	receipts         int // 目录受理记录。
}

// state 通过独立查询读回全部事实。
func (c *transactionCase) state(t *testing.T) transactionState {
	ctx := viewer.NewSystemViewerContext(t.Context())
	return transactionState{allocationCounts: c.counts(t), receipts: c.db.Client.DirectoryChange.Query().CountX(ctx)}
}

// once 首次给一个独立角色选择一家门店。
func (s transactionState) once(t *testing.T, before transactionState) {
	t.Helper()
	before.guard++
	before.commands++
	before.events++
	before.assignments++
	before.scopes++
	before.projections++
	before.receipts++
	if s != before {
		t.Fatalf("单次受理预期 %+v 实得 %+v", before, s)
	}
}

// TestORG01TransactionRollback 从成员范围和审计两个写入点验证独立回滚。
func TestORG01TransactionRollback(t *testing.T) {
	c := prepareTransaction(t)
	in := c.request(t, "a")
	d := in["directory"].(object)
	d["updateMask"], d["data"] = []string{"description"}, object{"description": "合成备注"}
	before := c.state(t)
	c.call(t, editorPath+"/preview", in, 200)
	c.rollbackChecks(t, in, before)
	c.call(t, editorPath+"/apply", in, 200)
	c.state(t).once(t, before)
	if memberEntry(t, c.fixture, "users", c.id)["description"] != "合成备注" {
		t.Fatal("掩码未生效")
	}
}

// rollbackChecks 两次故障均不得提交任何下游事实。
func (c *transactionCase) rollbackChecks(t *testing.T, in object, before transactionState) {
	c.db.Client.HcmMemberScope.Use(stopFirstScope())
	c.failFirstEvent()
	// 首次范围写入中止，随后审计中止，业务资料和授权均不得留下。
	for n := 0; n < 2; n++ {
		c.call(t, editorPath+"/apply", in, 503)
		if c.state(t) != before || memberEntry(t, c.fixture, "users", c.id)["description"] == "合成备注" {
			t.Fatal("回滚残留", n)
		}
	}
}

// stopFirstScope 只拦截本次真实事务的第一条成员范围写入。
func stopFirstScope() ent.Hook {
	var stopped atomic.Bool
	return func(next ent.Mutator) ent.Mutator {
		return ent.MutateFunc(func(ctx context.Context, m ent.Mutation) (ent.Value, error) {
			if !stopped.Swap(true) {
				return nil, errors.New("测试范围写入中止")
			}
			return next.Mutate(ctx, m)
		})
	}
}

// txHTTP 只返回受理状态、时间和版本，不传递原始响应。
type txHTTP struct {
	code     int       // 服务端状态。
	version  any       // 受理版本。
	arrived  time.Time // 到达服务入口。
	returned time.Time // 事务结束后服务端完成响应。
}

// submit 用发令通道控制到达时刻，每个请求独立编码。
func (c *transactionCase) submit(t *testing.T, in object, start <-chan struct{}) <-chan txHTTP {
	t.Helper()
	body, err := json.Marshal(in)
	ensure(t, err)
	req := httptest.NewRequest("POST", "/admin/v1/"+editorPath+"/apply", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+c.token)
	out := make(chan txHTTP, 1)
	// 进入处理器前才打到达时间戳。
	go func() {
		<-start
		arrived := time.Now()
		rec := httptest.NewRecorder()
		c.http.ServeHTTP(rec, req)
		out <- transactionResult(rec, arrived)
	}()
	return out
}

// transactionResult 无法解析的响应不能通过任何状态断言。
func transactionResult(rec *httptest.ResponseRecorder, arrived time.Time) txHTTP {
	var v object
	if json.Unmarshal(rec.Body.Bytes(), &v) != nil {
		return txHTTP{}
	}
	return txHTTP{code: rec.Code, version: v["version"], arrived: arrived, returned: time.Now()}
}

// TestORG01TransactionDouble 两次同号提交得到同一回执。
func TestORG01TransactionDouble(t *testing.T) {
	c := prepareTransaction(t)
	in := c.request(t, "a")
	c.call(t, editorPath+"/preview", in, 200)
	before := c.state(t)
	a, b := c.compete(t, in, in)
	if a.code != 200 || b.code != 200 || a.version == nil || a.version != b.version {
		t.Fatal("双击未回读同一受理", a.code, b.code)
	}
	c.state(t).once(t, before)
}

// compete 同一起跑信号，响应与发送顺序配对。
func (c *transactionCase) compete(t *testing.T, a, b object) (txHTTP, txHTTP) {
	start := make(chan struct{})
	one, two := c.submit(t, a, start), c.submit(t, b, start)
	close(start)
	return <-one, <-two
}

// TestORG01TransactionRace 同版本两种选择仅一个获胜，事实和获胜方一致。
func TestORG01TransactionRace(t *testing.T) {
	c := prepareTransaction(t)
	a, b := c.request(t, "a"), c.request(t, "b")
	c.call(t, editorPath+"/preview", a, 200)
	c.call(t, editorPath+"/preview", b, 200)
	before := c.state(t)
	p, q := c.compete(t, a, b)
	// 两个请求可能以任意次序提交。
	winner := "a"
	if q.code == 200 {
		winner = "b"
		p, q = q, p
	}
	if p.code != 200 || q.code != 409 {
		t.Fatal("版本竞争异常", p.code, q.code)
	}
	c.state(t).once(t, before)
	assertSelection(t, c.call(t, c.path(uint32(c.id.(float64))), nil, 200), "view", winner)
}

// TestORG01TransactionRemoval 确认已进入锁等待，撤销原管理资格后再放行。
func TestORG01TransactionRemoval(t *testing.T) {
	c := prepareTransaction(t)
	in := c.request(t, "a")
	c.call(t, editorPath+"/preview", in, 200)
	before := c.state(t)
	ctx := viewer.NewSystemViewerContext(t.Context())
	tx, err := c.db.Client.Tx(ctx)
	ensure(t, err)
	defer func() { _ = tx.Rollback() }()
	// 在独立事务内持有排他锁，核实请求实际等待。
	tx.HcmTenantGuard.Query().Modify(func(q *sql.Selector) { q.ForUpdate() }).OnlyX(ctx)
	start := make(chan struct{})
	result := c.submit(t, in, start)
	close(start)
	revokeWhileBlocked(t, tx)
	if r := <-result; r.code != 403 || c.state(t) != before {
		t.Fatal("锁内撤权未阻断旧确认", r.code)
	}
}

// revokeWhileBlocked 仅在 PostgreSQL 证实当前事务为阻塞者后才撤权。
func revokeWhileBlocked(t *testing.T, tx *ent.Tx) {
	ctx := viewer.NewSystemViewerContext(t.Context())
	until := time.Now().Add(10 * time.Second)
	for time.Now().Before(until) {
		blocked := tx.HcmTenantGuard.Query().Where(hcmtenantguard.ID(1)).Modify(func(q *sql.Selector) {
			q.Where(sql.ExprP("EXISTS (SELECT 1 FROM pg_stat_activity WHERE pg_backend_pid() = ANY(pg_blocking_pids(pid)))"))
		}).AllX(ctx)
		// 撤权时只能改变受控样本的资格。
		if len(blocked) > 0 {
			if tx.HcmMemberScope.Update().SetRevokedAt(time.Now().UTC()).SaveX(ctx) == 0 {
				t.Fatal("管理资格未撤回")
			}
			ensure(t, tx.Commit())
			t.Log("已观测到锁等待，撤权事务已提交")
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("没有观测到实际锁等待")
}

// twoBooks 从唯一初始账套登录再按独立核准开设分账。
func twoBooks(t *testing.T) (*transactionCase, object, any) {
	f := bookFixture(t)
	approvals := approvedOpening(t, f)
	pair := f.call(t, "login", f.login, 200)
	f.token = pair["access_token"].(string)
	c := &transactionCase{allocationCase: allocationCase{fixture: f}}
	c.source = c.storeCatalog(t)
	c.publish(t)
	c.id, _ = bindEditor(t, f)
	c.roleID = enterpriseMemberRole(t, f)
	b := f.call(t, "books", bookPayload(approvals[0], "BRANCH"), 200)
	return c, pair, b["id"]
}

// selectForTest 切换仅改变这次登录的选择。
func selectForTest(t *testing.T, f *fixture, id any) object {
	pair := f.call(t, "books/select", object{"bookId": id}, 200)
	f.token = pair["access_token"].(string)
	if f.call(t, "books", nil, 200)["selectedId"] != id {
		t.Fatal("账套切换不符")
	}
	return pair
}

// TestORG01TransactionSwitch 同一登录两种先后次序，先切账后抵达的请求不能提交。
func TestORG01TransactionSwitch(t *testing.T) {
	c, _, branch := twoBooks(t)
	in := c.request(t, "a")
	c.call(t, editorPath+"/preview", in, 200)
	before := c.state(t)
	c.delayedRequest(t, in, branch)
	c.call(t, editorPath+"/apply", in, 403)
	selectForTest(t, c.fixture, "1")
	c.call(t, editorPath+"/apply", in, 409)
	if c.state(t) != before {
		t.Fatal("切换后旧预演意外生效")
	}
	c.lateReceipt(t, in, branch)
}

// delayedRequest 完成选账后才允许旧请求到达。
func (c *transactionCase) delayedRequest(t *testing.T, in object, branch any) {
	gate := make(chan struct{})
	pending := c.submit(t, in, gate)
	selectForTest(t, c.fixture, branch)
	switched := time.Now()
	time.Sleep(2 * time.Millisecond)
	close(gate)
	late := <-pending
	if late.code != 401 || late.arrived.Before(switched) {
		t.Fatal("旧凭据未被拒绝", late.code)
	}
	t.Logf("切换 %s 到达 %s 拒绝 %s", switched.UTC(), late.arrived.UTC(), late.returned.UTC())
}

// lateReceipt 先提交后切账，通道暂扣回执，使用独立读库确认已经提交。
func (c *transactionCase) lateReceipt(t *testing.T, in object, branch any) {
	c.call(t, editorPath+"/preview", in, 200)
	before := c.state(t)
	gate := make(chan struct{})
	pending := c.submit(t, in, gate)
	close(gate)
	committed := c.waitCommit(t, in)
	c.state(t).once(t, before)
	selectForTest(t, c.fixture, branch)
	switched := time.Now()
	time.Sleep(2 * time.Millisecond) // 先核选择再放行响应。
	response := <-pending
	released := time.Now()
	if response.code != 200 || committed.Before(response.arrived) || switched.Before(committed) || released.Before(switched) {
		t.Fatal("迟到时序不成立")
	}
	t.Logf("到达 %s 已提交回读 %s 切换 %s 回执放行 %s", response.arrived.UTC(), committed.UTC(), switched.UTC(), released.UTC())
	c.verifyOriginal(t, in, response)
	c.state(t).once(t, before)
}

// verifyOriginal 切回原账才可带原号查证。
func (c *transactionCase) verifyOriginal(t *testing.T, in object, response txHTTP) {
	c.call(t, editorPath+"/apply", in, 403)
	selectForTest(t, c.fixture, "1")
	if c.call(t, editorPath+"/apply", in, 200)["version"] != response.version {
		t.Fatal("切回未回读原号")
	}
}

// waitCommit 受理记录由独立读事务查见，时间为提交后可见上界。
func (c *transactionCase) waitCommit(t *testing.T, in object) time.Time {
	t.Helper()
	key := in["directory"].(object)["requestKey"].(string)
	ctx := viewer.NewSystemViewerContext(t.Context())
	limit := time.Now().Add(10 * time.Second)
	for time.Now().Before(limit) {
		row, err := c.db.Client.DirectoryChange.Query().Where(directorychange.TenantID(1), directorychange.ActorID(1), directorychange.RequestKey(key)).Only(ctx)
		if err == nil && float64(row.ObjectID) == c.id && row.Digest != "" {
			return time.Now()
		}
		// 只有受理尚未提交时可继续等候。
		if !ent.IsNotFound(err) {
			t.Fatal("目标或查询异常", err)
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("未见受理记录")
	return time.Time{}
}

// TestORG01TransactionRotate 轮换先胜和选账先胜分别验证旧令牌对失效。
func TestORG01TransactionRotate(t *testing.T) {
	c, first, branch := twoBooks(t)
	other := directLogin(t, c.fixture, c.login)
	selectForTest(t, other, "1")
	old := *c.fixture
	renewed := refreshForTest(t, c.fixture, first, 200)
	c.token = renewed["access_token"].(string)
	// 续期后不能再用旧访问凭据切账。
	old.call(t, "books/select", object{"bookId": branch}, 401)
	refreshForTest(t, &old, first, 401)
	if c.call(t, "books", nil, 200)["selectedId"] != "1" {
		t.Fatal("续期改变选择")
	}
	c.switchFirst(t, renewed, branch)
	if other.call(t, "books", nil, 200)["selectedId"] != "1" {
		t.Fatal("其他登录选择被替换")
	}
}

// switchFirst 切换先到达时，原令牌对都不得再使用。
func (c *transactionCase) switchFirst(t *testing.T, renewed object, branch any) {
	old := *c.fixture
	selectForTest(t, c.fixture, branch)
	refreshForTest(t, &old, renewed, 401)
	old.call(t, "books", nil, 401)
}

// refreshForTest 按原协议续期。
func refreshForTest(t *testing.T, f *fixture, pair object, code int) object {
	return f.call(t, "refresh-token", object{"grant_type": "refresh_token", "refresh_token": pair["refresh_token"]}, code)
}

// TestORG01TransactionRestart 同库重建服务，已受理记录可查，未受理预演失效。
func TestORG01TransactionRestart(t *testing.T) {
	c := prepareTransaction(t)
	in := c.request(t, "a")
	c.call(t, editorPath+"/preview", in, 200)
	accepted := c.call(t, editorPath+"/apply", in, 200)
	c.checkDigest(t, in)
	next := c.request(t, "b")
	c.call(t, editorPath+"/preview", next, 200)
	before := c.state(t)
	// 同时核验失票与已受理事实。
	c.restartBooks(t)
	c.call(t, editorPath+"/apply", next, 409)
	prior := c.call(t, editorPath+"/apply", in, 200)
	if !reflect.DeepEqual(accepted, prior) || c.state(t) != before {
		t.Fatal("重启改变受理事实")
	}
}

// restartBooks 保持选账装配，全部进程内预览与令牌重新建立。
func (c *transactionCase) restartBooks(t *testing.T) {
	db := c.db.Client
	auth := identity.New(db, c.key)
	rs := roles.New(db)
	m := service.Management{Directory: directory.NewWithMode(db, auth, directory.BooksMode), Allocations: allocation.New(db, rs), Authority: adminchange.New(rs)}
	c.http = server.NewHTTP(service.NewPlatform(auth, rs, accounts.New(rs, auth), m))
	c.token = ""
	c.token = c.call(t, "login", c.login, 200)["access_token"].(string)
}

// checkDigest 仅按原始请求、经办身份与账套版本独立计算并校验已存摘要。
func (c *transactionCase) checkDigest(t *testing.T, in object) {
	ctx := viewer.NewSystemViewerContext(t.Context())
	request := &api.UserEdit{}
	payload, err := json.Marshal(in)
	ensure(t, err)
	ensure(t, protojson.Unmarshal(payload, request))
	data, err := proto.MarshalOptions{Deterministic: true}.Marshal(request)
	ensure(t, err)
	// 开通样本的企业、账号、成员、初始账套均为 1。
	epoch := c.db.Client.HcmAccountEpoch.GetX(ctx, 1).Version
	expected := fmt.Sprintf("user-editor/1/1/1/%d/1/%x", epoch, sha256.Sum256(data))
	row := c.db.Client.DirectoryChange.Query().Where(directorychange.TenantID(1), directorychange.ActorID(1), directorychange.RequestKey(request.Directory.RequestKey)).OnlyX(ctx)
	if row.Digest != fmt.Sprintf("%x", sha256.Sum256([]byte(expected))) {
		t.Fatal("受理摘要含非请求字段")
	}
}

// TestORG01TransactionFields 旧字段及申请键仍须严格验证。
func TestORG01TransactionFields(t *testing.T) {
	c := prepareTransaction(t)
	before := c.state(t)
	for _, key := range []string{"", "invalid key", "含空格 号"} {
		in := c.request(t, "a")
		in["directory"].(object)["requestKey"] = key
		c.call(t, editorPath+"/preview", in, 400)
	}
	in := c.request(t, "a")
	// 子项请求号和申请依据不允许替换。
	in["allocations"].([]object)[0]["requestKey"] = "mismatch"
	c.call(t, editorPath+"/preview", in, 400)
	in = c.request(t, "a")
	in["reason"] = " "
	c.call(t, editorPath+"/preview", in, 400)
	if c.state(t) != before {
		t.Fatal("字段拒绝后有成功事实")
	}
}

// TestORG01TransactionLeader 保留原审批流程，成为负责人不产生角色或个人范围。
func TestORG01TransactionLeader(t *testing.T) {
	x := workBaseline(t, false)
	workEvidence(t, "CREATE")
	clerk := uxClerk(t, x)
	id, approver := workAccount(t, x, "m2", "approve")
	workPublish(t, x, "CREATE")
	q := workDraft(x)
	org := q["form"].(object)["organization"].(object)
	org["parentId"], org["kind"], org["name"], org["leaderId"] = 1, "DEPARTMENT", "负责人核对", id
	org["brand"] = ""
	// 通过正式审批写入后回读组织和授权。
	c := allocationCase{fixture: x.fixture}
	before := c.counts(t)
	workThrough(t, clerk, approver, q)
	after := c.counts(t)
	tree := x.call(t, treeRoute, nil, 200)["items"].([]any)
	if tree[1].(object)["node"].(object)["leaderId"] != id || before.assignments != after.assignments || before.scopes != after.scopes || before.projections != after.projections {
		t.Fatal("负责人未生效或越权授角")
	}
}
