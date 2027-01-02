// 提交后情况有变、两人同时办理和写入中途失败，都不能留下错误的关联。
package server_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperemployment"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpersegment"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperterm"
	"go-wind-admin/pkg/entgo/viewer"
)

// linkPending 一份已提交的申请，以及核对人打开页面时看到的版本。
type linkPending struct {
	*linkEnv        // 两位管理员和门店
	file     int64  // 员工档案编号
	user     uint32 // 待对应账号
	link     any    // 申请号
	seen     object // 核对人手里的通过请求
}

// newLinkPending 为一名在职员工提交申请，核对人已经打开页面。
func newLinkPending(t *testing.T) *linkPending {
	t.Helper()
	p := &linkPending{linkEnv: newLinkEnv(t)}
	p.file = p.hire(t, linkStaff{name: "合成甲", no: "0101", store: 4001, from: -30})
	p.user, _ = p.account(t, "worker_a", "合成甲")
	p.link = p.submit(t, p.user, "0101")
	p.seen = p.decide(t, p.second, p.link)
	return p
}

// refuse 用旧页面通过时按固定原因拒绝，关联和登录都不变，清单也标出同一原因。
func (p *linkPending) refuse(t *testing.T, want string) {
	t.Helper()
	before := p.state(t)
	linkDenied(t, p.second, linkPath+"/approve", p.seen, want)
	require.Equal(t, before, p.state(t))
	// 申请仍然待核，只是不能通过。
	rows := p.open(t, p.second)
	require.Len(t, rows, 1)
	require.Equal(t, want, fmt.Sprint(want[:4], rows[0]["blocked"]))
	require.Equal(t, false, rows[0]["canApprove"])
}

// TestPERPersonLinkAccountChanged T8：账号停用，或停用后又启用，原申请都不能通过。
func TestPERPersonLinkAccountChanged(t *testing.T) {
	p := newLinkPending(t)
	editorAction(t, p.fixture, float64(p.user), "DISABLE")
	p.refuse(t, "409 PERSON_LINK_ACCOUNT")
	editorAction(t, p.fixture, float64(p.user), "ENABLE")
	p.refuse(t, "409 PERSON_LINK_ACCOUNT")
}

// TestPERPersonLinkLeft T8：员工已经离职，原申请不能通过。
func TestPERPersonLinkLeft(t *testing.T) {
	p := newLinkPending(t)
	ctx, db, today := viewer.NewSystemViewerContext(t.Context()), p.db.Client, workDay(t, 0)
	tx, err := db.Tx(ctx)
	require.NoError(t, err)
	defer func() { _ = tx.Rollback() }()
	job := tx.HcmPerEmployment.Query().Where(hcmperemployment.PersonID(p.file)).OnlyX(ctx)
	job.Update().SetValidUntil(today).SetExitRef("exit").ExecX(ctx)
	tx.HcmPerSegment.Update().Where(hcmpersegment.EmploymentID(job.ID)).SetValidUntil(today).ExecX(ctx)
	tx.HcmPerTerm.Update().Where(hcmperterm.EmploymentID(job.ID)).SetValidUntil(today).ExecX(ctx)
	require.NoError(t, tx.Commit())
	p.refuse(t, "409 PERSON_LINK_PERSON")
}

// TestPERPersonLinkTaken T8：这名员工已经通过别的途径对上另一个账号。
func TestPERPersonLinkTaken(t *testing.T) {
	p := newLinkPending(t)
	other, _ := p.account(t, "worker_b", "合成甲")
	linkPerson(t, p.fixture, other, p.staffKey(t, p.file))
	p.refuse(t, "409 PERSON_LINK_TAKEN")
}

// TestPERPersonLinkSubmitterGone T8：提交人的账号有变化后，原申请作废，只能退回。
func TestPERPersonLinkSubmitterGone(t *testing.T) {
	p := newLinkPending(t)
	ctx := viewer.NewSystemViewerContext(t.Context())
	p.db.Client.HcmAccountEpoch.UpdateOneID(int64(p.ids[0])).AddVersion(1).ExecX(ctx)
	p.refuse(t, "409 PERSON_LINK_SUBMITTER")
	p.second.call(t, linkPath+"/return", object{"id": p.link, "reason": "提交人已变动"}, 200)
}

