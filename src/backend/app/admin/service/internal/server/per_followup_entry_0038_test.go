// 交接事项经正式 HTTP 入口查看、办结、追加说明与更正，责任人办理且原记录不可改。
package server_test

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmdirectgrant"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperfollowup"
	"go-wind-admin/pkg/entgo/viewer"
)

// followupPath38 是交接事项管理的正式入口前缀。
const followupPath38 = "enterprise-personnel-followup/"

// followupCall38 收拢一次交接事项 HTTP 入口调用。
type followupCall38 struct {
	action string // 正式方法名
	body   object // 请求正文
}

// followupTest38 保存一份原单的查看与操作上下文。
type followupTest38 struct {
	a       *registeredExecution // 当前隔离库夹具
	query   object               // 原单查询
	id      string               // 当前事项号
	edition string               // 当前版次
	version string               // 当前并发版本
}

// TestPER0038FollowupEntries 责任人可查看、办结、补说明并逐版追加更正，原记录保持只读。
func TestPER0038FollowupEntries(t *testing.T) {
	x := newFollowupTest38(t)
	// 负责人即使没有整单查看权也能看到自己的事项；非负责人无权查看。
	x.a.followupAs(t, x.a.reader, followupCall38{"detail", x.query}, 200)
	x.a.followupAs(t, x.a.checker, followupCall38{"detail", x.query}, 403)
	x.a.grantFollowup38(t)
	item := x.item38(t)
	x.checkOwnerOnly38(t, item)
	closed := x.closeItem38(t)
	x.addNoteAndCheck38(t, closed)
	first := x.firstCorrection38(t, closed)
	x.secondCorrection38(t, closed, first)
}

// item38 查看原单并记录当前待办事项版本。
func (x *followupTest38) item38(t *testing.T) object {
	t.Helper()
	detail := x.a.followupAs(t, x.a.reader, followupCall38{"detail", x.query}, 200)
	require.Len(t, detail["items"], 1)
	item := detail["items"].([]any)[0].(object)
	require.Equal(t, "PENDING", item["status"])
	x.id, x.edition, x.version = fmt.Sprint(item["id"]), fmt.Sprint(item["edition"]), fmt.Sprint(item["version"])
	return item
}

// checkOwnerOnly38 非责任人的独立账号即使获得同动作授权也不能办结他人事项。
func (x *followupTest38) checkOwnerOnly38(t *testing.T, item object) {
	t.Helper()
	perDirect(t, x.a.fixture, x.a.account, "handle")
	body := x.bodyFor38("close", item, "closed-proof")
	x.a.followupAs(t, x.a.checker, followupCall38{"close", body}, 403)
}

// closeItem38 页面版次相符才办结，成功后同请求重放不重复推进。
func (x *followupTest38) closeItem38(t *testing.T) object {
	t.Helper()
	item := object{"id": x.id, "edition": x.edition, "version": x.version}
	body := x.bodyFor38("close", item, "closed-proof")
	closed := x.a.followupAs(t, x.a.reader, followupCall38{"close", body}, 200)
	require.Equal(t, "CLOSED", closed["status"])
	require.Equal(t, "1", closed["edition"])
	again := x.a.followupAs(t, x.a.reader, followupCall38{"close", body}, 200)
	require.Equal(t, closed["version"], again["version"])
	// 已完成项不能改回，换请求再办结必须拒绝。
	x.a.followupAs(t, x.a.reader, followupCall38{"close", x.bodyFor38("close", item, "closed-2")}, 409)
	x.edition, x.version = fmt.Sprint(closed["edition"]), fmt.Sprint(closed["version"])
	return closed
}

// addNoteAndCheck38 纯说明只追加证据，不改变原版本或结论。
func (x *followupTest38) addNoteAndCheck38(t *testing.T, closed object) {
	t.Helper()
	db, ctx := x.a.db.Client, viewer.NewSystemViewerContext(t.Context())
	before := x.a.followupAs(t, x.a.reader, followupCall38{"detail", x.query}, 200)
	deliveries := db.HcmPerDelivery.Query().CountX(ctx)
	followups := db.HcmPerFollowup.Query().CountX(ctx)
	evidences := db.HcmPerEvidence.Query().CountX(ctx)
	item := object{"id": x.id, "edition": x.edition, "version": x.version}
	body := x.bodyFor38("note", item, "text-ref")
	// 同一说明两次提交只留一份证据，全部版本和投递保持原状。
	body["noteKey"] = "supplement-1"
	x.a.followupAs(t, x.a.reader, followupCall38{"note", body}, 200)
	x.a.followupAs(t, x.a.reader, followupCall38{"note", body}, 200)
	detail := x.a.followupAs(t, x.a.reader, followupCall38{"detail", x.query}, 200)
	require.Len(t, detail["notes"], 1)
	require.Equal(t, "supplement-1", detail["notes"].([]any)[0].(object)["key"])
	require.Equal(t, before["items"], detail["items"])
	require.Equal(t, deliveries, db.HcmPerDelivery.Query().CountX(ctx))
	require.Equal(t, followups, db.HcmPerFollowup.Query().CountX(ctx))
	require.Equal(t, evidences+1, db.HcmPerEvidence.Query().CountX(ctx))
}

