// 首次业务授权生效时解除账号的入职专用。提交待核、拒绝、放弃和失败都不解除。
package server_test

import (
	"encoding/json"
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"
	"go-wind-admin/pkg/entgo/viewer"
)

// TestPEREntryConvertRole 提交角色范围时仍是入职专用，第二位管理员核准后重新登录即可进入，且只看到一店。
func TestPEREntryConvertRole(t *testing.T) {
	c := newConvertCase(t)
	old := c.worker(t)
	closedEntry(t, old)
	id := c.holdRole(t, c.request(t, "a"))
	c.unchanged(t)
	c.second.call(t, holdRoot+"/approve", c.approval(id), 200)
	own := c.opened(t, old)
	storeMember{c.user, own}.expect(t, c.roleID, "view/a")
	require.Len(t, own.call(t, "books", nil, 200)["items"], 1)
	// 我的入职仍能看到原单，我的资料按普通登录的原规则打开。
	require.Equal(t, "1", own.call(t, entryListPath, object{"page": 1, "pageSize": 20}, 200)["total"])
	require.Equal(t, true, own.call(t, myProfilePath, nil, 200)["linked"])
}

// TestPEREntryConvertDirect 个人授权同样只在核准后解除，没有授权的事项仍然拒绝。
func TestPEREntryConvertDirect(t *testing.T) {
	c := newConvertCase(t)
	old := c.worker(t)
	id := c.holdDirect(t, directRequest(t, c.fixture, c.user, "GRANT"))
	c.unchanged(t)
	c.second.call(t, holdRoot+"/approve", c.approval(id), 200)
	own := c.opened(t, old)
	profileCount(t, own, 1)
	sees(t, own, "view/a")
	// 管理端页面没有授权，照旧拒绝。
	own.call(t, editorPath, nil, 403)
}

// sees 本人能看到的全部事项和门店，个人授权和角色范围各算一项。
func sees(t *testing.T, own *fixture, want ...string) {
	t.Helper()
	got := make([]string, 0, len(want))
	for _, v := range own.call(t, allocationMine, nil, 200)["items"].([]any) {
		got = append(got, fmt.Sprint(v.(object)["itemId"], "/", v.(object)["objectId"]))
	}
	// 多出任何一项都算权限增加。
	require.ElementsMatch(t, want, got)
}

// immediate 两种授权走不同的接口，都已有核准件，不经待核直接生效。
var immediate = map[string]func(*testing.T, *convertCase){
	"角色范围": func(t *testing.T, c *convertCase) {
		in := c.request(t, "a")
		grantDocument(t, scopeApproval(t, c.fixture, in))
		c.call(t, allocationChange, c.review(t, in), 200)
	},
	// 个人授权由用户权限页办理。
	"个人授权": func(t *testing.T, c *convertCase) {
		q := directRequest(t, c.fixture, c.user, "GRANT")
		grantDocument(t, directApproval(t, c.fixture, q))
		directCommit(t, c.fixture, q)
	},
}

// TestPEREntryConvertImmediate 已有核准件的角色范围和个人授权都在当场解除。
func TestPEREntryConvertImmediate(t *testing.T) {
	for name, grant := range immediate {
		t.Run(name, func(t *testing.T) {
			c := newConvertCase(t)
			old := c.worker(t)
			grant(t, c)
			// 没有产生待核申请，说明是当场生效。
			require.Empty(t, c.holds(t))
			require.Len(t, c.opened(t, old).call(t, "books", nil, 200)["items"], 1)
		})
	}
}

// TestPEREntryConvertEditor 用户编辑页一次分配两个角色只解除一次，没有业务范围的角色不解除。
func TestPEREntryConvertEditor(t *testing.T) {
	f := templateFixture(t)
	first, second := enterpriseMemberRole(t, f), secondEditorRole(t, f)
	h := &holdCase{}
	h.fixture = f
	id, login := bindEditor(t, f)
	h.user, h.login, h.roleID = uint32(id.(float64)), login, first
	c := convertOn(t, h, entryOrder{subject: "m1", company: "co1", stage: "APPLIED"})
	c.hire(t, holdWork{person: "m1", company: "co1", from: -1})
	old := c.worker(t)
	// 只给角色、不选门店时没有业务授权。
	empty := editorAllocation(first, "a")
	empty["choices"] = []object{}
	c.editor(t, empty)
	c.unchanged(t)
	c.editor(t, editorAllocation(first, "a"), editorAllocation(second, "b"))
	own := c.opened(t, old)
	require.Equal(t, "2", own.call(t, allocationMine, nil, 200)["total"])
}

