// 提交、核对、退回和撤回全程走真实接口。申请通过前什么都不变，通过后与原有关联结果一致。
package server_test

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmaccountepoch"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmevent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpersonbinding"
	"go-wind-admin/pkg/entgo/viewer"
)

// request 组成一份提交内容，账号版本取自用户编辑页。
func (e *linkEnv) request(t *testing.T, user uint32, staff object) object {
	t.Helper()
	v := e.call(t, fmt.Sprint(editorPath, "?userId=", user), nil, 200)
	return object{"userId": user, "accountVersion": v["account"].(object)["version"], "ref": staff["ref"], "reason": "老员工开通账号", "requestKey": rand.Text()}
}

// submit 由首任管理员为账号选定一名员工，返回申请号。
func (e *linkEnv) submit(t *testing.T, user uint32, no string) any {
	t.Helper()
	got := e.call(t, linkPath+"/submit", e.request(t, user, one(t, e.fixture, no)), 200)
	require.Equal(t, "OPEN", got["state"])
	return got["id"]
}

// open 一位管理员看到的待核申请。
func (e *linkEnv) open(t *testing.T, f *fixture) []object { return linkRows(t, f, "OPEN") }

// linkRows 一位管理员看到的某一类申请。
func linkRows(t *testing.T, f *fixture, view string) []object {
	t.Helper()
	got := f.call(t, linkPath+"?view="+view, nil, 200)
	list, _ := got["items"].([]any)
	rows := make([]object, 0, len(list))
	for _, v := range list {
		rows = append(rows, v.(object))
	}
	require.Equal(t, fmt.Sprint(len(rows)), fmt.Sprint(got["total"]))
	return rows
}

// decide 按核对人此刻看到的内容组成通过请求。
func (e *linkEnv) decide(t *testing.T, f *fixture, id any) object {
	t.Helper()
	for _, r := range e.open(t, f) {
		if r["id"] == id {
			return object{"id": id, "revision": r["revision"]}
		}
	}
	t.Fatal("待核清单里没有这份申请", id)
	return nil
}

// approve 由第二位管理员通过。
func (e *linkEnv) approve(t *testing.T, id any) {
	t.Helper()
	got := e.second.call(t, linkPath+"/approve", e.decide(t, e.second, id), 200)
	require.Equal(t, object{"id": id, "state": "APPROVED"}, got)
}

// endRoster 由另一位管理员撤销花名册授权，零是首任管理员，一是第二位。
func (e *linkEnv) endRoster(t *testing.T, n int) {
	t.Helper()
	giver := []*fixture{e.second, e.fixture}[n]
	q := directRequest(t, giver, float64(e.ids[n]), "REVOKE")
	q["recordId"], q["recordVersion"] = e.rosters[n]["id"], e.rosters[n]["version"]
	directCommit(t, giver, q)
}

// state 与关联有关的全部数据，用来证明拒绝和待核都没有改动。
func (e *linkEnv) state(t *testing.T) string {
	t.Helper()
	db, ctx := e.db.Client, viewer.NewSystemViewerContext(t.Context())
	return flat(t, []any{db.HcmPersonBinding.Query().Order(ent.Asc("id")).AllX(ctx), db.HcmAccountEpoch.Query().Order(ent.Asc(hcmaccountepoch.FieldID)).AllX(ctx),
		db.HcmAssignment.Query().Order(ent.Asc("id")).AllX(ctx), db.HcmDirectGrant.Query().Order(ent.Asc("id")).AllX(ctx),
		db.HcmEvent.Query().Where(hcmevent.EventCodeHasPrefix("ACCOUNT_")).CountX(ctx)})
}

// detailsOf 某类业务记录的正文。
func (e *linkEnv) detailsOf(t *testing.T, code string) []string {
	t.Helper()
	rows := e.db.Client.HcmEvent.Query().Where(hcmevent.EventCode(code)).Order(ent.Asc(hcmevent.FieldID)).AllX(viewer.NewSystemViewerContext(t.Context()))
	out := make([]string, 0, len(rows))
	for _, r := range rows {
		out = append(out, string(r.Details))
	}
	return out
}