// TestPERPersonLinkViewChanged T8：核对人看到的内容变了，要重新看过才能通过。
func TestPERPersonLinkViewChanged(t *testing.T) {
	p := newLinkPending(t)
	ctx := viewer.NewSystemViewerContext(t.Context())
	p.db.Client.HcmPerPerson.UpdateOneID(p.file).SetDisplayName("合成丙").ExecX(ctx)
	p.seen["acceptNameDifference"] = true
	before := p.state(t)
	linkDenied(t, p.second, linkPath+"/approve", p.seen, "409 PERSON_LINK_CONFLICT")
	require.Equal(t, before, p.state(t))
	p.decideAs(t, p.link)
	require.Len(t, p.bindings(t, p.user), 1)
}

// TestPERPersonLinkClaims T2、T11：已对应或已有申请的员工和账号都不能再提交。
func TestPERPersonLinkClaims(t *testing.T) {
	p := newLinkPending(t)
	p.hire(t, linkStaff{name: "合成乙", no: "0102", store: 4001, from: -30})
	other, _ := p.account(t, "worker_b", "合成乙")
	got := one(t, p.fixture, "0101")
	require.Equal(t, []any{false, "PENDING"}, []any{got["selectable"], got["blocked"]})
	linkDenied(t, p.fixture, linkPath+"/submit", p.request(t, other, got), "409 PERSON_LINK_PENDING")
	linkDenied(t, p.fixture, linkPath+"/submit", p.request(t, p.user, one(t, p.fixture, "0102")), "409 PERSON_LINK_PENDING")
	p.approve(t, p.link)
	got = one(t, p.fixture, "0101")
	require.Equal(t, []any{false, "LINKED"}, []any{got["selectable"], got["blocked"]})
	linkDenied(t, p.fixture, linkPath+"/submit", p.request(t, other, got), "409 PERSON_LINK_TAKEN")
	// 停用的账号以后还能启用，这名员工同样不能再选。
	editorAction(t, p.fixture, float64(p.user), "DISABLE")
	got = one(t, p.fixture, "0101")
	require.Equal(t, []any{false, "LINKED_DISABLED"}, []any{got["selectable"], got["blocked"]})
	linkDenied(t, p.fixture, linkPath+"/submit", p.request(t, other, got), "409 PERSON_LINK_TAKEN")
}

// TestPERPersonLinkStale T3：旧的选择凭据、别人的凭据和旧账号版本都不能提交。
func TestPERPersonLinkStale(t *testing.T) {
	e := newLinkEnv(t)
	e.hire(t, linkStaff{name: "合成甲", no: "0101", store: 4001, from: -30})
	id, _ := e.account(t, "worker_a", "合成甲")
	mine := e.request(t, id, one(t, e.fixture, "0101"))
	linkDenied(t, e.second, linkPath+"/submit", mine, "409 PERSON_LINK_PERSON")
	for key, bad := range map[string][2]any{"ref": {"", "400 PERSON_LINK_INVALID"}, "reason": {" ", "400 PERSON_LINK_INVALID"}, "requestKey": {"有空格 ", "400 PERSON_LINK_INVALID"},
		"accountVersion": {"99", "409 PERSON_LINK_ACCOUNT"}, "userId": {999999, "404 PERSON_LINK_NOT_FOUND"}} {
		in := object{}
		for k, v := range mine {
			in[k] = v
		}
		in[key] = bad[0]
		linkDenied(t, e.fixture, linkPath+"/submit", in, bad[1].(string))
	}
	// 员工不再属于提交人的花名册，原来选中的凭据也不能用。
	e.endRoster(t, 0)
	linkDenied(t, e.fixture, linkPath+"/submit", mine, "403 PERSON_LINK_ROSTER")
	require.Empty(t, linkRows(t, e.second, "OPEN"))
}

// linkPost 在独立协程发出请求，只回收状态码。
func linkPost(f *fixture, path string, in object, out chan<- int, start <-chan struct{}) {
	raw, _ := json.Marshal(in)
	req := httptest.NewRequest(http.MethodPost, "/admin/v1/"+linkPath+path, bytes.NewReader(raw))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+f.token)
	rec := httptest.NewRecorder()
	<-start
	f.http.ServeHTTP(rec, req)
	out <- rec.Code
}

// linkRace 两个请求同时开始，返回两个状态码，成功的排在前面。
func linkRace(f, g *fixture, path [2]string, in [2]object) [2]int {
	start, out := make(chan struct{}), make(chan int, 2)
	go linkPost(f, path[0], in[0], out, start)
	go linkPost(g, path[1], in[1], out, start)
	close(start)
	a, b := <-out, <-out
	return [2]int{min(a, b), max(a, b)}
}