// firstCorrection38 第一次更正接在已办结版本后，重放只回原结果。
func (x *followupTest38) firstCorrection38(t *testing.T, closed object) object {
	t.Helper()
	item := object{"id": x.id, "edition": x.edition, "version": x.version}
	body := x.correctBody38(item, "correction-1", "proof-c1")
	first := x.a.followupAs(t, x.a.reader, followupCall38{"correct", body}, 200)
	require.Equal(t, "2", first["edition"])
	require.Equal(t, x.id, first["priorId"])
	require.Equal(t, "CLOSED", first["status"])
	require.NotEqual(t, x.id, first["followupId"])
	require.Equal(t, first["followupId"], x.a.followupAs(t, x.a.reader, followupCall38{"correct", body}, 200)["followupId"])
	return first
}

// secondCorrection38 旧凭据换义及跳过最新前件均拒绝，第二次更正指向最新一版。
func (x *followupTest38) secondCorrection38(t *testing.T, closed, first object) {
	t.Helper()
	old := x.detailItem38(t, x.id)
	next := x.detailItem38(t, first["followupId"])
	x.a.followupAs(t, x.a.reader, followupCall38{"correct", x.correctBody38(next, "correction-1", "proof-c2")}, 409)
	x.a.followupAs(t, x.a.reader, followupCall38{"correct", x.correctBody38(old, "correction-2", "proof-c2")}, 409)
	second := x.a.followupAs(t, x.a.reader, followupCall38{"correct", x.correctBody38(next, "correction-2", "proof-c2")}, 200)
	require.Equal(t, "3", second["edition"])
	require.Equal(t, next["id"], second["priorId"])
	x.a.checkOriginal38(t, x.id, fmt.Sprint(closed["version"]))
}

// TestPER0038FollowupRace 两个更正竞争同一现行前件只成一笔，现行链保持唯一。
func TestPER0038FollowupRace(t *testing.T) {
	x := newFollowupTest38(t)
	x.a.grantFollowup38(t)
	x.item38(t)
	closed := x.closeItem38(t)
	now := object{"id": x.id, "edition": x.edition, "version": x.version}
	require.Empty(t, closed["deliveryState"])
	first := x.correctBody38(now, "race-a", "proof-a")
	other := x.correctBody38(now, "race-b", "proof-b")
	require.ElementsMatch(t, []int{200, 409}, x.a.raceFollowup38(t, first, other))
	x.a.checkRaceChain38(t)
}

// newFollowupTest38 准备真实入职批准和报到，报到同事务留下当日本人事项。
func newFollowupTest38(t *testing.T) *followupTest38 {
	t.Helper()
	a := followupExecution(t)
	authorizeOnboard(t, a.approvalEnv, a.spec)
	a.enableArrival42(t)
	a.report42(t, a.before.BusinessDate.Format(time.DateOnly), "31")
	return &followupTest38{a: a, query: object{"caseId": fmt.Sprint(a.docket.CaseID)}}
}

// grantFollowup38 只授原经办交接动作。
func (a *registeredExecution) grantFollowup38(t *testing.T) {
	t.Helper()
	perDirect(t, a.fixture, followupUser(t, a), "handle")
}

// bodyFor38 按入口动作构造办结或说明请求。
func (x *followupTest38) bodyFor38(action string, item object, proof string) object {
	out := object{"caseId": fmt.Sprint(x.a.docket.CaseID), "followupId": item["id"], "expectedEdition": item["edition"],
		"expectedVersion": item["version"], "proofRef": proof, "requestId": rand.Text()}
	if action == "close" {
		return out
	}
	return out
}

// correctBody38 构造更正请求，差异字段仅在需要时由测试补充。
func (x *followupTest38) correctBody38(item object, key, proof string) object {
	return object{"caseId": fmt.Sprint(x.a.docket.CaseID), "followupId": item["id"], "expectedEdition": item["edition"],
		"expectedVersion": item["version"], "correctionKey": key, "proofRef": proof, "requestId": rand.Text()}
}

// followupItems 只补本场景使用的经办与查看动作，不改原有入职目录。
func followupItems(items []object) []object {
	items = executionItems(items)
	states := []string{"FILL", "SUPPLEMENT", "VERIFY", "RETURNED", "APPROVING", "ARRIVAL", "COMPLETED", "ACTIVE", "EXIT"}
	items = append(items,
		object{"id": "per.handle", "resource": "personnel", "action": "handle", "name": "交接经办", "objects": items[0]["objects"],
			"profile": object{"fields": object{"handover": []string{"read", "write"}}, "states": states}},
		object{"id": "per.storeView", "resource": "personnel", "action": "storeView", "name": "交接查看", "objects": items[0]["objects"],
			"profile": object{"fields": object{"handover": []string{"read"}}, "states": states}},
		object{"id": "per.approvalView", "resource": "personnel", "action": "approvalView", "name": "交接审批查看", "objects": items[0]["objects"],
			"profile": object{"fields": object{"handover": []string{"read"}}, "states": states}})
	return items
}