// TestPERPersonLinkFlow T4、T5：提交不改变任何东西，另一人通过后才生效，本人重新登录能看资料。
func TestPERPersonLinkFlow(t *testing.T) {
	e := newLinkEnv(t)
	file := e.hire(t, linkStaff{name: "合成甲", no: "0101", store: 4001, from: -30})
	id, login := e.account(t, "worker_a", "合成甲")
	worker := directLogin(t, e.fixture, login)
	before := e.state(t)
	link := e.submit(t, id, "0101")
	// 账号、关联、授权和登录都与提交前相同。
	require.Equal(t, before, e.state(t))
	worker.call(t, "me", nil, 200)
	// 没有对上人的账号能打开我的资料，但里面没有任何内容。
	require.Equal(t, object{"linked": false, "name": "", "jobs": []any{}}, worker.call(t, myProfilePath, nil, 200))
	e.checkOpenRow(t, link, id)
	e.approve(t, link)
	rows := e.bindings(t, id)
	require.Len(t, rows, 1)
	require.Equal(t, []any{e.staffKey(t, file), fmt.Sprint("person-link:", link)}, []any{rows[0].PersonKey, rows[0].EvidenceRef})
	// 旧登录失效，重新登录后能看到本人资料。
	worker.call(t, "me", nil, 401)
	require.Equal(t, []any{true, "合成甲"}, profileOf(t, e.fixture, login))
	e.checkLinkRecord(t, link, id)
}

// profileOf 重新登录后本人资料里的关联状态和姓名。
func profileOf(t *testing.T, f *fixture, login object) []any {
	t.Helper()
	mine := directLogin(t, f, login).call(t, myProfilePath, nil, 200)
	return []any{mine["linked"], mine["name"]}
}

// checkOpenRow 核对人看到账号、员工、提交人、时间和原因，没有人员标识。
func (e *linkEnv) checkOpenRow(t *testing.T, link any, user uint32) {
	t.Helper()
	row := e.open(t, e.second)[0]
	require.NotContains(t, flat(t, row), "secret-")
	require.NotEmpty(t, row["submittedAt"])
	require.Equal(t, object{"name": "合成甲", "staffNo": "0101", "store": "一店", "position": "一店店员"}, row["employee"])
	require.Equal(t, []any{link, "OPEN", "BIND", "worker_a", "合成甲", float64(user), float64(e.ids[0]), "老员工开通账号"},
		[]any{row["id"], row["state"], row["action"], row["username"], row["realname"], row["userId"], row["submitterId"], row["reason"]})
	require.Equal(t, []any{true, true, false, false, ""}, []any{row["canApprove"], row["canReturn"], row["canWithdraw"], row["nameDiffers"], row["blocked"]})
	// 提交人自己只能撤回。
	mine := e.open(t, e.fixture)[0]
	require.Equal(t, []any{false, false, true, "PERSON_LINK_SAME_PERSON"}, []any{mine["canApprove"], mine["canReturn"], mine["canWithdraw"], mine["blocked"]})
}

// checkLinkRecord 账号记录写明提交人、核对人、时间和原因，已处理清单也能查到。
func (e *linkEnv) checkLinkRecord(t *testing.T, link any, user uint32) {
	t.Helper()
	raw, body := e.detailsOf(t, "ACCOUNT_BIND"), object{}
	require.NoError(t, json.Unmarshal([]byte(raw[len(raw)-1]), &body))
	review := body["review"].(object)
	require.Equal(t, []any{float64(e.ids[0]), float64(e.ids[1]), link, "老员工开通账号"},
		[]any{review["submitter"], review["reviewer"], fmt.Sprint(review["application"]), body["reason"]})
	// 两个时刻都有，提交在前，同一时区。
	first, last := moment(t, review["submittedAt"]), moment(t, review["reviewedAt"])
	require.True(t, first.Before(last) && first.Location() == time.UTC && last.Location() == time.UTC)
	require.NotContains(t, strings.Join(append(raw, e.detailsOf(t, "PERSON_LINK_SUBMIT")...), ""), "secret-")
	require.Empty(t, e.open(t, e.second))
	row := linkRows(t, e.fixture, "DONE")[0]
	require.Equal(t, []any{link, "APPROVED", float64(user), float64(e.ids[0]), float64(e.ids[1])}, []any{row["id"], row["state"], row["userId"], row["submitterId"], row["reviewerId"]})
	require.NotEmpty(t, row["reviewedAt"])
}

