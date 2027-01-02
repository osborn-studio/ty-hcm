// 组织和岗位目录只给获准的门店：列表、分支、下拉、总数和岗位维护用同一个范围。
package server_test

import (
	"encoding/json"
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent/position"
	"go-wind-admin/pkg/entgo/viewer"
)

// scopeCase 一家集团两家门店，店员只被授予一店。
type scopeCase struct {
	*fixture          // 系统管理员的会话
	staff    *fixture // 店员的会话
	id       any      // 店员的账号编号
}

// newScopeCase 店员的角色带所列目录权限，再按事项逐项授予一店。
func newScopeCase(t *testing.T, items []string, codes ...string) *scopeCase {
	t.Helper()
	f := templateFixture(t)
	publishScopeItems(t, f)
	seedAgentOrgs(t, f)
	out := &scopeCase{fixture: f}
	var login object
	out.id, login = uxHire(t, f, "m1", directoryRole(t, f, codes...))
	// 每项授权各自提交，方便单独撤销。
	for _, item := range items {
		out.grant(t, item)
	}
	out.staff = directLogin(t, f, login)
	return out
}

// publishScopeItems 发布两家店的组织查看和考勤查看两项业务。
func publishScopeItems(t *testing.T, f *fixture) {
	t.Helper()
	c := allocationCase{fixture: f}
	c.source = c.storeCatalog(t)
	stores := []object{{"id": "s1", "kind": "STORE", "name": "一店", "key": "4001", "group": ""}, {"id": "s2", "kind": "STORE", "name": "二店", "key": "4002", "group": ""}}
	// 组织查看和考勤查看用同样的门店，用来证明别的业务不带出目录。
	c.source["items"] = append(c.source["items"].([]object),
		object{"id": "org.read", "name": "组织查看", "resource": "organization", "action": "read", "objects": stores},
		object{"id": "shift.view", "name": "门店考勤", "resource": "attendance", "action": "view", "objects": stores})
	c.publish(t)
	catalog(t, f, "org-scope")
}

// grant 把一店的一项业务授予店员，返回受理回执。
func (x *scopeCase) grant(t *testing.T, item string) object {
	t.Helper()
	q := directRequest(t, x.fixture, x.id, "GRANT")
	q["itemId"], q["objectId"] = item, "s1"
	return directCommit(t, x.fixture, q)
}

// columns 列表里某一项的全部取值，同时核对总数只算列出来的。
func (x *scopeCase) columns(t *testing.T, path, key string) []any {
	t.Helper()
	got := x.staff.call(t, path, nil, 200)
	items, _ := got["items"].([]any)
	require.Equal(t, fmt.Sprint(len(items)), got["total"], path)
	out := []any{}
	for _, raw := range items {
		out = append(out, raw.(object)[key])
	}
	return out
}

// hides 返回里没有任何二店、上级公司和集团的资料。
func (x *scopeCase) hides(t *testing.T, path string) {
	t.Helper()
	raw, err := json.Marshal(x.staff.call(t, path, nil, 200))
	require.NoError(t, err)
	for _, secret := range []string{"P002", "合成领班", "4002", "分部", "品牌", "合成集团"} {
		require.NotContains(t, string(raw), secret, path)
	}
}

// TestOrgScopePositions 岗位页、搜索、分支筛选和选岗位的下拉都只有一店，总数也不算二店。
func TestOrgScopePositions(t *testing.T) {
	x := newScopeCase(t, []string{"org.read"}, "directory:org:read", "directory:position:read")
	// 二店的岗位启用以后，下拉才有可能带出来。
	ctx := viewer.NewSystemViewerContext(t.Context())
	x.db.Client.Position.Update().Where(position.Code("P002")).SetStatus("ON").ExecX(ctx)
	for _, path := range []string{"positions?all=true", "positions?page=1&pageSize=20", "positions?status=ON&all=true", "positions?orgUnitId=4001", "positions?keyword=P00"} {
		require.Equal(t, []any{"P001"}, x.columns(t, path, "code"), path)
		x.hides(t, path)
	}
	require.Empty(t, x.columns(t, "positions?keyword=P002", "code"))
	// 看不到的门店和上级按不存在处理，不能靠分支筛选试出来。
	for _, id := range []int{4002, 2, 1, 99999} {
		x.staff.call(t, fmt.Sprint("positions?orgUnitId=", id), nil, 404)
	}
	// 管理员照旧看全部。
	onlyDirectoryRows(t, x.fixture, "positions", 2)
}

