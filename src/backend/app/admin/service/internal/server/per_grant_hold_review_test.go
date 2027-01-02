// 待核授权的核准资格、内容变化、并发、升级和离职边界。
package server_test

import (
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/allocation"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpergrantbasis"
	"go-wind-admin/app/admin/service/internal/grantbasis"
	"go-wind-admin/app/admin/service/internal/reconcile"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/pkg/entgo/viewer"
)

// refuse 核准被拒绝时授权原表、投影和依据都没有变化。
func (c *holdCase) refuse(t *testing.T, a roles.Actor, in allocation.HoldDecision, want error) {
	t.Helper()
	before := c.grantRows(t)
	_, err := c.store().ApproveGrantHold(t.Context(), a, in)
	require.ErrorIs(t, err, want)
	require.Equal(t, before, c.grantRows(t))
}

// TestPERGrantHoldSelf 发起人和受让人本人都不能核准，没有依据的核准也不受理。
func TestPERGrantHoldSelf(t *testing.T) {
	c := newHoldCase(t)
	id := c.holdRole(t, c.request(t, "a"))
	c.refuse(t, c.first(t), c.decision(id), roles.ErrForbidden)
	empty := c.decision(id)
	empty.Evidence = grantbasis.Evidence{}
	c.refuse(t, c.approver(t), empty, roles.ErrInvalid)
	// 第二位管理员自己就是受让人时也不能核准。
	c.user = c.approver(t).UserID
	id = c.holdDirect(t, directRequest(t, c.fixture, c.user, "GRANT"))
	c.refuse(t, c.approver(t), c.decision(id), roles.ErrForbidden)
}

// TestPERGrantHoldTwin 目录核准两个管理员账号属于同一自然人时，另一个账号不能代为核准。
func TestPERGrantHoldTwin(t *testing.T) {
	c := newHoldCase(t)
	c.source = c.storeCatalog(t)
	c.source["managers"] = []object{{"userId": c.first(t).UserID, "personKey": "m1"}, {"userId": c.approver(t).UserID, "personKey": "m1"}}
	c.publish(t)
	id := c.holdRole(t, c.request(t, "a"))
	c.refuse(t, c.approver(t), c.decision(id), roles.ErrForbidden)
}

// TestPERGrantHoldChanged 核准前原授权撤回、人员换绑、目录换版、发起人身份变化或申请已放弃，都不能再核准。
func TestPERGrantHoldChanged(t *testing.T) {
	for name, change := range map[string]func(*testing.T, *holdCase, int64){
		"原授权撤回": func(t *testing.T, c *holdCase, _ int64) { c.save(t, c.user) },
		"人员换绑":  func(t *testing.T, c *holdCase, _ int64) { c.rebind(t) },
		"目录换版": func(t *testing.T, c *holdCase, _ int64) {
			c.source["version"] = "v2"
			c.publish(t)
		},
		"发起人换代": func(t *testing.T, c *holdCase, _ int64) {
			c.db.Client.HcmAccountEpoch.UpdateOneID(int64(c.first(t).UserID)).AddVersion(1).ExecX(viewer.NewSystemViewerContext(t.Context()))
		},
		"申请已放弃": func(t *testing.T, c *holdCase, id int64) {
			require.NoError(t, c.store().DropGrantHold(t.Context(), c.approver(t), id))
		},
	} {
		t.Run(name, func(t *testing.T) { holdChanged(t, change) })
	}
}

