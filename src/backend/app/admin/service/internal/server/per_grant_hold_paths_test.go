// 逐条读取路径核对待核授权。待核时与没有授权完全一样，核准后同一批读取必须能看出变化。
package server_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/accountdirectory"
	"go-wind-admin/app/admin/service/internal/adminscope"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmassignment"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmdelegation"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmdirectgrant"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmmemberscope"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpergrantbasis"
	"go-wind-admin/app/admin/service/internal/data/ent/membershiprole"
	"go-wind-admin/app/admin/service/internal/grantbasis"
	"go-wind-admin/app/admin/service/internal/reconcile"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/app/admin/service/internal/scopeproof"
	"go-wind-admin/pkg/entgo/viewer"
)

// readings 以读取路径名称保存一次完整结果。
type readings map[string]string

// volatile 每次办理都会推进或每次读取都会变化的字段，与授权内容无关。
var volatile = map[string]bool{"guardVersion": true, "guard": true, "revision": true, "evaluatedAt": true, "metadata": true}

// scrub 去掉易变字段，其余内容逐字比较。
func scrub(v any) any {
	switch x := v.(type) {
	case object:
		for k := range x {
			if volatile[k] {
				delete(x, k)
				continue
			}
			x[k] = scrub(x[k])
		}
	case []any:
		for i := range x {
			x[i] = scrub(x[i])
		}
	}
	return v
}

// flat 统一转成文本，序列化失败时测试立即停止。
func flat(t *testing.T, v any) string {
	t.Helper()
	raw, err := json.Marshal(v)
	require.NoError(t, err)
	return string(raw)
}

// probe 同时保存状态码和响应内容，没有权限也是需要比较的结果。
func probe(t *testing.T, f *fixture, path string) string {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, "/admin/v1/"+path, nil)
	req.Header.Set("Authorization", "Bearer "+f.token)
	out := httptest.NewRecorder()
	f.http.ServeHTTP(out, req)
	var body any
	require.NoError(t, json.Unmarshal(out.Body.Bytes(), &body))
	return fmt.Sprint(out.Code, " ", flat(t, scrub(body)))
}

// readings 依次读取登录、菜单、名册、审批、受委托、管理员资格和管理页面，再加上授权原表。
func (c *holdCase) readings(t *testing.T) readings {
	t.Helper()
	out, own := readings{}, c.worker(t)
	for _, path := range []string{"books", "me", "routes", "perm-codes", allocationMine, accessRoot + "mine", "enterprise-workflow/desk", "enterprise-org/visible-tree"} {
		out["本人 "+path] = probe(t, own, path)
	}
	// 管理端按角色和人员两个方向读取。
	for _, path := range []string{c.path(c.user), c.path(0), "users?page=1&pageSize=50", "roles?page=1&pageSize=50", "hcm/roles",
		"hcm/accounts", fmt.Sprint("hcm/accounts/", c.user), fmt.Sprint(accessRoot, "panel?userId=", c.user), fmt.Sprint(editorPath, "?userId=", c.user),
		fmt.Sprint(templates, "?roleId=", c.roleID), fmt.Sprint(mgmt, "?userId=", c.user), "enterprise-workflow/rules"} {
		out["管理 "+path] = probe(t, c.fixture, path)
	}
	c.direct(t, out)
	c.tables(t, out)
	return out
}