// moment 业务记录里的时刻。
func moment(t *testing.T, v any) time.Time {
	t.Helper()
	at, err := time.Parse(time.RFC3339Nano, fmt.Sprint(v))
	require.NoError(t, err)
	return at
}

// TestPERPersonLinkSelf T6：提交人本人和提交人的另一个账号都不能通过，也不能退回。
func TestPERPersonLinkSelf(t *testing.T) {
	e := newLinkEnv(t)
	e.hire(t, linkStaff{name: "合成甲", no: "0101", store: 4001, from: -30})
	id, _ := e.account(t, "worker_a", "合成甲")
	link := e.submit(t, id, "0101")
	e.refuseReview(t, e.fixture, link)
	// 两份档案已经合并成一个人，账号仍各自对应原来的标识。
	e.mergeAdmins(t)
	e.refuseReview(t, e.second, link)
	// 第二个账号直接对应同一个人。
	ctx := viewer.NewSystemViewerContext(t.Context())
	e.db.Client.HcmPersonBinding.Update().Where(hcmpersonbinding.UserID(int64(e.ids[1]))).SetPersonKey("m1").ExecX(ctx)
	editCatalog(t, func(c object) { c["managers"].([]any)[1].(object)["personKey"] = "m1" })
	e.refuseReview(t, e.second, link)
	require.Len(t, e.open(t, e.second), 1)
}

// refuseReview 同一个人通过和退回都拒绝，数据不变。
func (e *linkEnv) refuseReview(t *testing.T, f *fixture, link any) {
	t.Helper()
	before := e.state(t)
	linkDenied(t, f, linkPath+"/approve", e.decide(t, f, link), "403 PERSON_LINK_SAME_PERSON")
	linkDenied(t, f, linkPath+"/return", object{"id": link, "reason": "自己退回"}, "403 PERSON_LINK_SAME_PERSON")
	require.Equal(t, before, e.state(t))
}

// mergeAdmins 两位管理员各建一份档案，再把第二份并入第一份。
func (e *linkEnv) mergeAdmins(t *testing.T) {
	t.Helper()
	keep := e.hire(t, linkStaff{name: "合成管理员", no: "0901", key: "m1", store: 4001, from: -30})
	gone := e.hire(t, linkStaff{name: "合成管理员", no: "0902", key: "m2", store: 4001, from: -30})
	e.db.Client.HcmPerPerson.UpdateOneID(gone).SetState("MERGED").SetCanonicalID(keep).ExecX(viewer.NewSystemViewerContext(t.Context()))
}

// TestPERPersonLinkOwnAccount T6：被办理的就是核对人自己的账号时，不能由核对人通过。
func TestPERPersonLinkOwnAccount(t *testing.T) {
	e := newLinkEnv(t)
	e.hire(t, linkStaff{name: "第二管理员", no: "0102", store: 4001, from: -30})
	link := e.submit(t, e.ids[1], "0102")
	before := e.state(t)
	linkDenied(t, e.second, linkPath+"/approve", e.decide(t, e.second, link), "403 PERSON_LINK_SAME_PERSON")
	require.Equal(t, before, e.state(t))
}

// TestPERPersonLinkOwnFile T6：被对应的员工就是核对人本人时，不能由核对人通过。
func TestPERPersonLinkOwnFile(t *testing.T) {
	f := personnelFixture(t, linkItems)
	e := &linkEnv{fixture: f, book: f.db.Client.HcmBook.Query().OnlyX(viewer.NewSystemViewerContext(t.Context()))}
	catalog(t, f, "link")
	// 首任管理员还没有对上账号，身份只来自授权目录的登记。
	registerPerson(t, "admin-verified")
	e.secondAdmin(t)
	picked, _ := find(t, e.second, object{"source": "LIST", "query": "合成原人员"})
	id, _ := e.account(t, "worker_a", "合成原人员")
	in := e.request(t, id, picked[0])
	in["source"] = "LIST"
	link := e.second.call(t, linkPath+"/submit", in, 200)["id"]
	linkDenied(t, e.fixture, linkPath+"/approve", e.decide(t, e.fixture, link), "403 PERSON_LINK_SAME_PERSON")
	require.Empty(t, e.bindings(t, id))
}