// TestOrgScopeTree 岗位页左侧和选组织用的目录只有一店，上级看不到时编号写 0。
func TestOrgScopeTree(t *testing.T) {
	x := newScopeCase(t, []string{"org.read"}, "directory:org:read", "directory:position:read")
	for _, path := range []string{"org-units?all=true", "org-units?page=1&pageSize=20", "org-units?orgUnitId=4001&all=true"} {
		require.Equal(t, []any{4001.0}, x.columns(t, path, "id"), path)
		require.Equal(t, []any{0.0}, x.columns(t, path, "parentId"), path)
		x.hides(t, path)
	}
	// 与组织页使用的可见组织相同。
	require.Len(t, x.staff.call(t, visibleTree, nil, 200)["items"], 1)
	for _, id := range []int{4002, 2, 1, 99999} {
		x.staff.call(t, fmt.Sprint("org-units?all=true&orgUnitId=", id), nil, 404)
	}
	onlyDirectoryRows(t, x.fixture, "org-units", 6)
}

// TestOrgScopeUnregistered 还没有登记组织版本的企业同样按授权裁剪，不退回完整目录。
func TestOrgScopeUnregistered(t *testing.T) {
	x := newScopeCase(t, []string{"org.read"}, "directory:org:read", "directory:position:read")
	x.db.Client.HcmOrgVersion.Delete().ExecX(viewer.NewSystemViewerContext(t.Context()))
	require.NotEqual(t, true, x.staff.call(t, visibleTree, nil, 200)["managed"])
	require.Equal(t, []any{4001.0}, x.columns(t, "org-units?all=true", "id"))
	require.Equal(t, []any{"P001"}, x.columns(t, "positions?all=true", "code"))
	// 给 AI 工具的两个接口用同一个范围。
	view := newAgentView(x.fixture)
	require.Equal(t, []any{"一店"}, agentColumn(view.rows(t, x.staff, agentOrgs), "name"))
	require.Equal(t, []any{"P001"}, agentColumn(view.rows(t, x.staff, agentPositions), "code"))
	onlyDirectoryRows(t, x.fixture, "org-units", 6)
}

// TestOrgScopeOther 只有考勤等其他业务范围的人，目录是空的，不从别的业务推断。
func TestOrgScopeOther(t *testing.T) {
	x := newScopeCase(t, []string{"shift.view"}, "directory:org:read", "directory:position:read")
	for _, path := range []string{"positions?all=true", "org-units?all=true"} {
		require.Empty(t, x.columns(t, path, "id"), path)
		x.hides(t, path)
	}
}

// TestOrgScopeRevoked 撤销组织查看以后，同一个登录会话马上看不到岗位。
func TestOrgScopeRevoked(t *testing.T) {
	x := newScopeCase(t, []string{"shift.view"}, "directory:org:read", "directory:position:read")
	r := x.grant(t, "org.read")
	require.Equal(t, []any{"P001"}, x.columns(t, "positions?all=true", "code"))
	q := directRequest(t, x.fixture, x.id, "REVOKE")
	q["recordId"], q["recordVersion"] = r["id"], r["version"]
	directCommit(t, x.fixture, q)
	// 考勤的授权还在，所以仍能进入账套。
	require.Empty(t, x.columns(t, "positions?all=true", "code"))
	require.Empty(t, x.columns(t, "org-units?all=true", "id"))
}

// TestOrgScopeNoOrg 只有岗位查看权时仍按获准门店列出岗位，所属组织照旧隐去。
func TestOrgScopeNoOrg(t *testing.T) {
	x := newScopeCase(t, []string{"org.read"}, "directory:position:read")
	require.Equal(t, []any{"P001"}, x.columns(t, "positions?all=true", "code"))
	require.Equal(t, []any{""}, x.columns(t, "positions?all=true", "orgUnitName"))
	x.staff.call(t, "org-units?all=true", nil, 403)
	x.staff.call(t, "positions?orgUnitId=4001", nil, 403)
}