// direct 审批候选人、委托资格、管理员资格和升级核对没有单独页面，直接调用其读取入口。
func (c *holdCase) direct(t *testing.T, out readings) {
	t.Helper()
	ctx, db := viewer.NewSystemViewerContext(t.Context()), c.db.Client
	a, now := sourceActor(t, c.fixture, c.user), time.Now().UTC()
	key := scopeproof.Key{TenantID: a.TenantID, BookID: a.BookID, UserID: a.UserID, MembershipID: a.MembershipID, Epoch: a.Epoch, At: now}
	rows, err := scopeproof.Current(ctx, db, key)
	require.NoError(t, err)
	out["个人范围"] = flat(t, rows)
	// 审批候选人、接手人和受委托资格都从团队读取取得角色与权限来源。
	team, err := scopeproof.TeamAt(ctx, db, key)
	require.NoError(t, err)
	out["团队与审批候选"] = flat(t, team.Members)
	c.managers(t, out, a, now)
	people, total, err := accountdirectory.List(ctx, db, accountdirectory.Scope{TenantID: a.TenantID, BookID: a.BookID, At: now}, accountdirectory.Filter{Page: 1, PageSize: 50})
	require.NoError(t, err)
	out["账号名册"] = fmt.Sprint(total, flat(t, people))
	delegates, err := grantbasis.Delegates(ctx, db.HcmDelegation.Query(), now)
	require.NoError(t, err)
	out["受委托"] = flat(t, delegates)
}

// managers 「还有没有人能管理」和管理员资格都不能把待核授权算进去。
func (c *holdCase) managers(t *testing.T, out readings, a roles.Actor, now time.Time) {
	t.Helper()
	ctx, db := viewer.NewSystemViewerContext(t.Context()), c.db.Client
	windows, err := adminscope.Timeline(ctx, db, a.TenantID, now)
	require.NoError(t, err)
	require.NotEmpty(t, windows)
	for i := range windows {
		if !windows[i].Start.After(now) {
			windows[i].Start = time.Time{}
		}
	}
	out["还有谁能管理"] = flat(t, windows)
	// 受让人持有待核的任意角色时都不能成为管理员。
	books, err := adminscope.Active(ctx, db, adminscope.Subject{TenantID: a.TenantID, UserID: a.UserID, MembershipID: a.MembershipID, RoleID: c.roleID}, now)
	out["管理员资格"] = fmt.Sprint(flat(t, books), err)
}

// tables 授权原表、角色投影和来源依据逐行比较。其余读取都只依赖这些表，内容不变则结果不变。
func (c *holdCase) tables(t *testing.T, out readings) {
	t.Helper()
	ctx, db := viewer.NewSystemViewerContext(t.Context()), c.db.Client
	state, err := reconcile.Capture(ctx, db)
	require.NoError(t, err)
	out["升级核对"] = fmt.Sprint(reconcile.Compare(state, state).Conflicts)
	out["表 角色分配"] = flat(t, db.HcmAssignment.Query().Order(ent.Asc(hcmassignment.FieldID)).AllX(ctx))
	out["表 成员范围"] = flat(t, db.HcmMemberScope.Query().Order(ent.Asc(hcmmemberscope.FieldID)).AllX(ctx))
	out["表 个人授权"] = flat(t, db.HcmDirectGrant.Query().Order(ent.Asc(hcmdirectgrant.FieldID)).AllX(ctx))
	out["表 委托"] = flat(t, db.HcmDelegation.Query().Order(ent.Asc(hcmdelegation.FieldID)).AllX(ctx))
	out["表 角色投影"] = flat(t, db.MembershipRole.Query().Order(ent.Asc(membershiprole.FieldID)).AllX(ctx))
	out["表 来源依据"] = flat(t, db.HcmPerGrantBasis.Query().Order(ent.Asc(hcmpergrantbasis.FieldID)).AllX(ctx))
}

// same 逐条路径比较，失败时直接指出是哪一条读取受到影响。
func (r readings) same(t *testing.T, next readings) {
	t.Helper()
	require.Len(t, next, len(r))
	for name, want := range r {
		require.Equal(t, want, next[name], "待核授权影响了读取路径 %s", name)
	}
}

// changed 核准后这些路径必须不同，证明待核时的比较确实能发现授权。
func (r readings) changed(t *testing.T, next readings, names ...string) {
	t.Helper()
	for _, name := range names {
		require.NotEmpty(t, r[name], name)
		require.NotEqual(t, r[name], next[name], "核准后读取路径没有变化 %s", name)
	}
}

