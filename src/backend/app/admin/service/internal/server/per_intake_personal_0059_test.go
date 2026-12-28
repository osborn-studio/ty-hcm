// 两个不同预发登记的同名员工须分别核实，激活后只能访问本人入职单。
package server_test

import (
	"crypto/rand"
	"fmt"
	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	"testing"
)

// TestPER0059FormalPersonal 实际发单后走发票、激活、本人会话与本人读取。
func TestPER0059FormalPersonal(t *testing.T) {
	x := startFormalWith0037(t, formalOptions0037{Extend: formalIntake57})
	sheet := hireSheet58(publishIntake58(t, x, 2, 0), x)
	q, _ := preview58(t, x, sheet)
	before := counts57(t, x)
	got := x.reader.call(t, intakePath57+"confirm", q, 200)
	require.Len(t, intakeCases58(t, got), 2)
	assertCounts58(t, x, before.users+2, before.access+2)
	personalAccess59(t, x)
}

// personalAccess59 新号只产生独立的填写入口，不能直接访问另一个人的原单。
func personalAccess59(t *testing.T, x *formal0037) {
	t.Helper()
	entries := x.db.Client.HcmPerEntryAccess.Query().AllX(x.ctx)
	require.Len(t, entries, 2)
	a, b := entries[0], entries[1]
	require.NotEqual(t, a.CaseID, b.CaseID)
	require.NotEqual(t, a.UserID, b.UserID)
	require.NotEqual(t, a.RegistrationID, b.RegistrationID)
	// 不复制原管理员会话，两人分别激活和登录。
	selfEntry59(t, x, a, b.CaseID)
	selfEntry59(t, x, b, a.CaseID)
}

// selfEntry59 用正式单次凭据设置初始密码，核对本人待填写状态。
func selfEntry59(t *testing.T, x *formal0037, a *ent.HcmPerEntryAccess, other int64) {
	t.Helper()
	require.True(t, a.Dedicated)
	user := x.db.Client.User.GetX(x.ctx, uint32(a.UserID))
	doc := x.db.Client.HcmPerDocket.Query().Where(hcmperdocket.CaseID(a.CaseID)).OnlyX(x.ctx)
	require.Equal(t, "FILL", doc.Stage)
	no, ticket := issue24(t, x.fixture, user.ID, rand.Text())
	password := encoded24(t, x.fixture, "Ax9!"+rand.Text()[:10])
	x.fixture.call(t, activationConsumePath, object{"issueNo": no, "token": ticket, "password": password, "requestId": rand.Text()}, 200)
	// 业务会话不携管理员权限，其他人的编号不可探知。
	self := perLoginHTTP(t, x.fixture, object{"username": *user.Username, "password": password, "grant_type": "password"})
	self.call(t, "routes", nil, 401)
	self.call(t, selfRead0037Path, object{"caseId": fmt.Sprint(other)}, 404)
	read := self.call(t, selfRead0037Path, object{"caseId": fmt.Sprint(a.CaseID)}, 200)
	require.Equal(t, "FILL", read["stage"])
}

// TestPER0059SameNameReorder 两个同名同安排的空账号登记，经逐人核实后换序跨批只回原单。
func TestPER0059SameNameReorder(t *testing.T) {
	x := startFormalWith0037(t, formalOptions0037{Extend: formalIntake57})
	sheet := hireSheet58(publishIntake58(t, x, 2, 0), x)
	rows := sheet[0].Rows
	rows[2][1] = rows[1][1]
	require.NotEqual(t, rows[1][0], rows[2][0])
	before := counts57(t, x)
	q, p := preview58(t, x, sheet)
	for _, line := range p["lines"].([]any) {
		require.Equal(t, "VERIFY", line.(object)["state"])
	}
	require.Equal(t, before, counts57(t, x))
	// 先只核一人，另一人仍须核实；两人核清才可整批办理。
	first := confirmNames59(t, x, q, []string{rows[1][0], rows[2][0]})
	q2, _ := preview58(t, x, swapRows58(sheet))
	again := x.reader.call(t, intakePath57+"confirm", q2, 200)
	require.Equal(t, intakeCases58(t, first), intakeCases58(t, again))
	assertCounts58(t, x, before.users+2, before.access+2)
	personalAccess59(t, x)
}

// confirmNames59 核实由经办按原登记单独标注，不能用另一个人的登记号抵用。
func confirmNames59(t *testing.T, x *formal0037, q object, regs []string) object {
	t.Helper()
	rejectNames59(t, x, q, regs)
	// 本批已发登记才可进入经办核实。
	q["verifiedNewRegistrations"] = regs[:1]
	partial := x.reader.call(t, intakePath57+"preview", q, 200)
	lines := partial["lines"].([]any)
	require.Len(t, lines, 2)
	require.Equal(t, "ELIGIBLE", lines[0].(object)["state"])
	require.Equal(t, "VERIFY", lines[1].(object)["state"])
	// 二次预检须使用同一份原件，受理前还要校验返回的快照。
	q["verifiedNewRegistrations"] = regs
	p := x.reader.call(t, intakePath57+"preview", q, 200)
	q["snapshot"] = p["snapshot"]
	first := x.reader.call(t, intakePath57+"confirm", q, 200)
	cases := intakeCases58(t, first)
	require.Len(t, cases, 2)
	for _, id := range cases {
		require.NotEmpty(t, id)
	}
	return first
}

// rejectNames59 重复或其他批次的核实号都不得替代当前登记。
func rejectNames59(t *testing.T, x *formal0037, q object, regs []string) {
	t.Helper()
	q["verifiedNewRegistrations"] = []string{regs[0], regs[0]}
	x.reader.call(t, intakePath57+"preview", q, 400)
	q["verifiedNewRegistrations"] = []string{rand.Text()}
	x.reader.call(t, intakePath57+"preview", q, 400)
}

// TestPER0059SplitNames 不同批次各一人，第二个号不能借拆表绕过同名同安排核实。
func TestPER0059SplitNames(t *testing.T) {
	x := startFormalWith0037(t, formalOptions0037{Extend: formalIntake57})
	one := hireSheet58(publishIntake58(t, x, 2, 0), x)
	two := swapRows58(one)
	one[0].Rows = one[0].Rows[:2]
	two[0].Rows = two[0].Rows[:2]
	copy(two[0].Rows[1][1:], one[0].Rows[1][1:])
	require.NotEqual(t, one[0].Rows[1][0], two[0].Rows[1][0])
	q, _ := preview58(t, x, one)
	x.reader.call(t, intakePath57+"confirm", q, 200)
	// 第二个号须另行核实，不能按第一人的登记自动认领。
	before := counts57(t, x)
	next, p := preview58(t, x, two)
	require.Equal(t, "VERIFY", p["lines"].([]any)[0].(object)["state"])
	require.Equal(t, before, counts57(t, x))
	next["verifiedNewRegistrations"] = []string{two[0].Rows[1][0]}
	next["snapshot"] = x.reader.call(t, intakePath57+"preview", next, 200)["snapshot"]
	x.reader.call(t, intakePath57+"confirm", next, 200)
	assertCounts58(t, x, before.users+1, before.access+1)
}