// TestPERPersonLinkName T7：显示名与员工姓名不同时有提示，不明确确认就不能通过。
func TestPERPersonLinkName(t *testing.T) {
	e := newLinkEnv(t)
	e.hire(t, linkStaff{name: "合成甲", no: "0101", store: 4001, from: -30})
	id, _ := e.account(t, "worker_a", "合成乙")
	link := e.submit(t, id, "0101")
	require.Equal(t, true, e.open(t, e.second)[0]["nameDiffers"])
	in := e.decide(t, e.second, link)
	linkDenied(t, e.second, linkPath+"/approve", in, "409 PERSON_LINK_NAME")
	require.Empty(t, e.bindings(t, id))
	in["acceptNameDifference"] = true
	e.second.call(t, linkPath+"/approve", in, 200)
	require.Len(t, e.bindings(t, id), 1)
	// 已处理的记录留下核对人确认过姓名不同。
	require.Contains(t, strings.Join(e.detailsOf(t, "PERSON_LINK_APPROVE"), ""), "nameDiffers")
}

// TestPERPersonLinkReturn T9：退回要写原因，提交人看得到，可以重新提交。处理过的申请不能再处理。
func TestPERPersonLinkReturn(t *testing.T) {
	e := newLinkEnv(t)
	e.hire(t, linkStaff{name: "合成甲", no: "0101", store: 4001, from: -30})
	id, _ := e.account(t, "worker_a", "合成甲")
	link := e.submit(t, id, "0101")
	before, late := e.state(t), e.decide(t, e.second, link)
	for _, reason := range []string{"", " ", strings.Repeat("字", 501)} {
		linkDenied(t, e.second, linkPath+"/return", object{"id": link, "reason": reason}, "400 PERSON_LINK_INVALID")
	}
	in := object{"id": link, "reason": "工号不对"}
	require.Equal(t, object{"id": link, "state": "RETURNED"}, e.second.call(t, linkPath+"/return", in, 200))
	require.Equal(t, object{"id": link, "state": "RETURNED"}, e.second.call(t, linkPath+"/return", in, 200))
	require.Len(t, e.detailsOf(t, "PERSON_LINK_RETURN"), 1)
	row := linkRows(t, e.fixture, "DONE")[0]
	require.Equal(t, []any{"RETURNED", "工号不对", float64(e.ids[1])}, []any{row["state"], row["reviewReason"], row["reviewerId"]})
	linkDenied(t, e.second, linkPath+"/approve", late, "409 PERSON_LINK_CLOSED")
	linkDenied(t, e.fixture, linkPath+"/withdraw", object{"id": link}, "409 PERSON_LINK_CLOSED")
	require.Equal(t, before, e.state(t))
	e.approve(t, e.submit(t, id, "0101"))
}

// TestPERPersonLinkReturnBlind T9：核对人没有花名册范围时看不到员工资料，不能通过，但可以退回。
func TestPERPersonLinkReturnBlind(t *testing.T) {
	e := newLinkEnv(t)
	e.hire(t, linkStaff{name: "合成甲", no: "0101", store: 4001, from: -30})
	id, _ := e.account(t, "worker_a", "合成甲")
	link := e.submit(t, id, "0101")
	e.endRoster(t, 1)
	row := e.open(t, e.second)[0]
	require.Equal(t, []any{nil, false, true, "PERSON_LINK_ROSTER"}, []any{row["employee"], row["canApprove"], row["canReturn"], row["blocked"]})
	require.NotContains(t, flat(t, row), "0101")
	linkDenied(t, e.second, linkPath+"/approve", object{"id": link, "revision": row["revision"]}, "403 PERSON_LINK_ROSTER")
	require.Empty(t, e.bindings(t, id))
	e.second.call(t, linkPath+"/return", object{"id": link, "reason": "看不到这名员工"}, 200)
}

// TestPERPersonLinkWithdraw T9：只有提交人能撤回，撤回后不能再通过，可以重新提交。
func TestPERPersonLinkWithdraw(t *testing.T) {
	e := newLinkEnv(t)
	e.hire(t, linkStaff{name: "合成甲", no: "0101", store: 4001, from: -30})
	id, _ := e.account(t, "worker_a", "合成甲")
	link := e.submit(t, id, "0101")
	before, late := e.state(t), e.decide(t, e.second, link)
	linkDenied(t, e.second, linkPath+"/withdraw", object{"id": link}, "403 PERSON_LINK_FORBIDDEN")
	for range 2 {
		require.Equal(t, object{"id": link, "state": "WITHDRAWN"}, e.call(t, linkPath+"/withdraw", object{"id": link}, 200))
	}
	require.Len(t, e.detailsOf(t, "PERSON_LINK_WITHDRAW"), 1)
	linkDenied(t, e.second, linkPath+"/approve", late, "409 PERSON_LINK_CLOSED")
	linkDenied(t, e.second, linkPath+"/approve", object{"id": "999999", "revision": "x"}, "404 PERSON_LINK_NOT_FOUND")
	require.Equal(t, before, e.state(t))
	e.approve(t, e.submit(t, id, "0101"))
}