// holdChanged 先有一份已核准的一店范围，再申请扩大到二店，变化后核准必须失败。
func holdChanged(t *testing.T, change func(*testing.T, *holdCase, int64)) {
	t.Helper()
	c := newHoldCase(t)
	c.source = c.storeCatalog(t)
	c.source["managers"] = append(c.source["managers"].([]object), object{"userId": c.approver(t).UserID, "personKey": "m1"})
	id := c.holdRole(t, c.request(t, "a"))
	_, err := c.store().ApproveGrantHold(t.Context(), c.approver(t), c.decision(id))
	require.NoError(t, err)
	id = c.holdRole(t, c.request(t, "b"))
	// 待核期间原范围照旧有效，二店没有提前开放。
	storeMember{c.user, c.worker(t)}.expect(t, c.roleID, "view/a")
	actor := c.approver(t)
	change(t, c, id)
	before := c.grantRows(t)
	_, err = c.store().ApproveGrantHold(t.Context(), actor, c.decision(id))
	require.Error(t, err)
	require.Equal(t, before, c.grantRows(t))
}

// rebind 同一账号解除后重新关联，原申请仍指向旧的关联。
func (c *holdCase) rebind(t *testing.T) {
	t.Helper()
	editorAction(t, c.fixture, float64(c.user), "UNBIND")
	linkPerson(t, c.fixture, c.user, "m2")
}

// TestPERGrantHoldTerms 目录版本号没变但事项条件变了，个人授权也不能按旧申请核准。
func TestPERGrantHoldTerms(t *testing.T) {
	c := newHoldCase(t)
	id := c.holdDirect(t, directRequest(t, c.fixture, c.user, "GRANT"))
	a := c.approver(t)
	c.source = c.storeCatalog(t)
	c.source["managers"] = append(c.source["managers"].([]object), object{"userId": a.UserID, "personKey": "m1"})
	c.source["items"].([]object)[0]["profile"] = object{"fields": object{"note": []string{"read"}}, "states": []string{"OPEN"}}
	c.publish(t)
	c.refuse(t, a, c.decision(id), roles.ErrConflict)
}

// TestPERGrantHoldOnce 同时核准和重复核准只生效一次并返回同一授权，核准后不能再放弃。
func TestPERGrantHoldOnce(t *testing.T) {
	c := newHoldCase(t)
	id := c.holdDirect(t, directRequest(t, c.fixture, c.user, "GRANT"))
	a, s, in := c.approver(t), c.store(), c.decision(id)
	one, two := approveTwice(t, s, a, in)
	// 第三次重试仍返回同一授权。
	again, err := s.ApproveGrantHold(t.Context(), a, in)
	require.NoError(t, err)
	require.Equal(t, []int64{one, one}, []int64{two, again})
	require.Equal(t, 1, c.db.Client.HcmDirectGrant.Query().CountX(viewer.NewSystemViewerContext(t.Context())))
	require.ErrorIs(t, s.DropGrantHold(t.Context(), a, id), roles.ErrConflict)
	// 换一份依据不能改写已经完成的核准。
	in.Evidence.Proof = "review-6"
	c.refuse(t, a, in, roles.ErrConflict)
}

// approveTwice 两个核准同时提交，两边都必须成功，返回各自得到的授权编号。
func approveTwice(t *testing.T, s *allocation.Store, a roles.Actor, in allocation.HoldDecision) (int64, int64) {
	t.Helper()
	type result struct {
		row int64
		err error
	}
	ch := make(chan result, 2)
	for range 2 {
		go func() {
			row, err := s.ApproveGrantHold(t.Context(), a, in)
			ch <- result{row, err}
		}()
	}
	one, two := <-ch, <-ch
	require.NoError(t, one.err)
	require.NoError(t, two.err)
	return one.row, two.row
}

// TestPERGrantHoldLone 只有一位管理员时申请一直待核，提示写明原因，清单标出暂时无人可以核准。
func TestPERGrantHoldLone(t *testing.T) {
	f := approvedProfile(t)
	c := &holdCase{}
	c.fixture = f
	id, _ := bindEditor(t, f)
	c.user = uint32(id.(float64))
	guardDocket14(t, f)
	q := directRequest(t, f, c.user, "GRANT")
	f.call(t, accessRoot+"preview", q, 200)
	require.Contains(t, f.call(t, accessRoot+"apply", q, 409)["message"], "只有一位系统管理员时会一直待核")
	c.refuse(t, c.first(t), c.decision(c.latest(t)), roles.ErrForbidden)
	rows, err := c.store().GrantHolds(t.Context(), c.first(t))
	require.NoError(t, err)
	require.Len(t, rows, 1)
	require.Equal(t, []any{true, c.user, c.first(t).UserID}, []any{rows[0].Lone, rows[0].Detail.User, rows[0].Initiator})
}

