// 列表、菜单和工作台都在合成授权下经原 HTTP 入口复验。
package server_test

import (
	"crypto/rand"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestPERPage0001Steward 设置资格不等同于角色操作资格。
func TestPERPage0001Steward(t *testing.T) {
	l := newFieldLab13(t)
	saved := l.appoint13(t)
	require.NotContains(t, pageRoutes1(entryRoot(t, l.fixture, "3")), "PersonnelFieldSettings")
	require.Equal(t, "RoleManagement", pageRoutes1(entryRoot(t, l.reader, "3"))["PersonnelFieldSettings"])
	l.changeStewards13(t, saved)
	require.NotContains(t, pageRoutes1(entryRoot(t, l.reader, "3")), "PersonnelFieldSettings")
	f := entryUser(t, personnelFixture(t, entryGroup))
	menus := pageRoutes1(entryRoot(t, f, "3"))
	require.Equal(t, "PersonnelRelations", menus["PersonnelRoster"])
	require.NotContains(t, menus, "PersonnelDetail")
}

// TestPERPage0001Proxy 只认本次填写的最后有效确认。
func TestPERPage0001Proxy(t *testing.T) {
	x, v, _ := finalProxySaveFlow0036(t)
	self := x.activateProxy0036(t, v)
	v.selfRead0037(t, self)
	verifyAllItems36(t, v)
	v.readDraft0037(t)
	approvalConfirm(t, v.reader, approvalAction(v.draft, "SUBMIT"))
	require.Equal(t, "HR 代录，本人未确认", pageList1(t, v.reader, "entries", object{})["filledBy"])
	// 本人确认改变进度内容，不另外产生一条记录。
	confirm := v.selfAnswerBody0035(t, selfAnswer0035{Action: "CONFIRM", Request: rand.Text()})
	self.call(t, "my-entry/answer", confirm, 200)
	require.Equal(t, "HR 代录，本人已确认", pageList1(t, v.reader, "entries", object{})["filledBy"])
}

// TestPERPage0001Blocked 卡住仍归审批，只有具备处置权的一方能看到受阻待办。
func TestPERPage0001Blocked(t *testing.T) {
	a, draft, _ := entry0037(t, true)
	agent := a.approvalAgent(t, "recover", "exception_return")
	sent := approvalConfirm(t, a.reader, approvalAction(draft, "SUBMIT"))
	originalUse0015(t, false)
	blocked := approvalConfirm(t, agent, approvalAction(sent, "SUSPEND"))
	row := pageList1(t, a.reader, "entries", object{"tab": "审批中"})
	require.Equal(t, "审批卡住", row["progress"])
	require.NotContains(t, row["actions"], "EXCEPTION_RETURN")
	deny := approvalAction(blocked, "EXCEPTION_RETURN")
	deny["reason"] = "合成退回"
	a.reader.call(t, approvalPath+"preview", deny, 403)
	// 使用处置人本身的资格和任务检查工作台。
	q := object{"tab": "blocked"}
	require.Equal(t, "0", a.reader.call(t, approvalPath+"desk", q, 200)["total"])
	got := agent.call(t, approvalPath+"desk", q, 200)
	require.Equal(t, "1", got["total"])
	item := got["items"].([]any)[0].(object)
	require.NotEmpty(t, item["blockedSince"])
	require.Contains(t, item["actions"], "EXCEPTION_RETURN")
}

// TestPERPage0001Failed 正式入职执行失败仍列在待到岗，不能直接做未入职。
func TestPERPage0001Failed(t *testing.T) {
	_, a := approved0043(t)
	b := a.blocked0043(t)
	row := pageList1(t, a.officer, "entries", object{"tab": "待到岗"})
	require.Equal(t, "没办成", row["progress"])
	require.NotContains(t, row["actions"], "NO_SHOW")
	a.officer.call(t, approvalPath+"preview", cancel0017(b, "NO_SHOW"), 409)
}

// TestPERPage0001MoveBatch 同一人两份异动，门店筛选不重复计数。
func TestPERPage0001MoveBatch(t *testing.T) {
	a := reservationSetup44(t)
	a.advance7(t, 1)
	a.reservationDrafts44(t)
	require.Equal(t, "PersonnelRelations", pageRoutes1(entryRoot(t, a.reader, "3"))["PersonnelMove"])
	checkPairReads1(t, a.reader, "moves", object{"moveType": "晋升"})
}

// checkPairReads1 先查一条再查两条，经过同一套查询与授权。
func checkPairReads1(t *testing.T, f *fixture, kind string, q object) {
	t.Helper()
	var n atomic.Int32
	f.db.Client.Intercept(countNameQueries28(&n))
	path := "enterprise-personnel/" + kind + "/list"
	row := pageList1(t, f, kind, q)
	if kind == "exits" {
		require.NotContains(t, row, "exitReason")
	}
	one := n.Swap(0)
	all := f.call(t, path, object{}, 200)
	require.Equal(t, "2", all["total"])
	require.Positive(t, one)
	require.Equal(t, one, n.Load())
	t.Logf("%s 一条与两条读取次数均为 %d", kind, one)
}

// TestPERPage0001ExitBatch 无离职原因权限时字段整项消失。
func TestPERPage0001ExitBatch(t *testing.T) {
	x := startFormalWith0037(t, formalOptions0037{Extend: formalExitCatalog52})
	one := x.employ0037(t, formalApplicant0037{Name: "合成初号"}.applicant0037(1))
	two := x.employ0037(t, formalApplicant0037{Name: "合成次号"}.applicant0037(2))
	a := x.prepareExit52(t, one)
	a.sent52(t)
	b := &formalExit52{formal0037: x, job: two, last: a.last}
	b.sent52(t)
	require.Equal(t, "PersonnelRelations", pageRoutes1(entryRoot(t, a.reader, "3"))["PersonnelExit"])
	checkPairReads1(t, a.reader, "exits", object{"keyword": "合成初号"})
}