// TestPERPersonLinkRebind T17：换人时旧关联结束，原有授权全部收回，清单先写明会收回几项。
func TestPERPersonLinkRebind(t *testing.T) {
	e := newLinkEnv(t)
	e.hire(t, linkStaff{name: "合成甲", no: "0101", store: 4001, from: -30})
	next := e.hire(t, linkStaff{name: "合成乙", no: "0102", store: 4001, from: -30})
	id, login := e.account(t, "worker_a", "合成乙")
	require.Equal(t, "APPROVED", e.decideAs(t, e.submit(t, id, "0101"))["state"])
	perDirect(t, e.fixture, float64(id), "roster")
	worker := directLogin(t, e.fixture, login)
	link := e.submit(t, id, "0102")
	row := e.open(t, e.second)[0]
	// 单独授予的花名册也会收回，要算在内。
	require.Equal(t, []any{"REBIND", "合成甲", "1", "0"}, []any{row["action"], row["previousName"], row["assignments"], row["delegations"]})
	day := object{"day": workDay(t, 0).Format(time.DateOnly)}
	worker.call(t, rosterPath+"list", day, 200)
	e.approve(t, link)
	e.checkReplaced(t, id, next)
	// 旧登录失效，新身份没有继承前一个人的授权。处理记录保留当时收回的数量。
	worker.call(t, "me", nil, 401)
	directLogin(t, e.fixture, login).call(t, rosterPath+"list", day, 403)
	require.Equal(t, "1", linkRows(t, e.second, "DONE")[0]["assignments"])
}

// checkReplaced 旧关联已经结束并保留，新关联对应换上的员工。
func (e *linkEnv) checkReplaced(t *testing.T, user uint32, file int64) {
	t.Helper()
	rows := e.bindings(t, user)
	require.Len(t, rows, 2)
	require.NotNil(t, rows[0].EndedAt)
	require.Equal(t, []any{e.staffKey(t, file), true}, []any{rows[1].PersonKey, rows[1].EndedAt == nil})
}

// decideAs 明确接受姓名不同后通过。
func (e *linkEnv) decideAs(t *testing.T, link any) object {
	t.Helper()
	in := e.decide(t, e.second, link)
	in["acceptNameDifference"] = true
	return e.second.call(t, linkPath+"/approve", in, 200)
}

// TestPERPersonLinkReplay T10：重复提交、重复通过返回同一结果，同一请求号换内容要拒绝。
func TestPERPersonLinkReplay(t *testing.T) {
	e := newLinkEnv(t)
	e.hire(t, linkStaff{name: "合成甲", no: "0101", store: 4001, from: -30})
	id, _ := e.account(t, "worker_a", "合成甲")
	in := e.request(t, id, one(t, e.fixture, "0101"))
	first := e.call(t, linkPath+"/submit", in, 200)
	require.Equal(t, first, e.call(t, linkPath+"/submit", in, 200))
	require.Len(t, e.detailsOf(t, "PERSON_LINK_SUBMIT"), 1)
	in["reason"] = "换个原因"
	linkDenied(t, e.fixture, linkPath+"/submit", in, "409 PERSON_LINK_CONFLICT")
	q := e.decide(t, e.second, first["id"])
	got := e.second.call(t, linkPath+"/approve", q, 200)
	require.Equal(t, got, e.second.call(t, linkPath+"/approve", q, 200))
	require.Len(t, e.bindings(t, id), 1)
	require.Len(t, e.detailsOf(t, "PERSON_LINK_APPROVE"), 1)
	// 已通过的提交再次重试，返回现在的状态。
	in["reason"] = "老员工开通账号"
	require.Equal(t, object{"id": first["id"], "state": "APPROVED"}, e.call(t, linkPath+"/submit", in, 200))
}