// TestPERGrantHoldList 清单只列本账套未处理的申请，放弃后消失，不产生授权。
func TestPERGrantHoldList(t *testing.T) {
	c := newHoldCase(t)
	one := c.holdRole(t, c.request(t, "a"))
	two := c.holdDirect(t, directRequest(t, c.fixture, c.user, "GRANT"))
	s, a := c.store(), c.approver(t)
	rows, err := s.GrantHolds(t.Context(), a)
	require.NoError(t, err)
	require.Len(t, rows, 2)
	require.Equal(t, []any{one, two, false}, []any{rows[0].ID, rows[1].ID, rows[0].Lone})
	// 清单带有完整业务日期，便于核准人核对。
	require.NotEmpty(t, rows[0].Detail.Scope.Choices[0].DateFrom)
	before := c.grantRows(t)
	require.NoError(t, s.DropGrantHold(t.Context(), a, one))
	require.NoError(t, s.DropGrantHold(t.Context(), a, one))
	require.Equal(t, before, c.grantRows(t))
	rows, err = s.GrantHolds(t.Context(), a)
	require.NoError(t, err)
	require.Len(t, rows, 1)
	require.Equal(t, two, rows[0].ID)
}

// TestPERGrantHoldDeny 明确拒绝不需要核准，提交后立即收回对应的使用权。
func TestPERGrantHoldDeny(t *testing.T) {
	c := newHoldCase(t)
	id := c.holdDirect(t, directRequest(t, c.fixture, c.user, "GRANT"))
	_, err := c.store().ApproveGrantHold(t.Context(), c.approver(t), c.decision(id))
	require.NoError(t, err)
	own := c.worker(t)
	profileCount(t, own, 1)
	// 立即生效的办理不能写成待核。
	require.Equal(t, false, c.call(t, accessRoot+"preview", directRequest(t, c.fixture, c.user, "DENY"), 200)["pending"])
	directCommit(t, c.fixture, directRequest(t, c.fixture, c.user, "DENY"))
	require.Len(t, c.holds(t), 1)
	own.call(t, accessRoot+"use", object{"caseId": "view1"}, 403)
	directSim(t, c.fixture, object{"userId": c.user, "caseId": "view1"}, false)
}

// TestPERGrantHoldApproved 已有核准件的角色范围和个人授权在清点后仍直接生效，不进入待核。
func TestPERGrantHoldApproved(t *testing.T) {
	c := newHoldCase(t)
	in := c.request(t, "a")
	grantDocument(t, scopeApproval(t, c.fixture, in))
	c.call(t, allocationChange, c.review(t, in), 200)
	storeMember{c.user, c.worker(t)}.expect(t, c.roleID, "view/a")
	// 角色办理推进了企业版本，个人授权按新版本重新取得核准件。
	q := directRequest(t, c.fixture, c.user, "GRANT")
	grantDocument(t, directApproval(t, c.fixture, q))
	directCommit(t, c.fixture, q)
	require.Empty(t, c.holds(t))
	// 两类授权都按核准件取得独立依据。
	n := c.db.Client.HcmPerGrantBasis.Query().Where(hcmpergrantbasis.ProofRef("approval-37")).CountX(viewer.NewSystemViewerContext(t.Context()))
	require.Equal(t, 2, n)
}