// followupExecution 用 seedDocket0016 仓储夹具补登记稿，提交、核准与后续报到走 HTTP。
func followupExecution(t *testing.T) *registeredExecution {
	t.Helper()
	a := approvalAt(t, func(items []object) []object {
		items[0]["objects"].([]object)[0]["key"] = "4001"
		return followupItems(items)
	}, "4001")
	officer := a.approvalAgent(t, "execute", "terminate")
	spec := onboardFixture(t, a)
	sent := a.submitApproval(t)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	row := db.HcmRevision.Query().OnlyX(ctx)
	d := seedDocket0016(t, a, row)
	got := approvalConfirm(t, a.checker, approvalAction(sent, "APPROVE"))
	sample := &takeoverSample{approvalEnv: a, officer: officer, docket: d, before: db.HcmRevision.GetX(ctx, row.ID)}
	return &registeredExecution{sample, spec, got}
}

// followupUser 从原经办直授还原责任人的平台账号。
func followupUser(t *testing.T, a *registeredExecution) int64 {
	t.Helper()
	g := a.db.Client.HcmDirectGrant.Query().Where(hcmdirectgrant.MembershipID(a.docket.OwnerMember), hcmdirectgrant.ItemID("per.entry")).
		OnlyX(viewer.NewSystemViewerContext(t.Context()))
	return g.UserID
}

// checkOriginal38 原行结论仅因被替代失去现行性，内容保持只读。
func (a *registeredExecution) checkOriginal38(t *testing.T, id, version string) {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	row := db.HcmPerFollowup.GetX(ctx, mustID38(t, id))
	require.Equal(t, "CLOSED", row.Status)
	require.Equal(t, "closed-proof", row.ProofRef)
	require.Equal(t, int64(1), row.Edition)
	require.NotNil(t, row.SupersededAt)
	require.Equal(t, mustID38(t, version)+1, row.Version)
}

// checkRaceChain38 并发后只有一条现行版本并承接原事项。
func (a *registeredExecution) checkRaceChain38(t *testing.T) {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	require.Equal(t, 1, db.HcmPerFollowup.Query().Where(hcmperfollowup.CaseID(a.docket.CaseID), hcmperfollowup.SupersededAtIsNil()).CountX(ctx))
	active := db.HcmPerFollowup.Query().Where(hcmperfollowup.CaseID(a.docket.CaseID), hcmperfollowup.SupersededAtIsNil()).OnlyX(ctx)
	require.Equal(t, int64(2), active.Edition)
}

// mustID38 解析测试文本编号。
func mustID38(t *testing.T, raw string) int64 {
	t.Helper()
	var n int64
	_, err := fmt.Sscan(raw, &n)
	require.NoError(t, err)
	return n
}

// followupAs 以指定已登录身份调用交接事项入口。
func (a *registeredExecution) followupAs(t *testing.T, f *fixture, call followupCall38, want int) object {
	t.Helper()
	return postFollowup38(t, f, call, want)
}

// postFollowup38 发送真实 HTTP 交接事项请求并核对状态码。
func postFollowup38(t *testing.T, f *fixture, call followupCall38, want int) object {
	t.Helper()
	body, err := json.Marshal(call.body)
	require.NoError(t, err)
	req := httptest.NewRequest(http.MethodPost, "/admin/v1/"+followupPath38+call.action, strings.NewReader(string(body)))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+f.token)
	out := httptest.NewRecorder()
	f.http.ServeHTTP(out, req)
	var reply object
	if out.Body.Len() > 0 {
		_ = json.Unmarshal(out.Body.Bytes(), &reply)
	}
	require.Equal(t, want, out.Code, reply)
	return reply
}

// raceFollowup38 并发提交两个更正，忙等按同一请求号重排后返回各自最终状态码。
func (a *registeredExecution) raceFollowup38(t *testing.T, first, second object) []int {
	t.Helper()
	var wait sync.WaitGroup
	codes := make([]int, 2)
	for i, body := range []object{first, second} {
		wait.Add(1)
		go func(i int, body object) {
			defer wait.Done()
			codes[i] = a.followupCode38(t, body)
		}(i, body)
	}
	wait.Wait()
	return codes
}

// followupCode38 只返回状态码；并发限额（429）忙等后重排同一请求，服务故障不重试。
func (a *registeredExecution) followupCode38(t *testing.T, body object) int {
	t.Helper()
	for retry := 0; retry < 20; retry++ {
		// 每次以同一请求号重排，直到离开资源繁忙状态。
		data, err := json.Marshal(body)
		require.NoError(t, err)
		req := httptest.NewRequest(http.MethodPost, "/admin/v1/"+followupPath38+"correct", strings.NewReader(string(data)))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+a.reader.token)
		out := httptest.NewRecorder()
		a.reader.http.ServeHTTP(out, req)
		if out.Code != 429 {
			return out.Code
		}
		time.Sleep(50 * time.Millisecond)
	}
	return 429
}