// editor 在用户编辑页完成一次预览和确认。
func (c *convertCase) editor(t *testing.T, rows ...object) {
	t.Helper()
	in := editExisting(t, c.fixture, float64(c.user))
	in["allocations"] = rows
	c.call(t, editorPath+"/preview", in, 200)
	// 预览不落库，此时仍不能解除。
	require.True(t, c.dedicated(t))
	c.call(t, editorPath+"/apply", in, 200)
}

// TestPEREntryConvertEvent 业务记录写明由谁核准、依据哪次授权、解除了哪些入口，不带个人资料。
func TestPEREntryConvertEvent(t *testing.T) {
	c := newConvertCase(t)
	id := c.holdRole(t, c.request(t, "a"))
	got := c.second.call(t, holdRoot+"/approve", c.approval(id), 200)
	rows := c.converted(t)
	require.Len(t, rows, 1)
	a := c.approver(t)
	cmd := c.db.Client.HcmCommand.GetX(viewer.NewSystemViewerContext(t.Context()), *rows[0].CommandID)
	// 操作人是核准的第二位管理员，受理号指向这次核准。
	require.Equal(t, fmt.Sprintf("%d/%d/%d", a.UserID, a.MembershipID, a.Epoch), rows[0].ActorKey)
	require.Equal(t, []string{"GRANT_HOLD_APPROVE", fmt.Sprint("grant:", got["grantId"]), cmd.TraceID},
		[]string{cmd.ActionCode, cmd.ResultRef, rows[0].TraceID})
	require.Equal(t, []string{fmt.Sprint("entry-account:", c.user), "COMPLETED"}, []string{rows[0].ObjectKey, rows[0].Outcome})
	require.False(t, rows[0].CreatedAt.IsZero())
	var detail object
	require.NoError(t, json.Unmarshal(rows[0].Details, &detail))
	require.Equal(t, object{"grantKind": "ASSIGNMENT", "grantRow": got["grantId"], "entries": []any{fmt.Sprint(c.access.ID)}}, detail)
}

// TestPEREntryConvertOnce 同一申请两人同时核准、以及随后再给一次授权，都只有一条解除记录。
func TestPEREntryConvertOnce(t *testing.T) {
	c := newConvertCase(t)
	id := c.holdDirect(t, directRequest(t, c.fixture, c.user, "GRANT"))
	one, two := approveTwice(t, c.store(), c.approver(t), c.decision(id))
	require.Equal(t, one, two)
	require.Len(t, c.converted(t), 1)
	version := c.entryVersion(t)
	require.Equal(t, c.access.Version+1, version)
	// 第二次授权生效时已是普通账号，入口不再变化，原登录也不受影响。
	own := c.worker(t)
	c.second.call(t, holdRoot+"/approve", c.approval(c.holdRole(t, c.request(t, "a"))), 200)
	require.Len(t, c.converted(t), 1)
	require.Equal(t, version, c.entryVersion(t))
	sees(t, own, "view/a", "view/a")
}

// entryVersion 读取入口的并发版本，用来确认没有被重复改写。
func (c *convertCase) entryVersion(t *testing.T) int64 {
	t.Helper()
	return c.db.Client.HcmPerEntryAccess.GetX(viewer.NewSystemViewerContext(t.Context()), c.access.ID).Version
}

// TestPEREntryConvertRace 两份不同的申请同时核准，授权各自生效，解除只发生一次。
func TestPEREntryConvertRace(t *testing.T) {
	c := newConvertCase(t)
	role, direct := c.holdRole(t, c.request(t, "a")), c.holdDirect(t, directRequest(t, c.fixture, c.user, "GRANT"))
	codes, _ := race(
		func() (int, object) { return activationRaw24(c.second, holdRoot+"/approve", c.approval(role)) },
		func() (int, object) { return activationRaw24(c.second, holdRoot+"/approve", c.approval(direct)) },
	)
	require.Equal(t, []int{200, 200}, codes)
	require.Len(t, c.converted(t), 1)
	require.Equal(t, c.access.Version+1, c.entryVersion(t))
	own := c.worker(t)
	profileCount(t, own, 1)
	sees(t, own, "view/a", "view/a")
}