// TestPERGrantHoldOpen 没有清点的企业缺核准件时仍直接生效，不产生待核申请。
func TestPERGrantHoldOpen(t *testing.T) {
	f := templateFixture(t)
	c := &holdCase{}
	c.fixture = f
	id, _ := bindEditor(t, f)
	c.user = uint32(id.(float64))
	directCommit(t, f, directRequest(t, f, id, "GRANT"))
	require.Empty(t, c.holds(t))
}

// TestPERGrantHoldEditor 用户编辑缺核准件时整笔拒绝，不留下申请或授权，原因与内容过期分开。
func TestPERGrantHoldEditor(t *testing.T) {
	c := newHoldCase(t)
	before := c.grantRows(t)
	in := editExisting(t, c.fixture, float64(c.user))
	in["allocations"] = []object{editorAllocation(c.roleID, "a")}
	for _, step := range []string{"/preview", "/apply"} {
		out := c.call(t, editorPath+step, in, 409)
		require.Equal(t, "GRANT_UNAPPROVED", out["reason"], step)
	}
	require.Empty(t, c.holds(t))
	require.Equal(t, before, c.grantRows(t))
}

// TestPERGrantHoldUpgrade 有待核申请时升级建库照常完成，申请保留并且之后仍可核准。
func TestPERGrantHoldUpgrade(t *testing.T) {
	c := newHoldCase(t)
	id := c.holdRole(t, c.request(t, "a"))
	before := c.grantRows(t)
	guardDocket14(t, c.fixture)
	require.Equal(t, before, c.grantRows(t))
	require.Len(t, c.holds(t), 1)
	// 切换核对把未处理的申请列为未决，核准或放弃后不再阻止切换。
	require.False(t, c.ready(t))
	_, err := c.store().ApproveGrantHold(t.Context(), c.approver(t), c.decision(id))
	require.NoError(t, err)
	require.True(t, c.ready(t))
	id = c.holdDirect(t, directRequest(t, c.fixture, c.user, "GRANT"))
	require.False(t, c.ready(t))
	require.NoError(t, c.store().DropGrantHold(t.Context(), c.approver(t), id))
	require.True(t, c.ready(t))
}

// ready 沿用切换核对的正式结论，只有没有未决受理时才为真。
func (c *holdCase) ready(t *testing.T) bool {
	t.Helper()
	state, err := reconcile.Capture(viewer.NewSystemViewerContext(t.Context()), c.db.Client)
	require.NoError(t, err)
	return reconcile.Compare(state, state).CanSwitch()
}

// TestPERGrantHoldLeaver 员工账号停用后待核申请不能核准，也不妨碍停用，仍可以放弃。
func TestPERGrantHoldLeaver(t *testing.T) {
	c := newHoldCase(t)
	id := c.holdRole(t, c.request(t, "a"))
	editorAction(t, c.fixture, float64(c.user), "DISABLE")
	_, err := c.store().ApproveGrantHold(t.Context(), c.approver(t), c.decision(id))
	require.Error(t, err)
	require.NoError(t, c.store().DropGrantHold(t.Context(), c.approver(t), id))
}

// TestPERGrantHoldDelay 预约时刻在核准前已经到达时从核准时生效，截止时刻不顺延。
func TestPERGrantHoldDelay(t *testing.T) {
	c := newHoldCase(t)
	in := c.request(t, "a")
	in["from"] = time.Now().UTC().Add(2 * time.Second).Format(time.RFC3339)
	id := c.holdRole(t, in)
	time.Sleep(3 * time.Second)
	row, err := c.store().ApproveGrantHold(t.Context(), c.approver(t), c.decision(id))
	require.NoError(t, err)
	got := c.db.Client.HcmAssignment.GetX(viewer.NewSystemViewerContext(t.Context()), row)
	require.Equal(t, in["until"], got.ValidUntil.UTC().Format(time.RFC3339))
	require.Greater(t, got.ValidFrom.UTC().Format(time.RFC3339), fmt.Sprint(in["from"]))
}