// TestPERPersonLinkRaceSubmit T11：两人同时为同一个人、同一个账号提交，只有一份成功。
func TestPERPersonLinkRaceSubmit(t *testing.T) {
	e := newLinkEnv(t)
	e.hire(t, linkStaff{name: "合成甲", no: "0101", store: 4001, from: -30})
	e.hire(t, linkStaff{name: "合成乙", no: "0102", store: 4001, from: -30})
	a, _ := e.account(t, "worker_a", "合成甲")
	b, _ := e.account(t, "worker_b", "合成甲")
	mine, theirs := one(t, e.fixture, "0101"), one(t, e.second, "0101")
	got := linkRace(e.fixture, e.second, [2]string{"/submit", "/submit"}, [2]object{e.request(t, a, mine), e.request(t, b, theirs)})
	require.Equal(t, [2]int{200, 409}, got)
	require.Len(t, e.open(t, e.second), 1)
	// 同一个账号由两人分别选了不同员工。
	e.call(t, linkPath+"/withdraw", object{"id": e.withdrawable(t)}, 200)
	two := [2]object{e.request(t, a, mine), e.request(t, a, one(t, e.second, "0102"))}
	require.Equal(t, [2]int{200, 409}, linkRace(e.fixture, e.second, [2]string{"/submit", "/submit"}, two))
	require.Len(t, e.open(t, e.second), 1)
}

// withdrawable 首任管理员可以撤回的申请，由第二位管理员抢先时先退回并重新提交一份。
func (e *linkEnv) withdrawable(t *testing.T) any {
	t.Helper()
	row := e.open(t, e.fixture)[0]
	if row["canWithdraw"] == true {
		return row["id"]
	}
	e.call(t, linkPath+"/return", object{"id": row["id"], "reason": "换人提交"}, 200)
	return e.submit(t, uint32(row["userId"].(float64)), "0101")
}

// TestPERPersonLinkRaceReview T11：通过与撤回、两次通过同时到达，只有一个结果。
func TestPERPersonLinkRaceReview(t *testing.T) {
	p := newLinkPending(t)
	got := linkRace(p.fixture, p.second, [2]string{"/withdraw", "/approve"}, [2]object{{"id": p.link}, p.seen})
	require.Equal(t, [2]int{200, 409}, got)
	done := linkRows(t, p.second, "DONE")
	require.Len(t, done, 1)
	require.Equal(t, done[0]["state"] == "APPROVED", len(p.bindings(t, p.user)) == 1)
	if done[0]["state"] == "WITHDRAWN" {
		p.link = p.submit(t, p.user, "0101")
		p.seen = p.decide(t, p.second, p.link)
	}
	// 同一位核对人连点两次，两次都成功返回，只写一份关联。
	require.Equal(t, [2]int{200, 200}, linkRace(p.second, p.second, [2]string{"/approve", "/approve"}, [2]object{p.seen, p.seen}))
	require.Len(t, p.bindings(t, p.user), 1)
}

// TestPERPersonLinkRollback T12：第一条或第二条业务记录写入失败时整体撤销，恢复后能重新办理。
func TestPERPersonLinkRollback(t *testing.T) {
	for _, nth := range []int32{1, 2} {
		t.Run(fmt.Sprint("第", nth, "条记录"), func(t *testing.T) {
			p := newLinkPending(t)
			before := p.state(t)
			failEvent(p.fixture, nth)
			linkDenied(t, p.second, linkPath+"/approve", p.seen, "503 PERSON_LINK_UNAVAILABLE")
			require.Equal(t, before, p.state(t))
			require.Len(t, p.open(t, p.second), 1)
			require.Empty(t, p.detailsOf(t, "PERSON_LINK_APPROVE"))
			p.approve(t, p.link)
		})
	}
}

// TestPERPersonLinkRollbackSubmit T12：提交的记录写不进去时不留下申请，恢复后同一请求能办成。
func TestPERPersonLinkRollbackSubmit(t *testing.T) {
	e := newLinkEnv(t)
	e.hire(t, linkStaff{name: "合成甲", no: "0101", store: 4001, from: -30})
	id, _ := e.account(t, "worker_a", "合成甲")
	in := e.request(t, id, one(t, e.fixture, "0101"))
	failEvent(e.fixture, 1)
	linkDenied(t, e.fixture, linkPath+"/submit", in, "503 PERSON_LINK_UNAVAILABLE")
	require.Empty(t, e.open(t, e.second))
	e.call(t, linkPath+"/submit", in, 200)
}