// TestPERGrantHoldRoleReads 角色范围待核时逐条读取不变，第二位管理员核准后立即按申请生效。
func TestPERGrantHoldRoleReads(t *testing.T) {
	c := newHoldCase(t)
	before := c.readings(t)
	in := c.request(t, "a")
	id := c.holdRole(t, in)
	before.same(t, c.readings(t))
	row, err := c.store().ApproveGrantHold(t.Context(), c.approver(t), c.decision(id))
	require.NoError(t, err)
	after := c.readings(t)
	before.changed(t, after, "本人 me", "本人 "+allocationMine, "管理 "+c.path(c.user), "管理 "+fmt.Sprint("hcm/accounts/", c.user),
		"个人范围", "团队与审批候选", "账号名册", "表 角色分配", "表 成员范围", "表 角色投影", "表 来源依据")
	c.expectRole(t, row, in)
}

// expectRole 生效的范围、期限、经办人与申请完全相同，来源为独立核准。
func (c *holdCase) expectRole(t *testing.T, row int64, in object) {
	t.Helper()
	ctx, db := viewer.NewSystemViewerContext(t.Context()), c.db.Client
	got := db.HcmAssignment.GetX(ctx, row)
	require.Equal(t, in["until"], got.ValidUntil.UTC().Format(time.RFC3339))
	require.Equal(t, int64(c.first(t).UserID), got.AssignedBy)
	storeMember{c.user, c.worker(t)}.expect(t, c.roleID, "view/a")
	scope := db.HcmMemberScope.Query().Where(hcmmemberscope.AssignmentID(row)).OnlyX(ctx)
	require.Equal(t, "S1", scope.ScopeKey)
	basis := db.HcmPerGrantBasis.Query().Where(hcmpergrantbasis.GrantRowID(row), hcmpergrantbasis.SourceKey(grantbasis.Assignment)).OnlyX(ctx)
	require.Equal(t, "INDEPENDENT", basis.State)
}

// TestPERGrantHoldDirectReads 个人授权待核时逐条读取不变，试用和模拟也被拒绝，核准后立即生效。
func TestPERGrantHoldDirectReads(t *testing.T) {
	c := newHoldCase(t)
	before := c.readings(t)
	q := directRequest(t, c.fixture, c.user, "GRANT")
	id := c.holdDirect(t, q)
	before.same(t, c.readings(t))
	// 实际使用和管理端模拟都按没有授权处理。
	c.worker(t).call(t, accessRoot+"use", object{"caseId": "view1"}, 403)
	directSim(t, c.fixture, object{"userId": c.user, "caseId": "view1"}, false)
	row, err := c.store().ApproveGrantHold(t.Context(), c.approver(t), c.decision(id))
	require.NoError(t, err)
	before.changed(t, c.readings(t), "本人 "+accessRoot+"mine", "管理 "+fmt.Sprint(accessRoot, "panel?userId=", c.user),
		"个人范围", "团队与审批候选", "表 个人授权", "表 来源依据")
	c.expectDirect(t, row, q)
}

// expectDirect 生效的事项、对象、时刻和业务日期与申请完全相同。
func (c *holdCase) expectDirect(t *testing.T, row int64, q object) {
	t.Helper()
	got := c.db.Client.HcmDirectGrant.GetX(viewer.NewSystemViewerContext(t.Context()), row)
	require.Equal(t, q["until"], got.ValidUntil.UTC().Format(time.RFC3339))
	require.Equal(t, []any{q["itemId"], q["objectId"], q["dateFrom"], q["dateTo"], "ALLOW"},
		[]any{got.ItemID, got.ObjectID, got.DateFrom.Format(time.DateOnly), got.DateTo.Format(time.DateOnly), got.Effect})
	require.Equal(t, int64(c.first(t).UserID), got.AssignedBy)
	profileCount(t, c.worker(t), 1)
	directSim(t, c.fixture, object{"userId": c.user, "caseId": "view1"}, true)
}