// TestOrgScopeWrite 只能维护一店的岗位，二店的岗位按不存在处理，也不能把岗位挪过去或建在那里。
func TestOrgScopeWrite(t *testing.T) {
	x := newScopeCase(t, []string{"org.read"}, "directory:org:read", "directory:position:read", "directory:position:write")
	other := memberEntry(t, x.fixture, "positions", x.code(t, "P002"))
	path := fmt.Sprint("positions/", other["id"])
	// 版本写对写错都是同一个答复，不能借此试出岗位是否存在。
	x.staff.putDirectory(t, path, dirUpdate(other, "headcount", 9), 404)
	x.staff.putDirectory(t, path, dirUpdate(object{"version": "1"}, "headcount", 9), 404)
	x.staff.putDirectory(t, "positions/99999", dirUpdate(object{"version": "1"}, "headcount", 9), 404)
	own := memberEntry(t, x.staff, "positions", x.code(t, "P001"))
	path = fmt.Sprint("positions/", own["id"])
	x.staff.putDirectory(t, path, dirUpdate(own, "orgUnitId", 4002), 404)
	x.staff.call(t, "positions", orgPosition(4002), 404)
	// 一店的岗位照常能改、能新建。
	x.staff.putDirectory(t, path, dirUpdate(own, "headcount", 5), 200)
	x.staff.call(t, "positions", orgPosition(4001), 200)
	require.Equal(t, other, memberEntry(t, x.fixture, "positions", other["id"]))
	require.Equal(t, []any{"P001", "MGR"}, x.columns(t, "positions?all=true", "code"))
	// 管理员仍能维护任何门店的岗位。
	x.putDirectory(t, fmt.Sprint("positions/", other["id"]), dirUpdate(other, "headcount", 9), 200)
}

// code 按岗位编码取编号，和接口返回的数字类型一致。
func (x *scopeCase) code(t *testing.T, code string) any {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	return float64(x.db.Client.Position.Query().Where(position.Code(code)).OnlyIDX(ctx))
}

// refuseOrgs 一店、二店都不能改，也不能在一店下面新建部门。
func (x *scopeCase) refuseOrgs(t *testing.T) {
	t.Helper()
	for _, id := range []float64{4001, 4002} {
		row := memberEntry(t, x.fixture, "org-units", id)
		x.staff.putDirectory(t, fmt.Sprint("org-units/", id), dirUpdate(row, "sortOrder", 9), 403)
		require.Equal(t, row, memberEntry(t, x.fixture, "org-units", id))
	}
	x.staff.call(t, "org-units", orgRequest(object{"name": "新部门", "code": "NEW", "type": "DEPARTMENT", "status": "ON", "parentId": 4001}), 403)
}

// TestOrgScopeEdit 还没有登记组织版本时，角色里勾了组织维护的人也不能新建和修改组织，只有系统管理员能改。
func TestOrgScopeEdit(t *testing.T) {
	x := newScopeCase(t, []string{"org.read"}, "directory:org:read", "directory:org:write")
	x.db.Client.HcmOrgVersion.Delete().ExecX(viewer.NewSystemViewerContext(t.Context()))
	x.refuseOrgs(t)
	// 页面按权限列表决定显不显示编辑，所以维护权也不再给出。
	require.NotContains(t, x.staff.call(t, "perm-codes", nil, 200)["codes"], "directory:org:write")
	require.Contains(t, x.call(t, "perm-codes", nil, 200)["codes"], "directory:org:write")
	x.putDirectory(t, "org-units/4001", dirUpdate(memberEntry(t, x.fixture, "org-units", 4001.0), "sortOrder", 9), 200)
}

// TestOrgScopeEditManaged 已经登记组织版本时答复相同，不透露企业用的是哪一种维护方式。
func TestOrgScopeEditManaged(t *testing.T) {
	x := newScopeCase(t, []string{"org.read"}, "directory:org:read", "directory:org:write")
	x.refuseOrgs(t)
}
