// 组织和岗位两个只读接口：范围和网页一致，看不到的上级不露编号，翻页固定，文字先清洗。
package server_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmorgversion"
	"go-wind-admin/app/admin/service/internal/data/ent/orgunit"
	"go-wind-admin/pkg/entgo/viewer"
)

// 网页读取可见组织的地址。
const visibleTree = "enterprise-org/visible-tree"

// dirtyName 名称里夹带终端控制符、改变文字方向的字符和换行。
const dirtyName = "二\x1b[31m店\u202e\u200b\n分部"

// agentOrgCase 一家集团、两家公司、两家门店和一个停用部门，部门编号比上级小。
type agentOrgCase struct {
	*fixture            // 系统管理员的会话
	view     *agentView // 待测接口
	staff    *fixture   // 只有一店组织查看权的人
	plain    *fixture   // 没有任何授权的普通员工
}

// newAgentOrgCase 组织按版本登记，授权走正式的角色和门店分配。
func newAgentOrgCase(t *testing.T) *agentOrgCase {
	t.Helper()
	f := templateFixture(t)
	c := allocationCase{fixture: f}
	c.source = c.storeCatalog(t)
	stores := []object{{"id": "s1", "kind": "STORE", "name": "一店", "key": "4001", "group": ""}, {"id": "s2", "kind": "STORE", "name": "二店", "key": "4002", "group": ""},
		{"id": "d1", "kind": "DEPARTMENT", "name": "前厅", "key": "900", "group": ""}}
	c.source["items"] = append(c.source["items"].([]object), object{"id": "org.read", "name": "组织查看", "resource": "organization", "action": "read", "objects": stores})
	c.publish(t)
	catalog(t, f, "agent-org")
	seedAgentOrgs(t, f)
	out := &agentOrgCase{fixture: f, view: newAgentView(f)}
	// 两个人用同一个角色，区别只在有没有分到门店。
	role := orgReadRole(t, f)
	id, login := uxHire(t, f, "m1", role)
	q := directRequest(t, f, id, "GRANT")
	q["itemId"], q["objectId"] = "org.read", "s1"
	directCommit(t, f, q)
	out.staff = directLogin(t, f, login)
	_, login = uxHire(t, f, "m2")
	out.plain = directLogin(t, f, login)
	return out
}

// orgReadRole 角色带组织和岗位两项查看权，用来证明岗位也只到获权的门店。
func orgReadRole(t *testing.T, f *fixture) uint32 {
	t.Helper()
	return directoryRole(t, f, "directory:org:read", "directory:position:read")
}

// directoryRole 新建一个只带所列目录权限的企业角色并启用。
func directoryRole(t *testing.T, f *fixture, codes ...string) uint32 {
	t.Helper()
	made := bookRoleAction(t, f, object{"action": "CREATE", "name": "组织查看员", "code": "agent-org-read", "description": "查看组织"})
	ids := []any{}
	for _, raw := range f.call(t, "permissions?all=true", nil, 200)["items"].([]any) {
		if row := raw.(object); slices.Contains(codes, row["code"].(string)) {
			ids = append(ids, row["id"])
		}
	}
	require.Len(t, ids, len(codes))
	// 先启用再改权限，两处各有自己的版本号。
	bookRoleAction(t, f, object{"action": "ENABLE", "id": made["id"], "expectedVersion": made["version"]})
	row := memberEntry(t, f, "roles", made["id"])
	f.putDirectory(t, fmt.Sprint("roles/", made["id"]), dirUpdate(row, "permissionIds", ids), 200)
	return uint32(made["id"].(float64))
}

// agentOrg 一条组织资料，当前目录和组织版本写成一致。
type agentOrg struct {
	id, parent uint32 // 编号和上级
	kind, name string // 业务类型和名称
	status     string // ON 启用，OFF 停用
}

// seedAgentOrgs 补门店和部门，再把全部组织登记成今天有效的版本。
func seedAgentOrgs(t *testing.T, f *fixture) {
	t.Helper()
	ctx, db := viewer.NewSystemViewerContext(t.Context()), f.db.Client
	rows := []agentOrg{{1, 0, "GROUP", "合成集团", "ON"}, {2, 1, "COMPANY", "品牌甲", "ON"}, {3, 1, "COMPANY", "品牌乙", "ON"},
		{4001, 2, "STORE", "一店", "ON"}, {4002, 2, "STORE", dirtyName, "ON"}, {900, 4001, "DEPARTMENT", "前厅", "OFF"}}
	types := map[string]orgunit.Type{"STORE": orgunit.TypeDivision, "DEPARTMENT": orgunit.TypeDepartment}
	for _, r := range rows[3:] {
		db.OrgUnit.Create().SetID(r.id).SetTenantID(1).SetParentID(r.parent).SetCode(fmt.Sprint("C", r.id)).SetName(r.name).
			SetType(types[r.kind]).ExecX(ctx)
	}
	db.HcmOrgVersion.CreateBulk(agentVersions(t, f, rows)...).ExecX(ctx)
	// 两家门店都纳入账套的核算范围，授权才能落到门店。
	book := db.HcmBook.Query().OnlyX(ctx)
	_, start := entryOriginDay(t, book.TimeZone)
	for _, id := range []int64{4001, 4002} {
		db.HcmBookOrg.Create().SetTenantID(1).SetBookID(book.ID).SetOrgID(id).SetPurpose("PRIMARY").SetBusiness("HR").SetValidFrom(start).SetEvidence("批准范围").ExecX(ctx)
	}
	// 岗位分属两家门店，一个停用。
	db.Position.Create().SetTenantID(1).SetOrgUnitID(4001).SetCode("P001").SetName("合成店员").SetStatus("ON").ExecX(ctx)
	db.Position.Create().SetTenantID(1).SetOrgUnitID(4002).SetCode("P002").SetName("合成领班").SetStatus("OFF").ExecX(ctx)
}

// agentVersions 每个组织一条已经生效的版本。
func agentVersions(t *testing.T, f *fixture, rows []agentOrg) []*ent.HcmOrgVersionCreate {
	t.Helper()
	zone := f.db.Client.HcmBook.Query().OnlyX(viewer.NewSystemViewerContext(t.Context())).TimeZone
	day, start := entryOriginDay(t, zone)
	out := make([]*ent.HcmOrgVersionCreate, 0, len(rows))
	for _, r := range rows {
		row := f.db.Client.HcmOrgVersion.Create().SetTenantID(1).SetOrgID(int64(r.id)).SetKind(r.kind).SetName(r.name).SetCode(fmt.Sprint("C", r.id)).
			SetStatus(r.status).SetApprovalID(fmt.Sprint("org-", r.id)).SetEvidence("组织版本核准").SetActorID(1).SetValidFrom(day).SetEffectiveAt(start).SetAppliedAt(start)
		// 最上级没有上级编号。
		if r.parent != 0 {
			row.SetParentID(int64(r.parent))
		}
		out = append(out, row)
	}
	return out
}

// TestAgentRead0025OrgFields 管理员看到全部组织，字段、中文类型和先后都固定，编号是数字。
func TestAgentRead0025OrgFields(t *testing.T) {
	x := newAgentOrgCase(t)
	rows := x.view.rows(t, x.fixture, agentOrgs)
	want := []object{
		{"id": 1.0, "parentId": nil, "name": "合成集团", "kind": "集团", "enabled": true},
		{"id": 2.0, "parentId": 1.0, "name": "品牌甲", "kind": "经营公司", "enabled": true},
		{"id": 3.0, "parentId": 1.0, "name": "品牌乙", "kind": "经营公司", "enabled": true},
		{"id": 4001.0, "parentId": 2.0, "name": "一店", "kind": "门店", "enabled": true},
		{"id": 4002.0, "parentId": 2.0, "name": "二[31m店 分部", "kind": "门店", "enabled": true},
		// 部门编号最小，仍排在所属门店后面。
		{"id": 900.0, "parentId": 4001.0, "name": "前厅", "kind": "部门", "enabled": false},
	}
	require.Equal(t, want, rows)
	web := x.call(t, visibleTree, nil, 200)["items"].([]any)
	require.Len(t, web, len(rows))
	x.view.sample(t, x.fixture, agentOrgs)
}

// TestAgentRead0025OrgLegacy 还没有登记组织版本时，和网页一样改用原目录，类型用原目录的中文叫法。
func TestAgentRead0025OrgLegacy(t *testing.T) {
	f := templateFixture(t)
	require.NotEqual(t, true, f.call(t, visibleTree, nil, 200)["managed"])
	rows := newAgentView(f).rows(t, f, agentOrgs)
	require.Equal(t, []any{"合成集团", "品牌甲", "品牌乙"}, agentColumn(rows, "name"))
	require.Equal(t, []any{"公司", "公司", "公司"}, agentColumn(rows, "kind"))
	require.Equal(t, []any{nil, 1.0, 1.0}, agentColumn(rows, "parentId"))
}

// TestAgentRead0025OrgHidden 一店的人只看到一店，上级不可见时不露编号，二店的名称和编号都不出现。
func TestAgentRead0025OrgHidden(t *testing.T) {
	x := newAgentOrgCase(t)
	require.Equal(t, []object{{"id": 4001.0, "parentId": nil, "name": "一店", "kind": "门店", "enabled": true}}, x.view.rows(t, x.staff, agentOrgs))
	out := x.view.send(x.staff, httptest.NewRequest(http.MethodGet, agentOrgs, nil)).Body.String()
	for _, hidden := range []string{"4002", "品牌", "合成集团", "分部"} {
		require.NotContains(t, out, hidden)
	}
	// 网页看到的也只有这一家。
	web := x.staff.call(t, visibleTree, nil, 200)["items"].([]any)
	require.Len(t, web, 1)
	// 只给看得到的组织里的岗位，总数也只算这些。
	require.Equal(t, []object{{"name": "合成店员", "code": "P001", "org": "一店", "enabled": true}}, x.view.rows(t, x.staff, agentPositions))
}

// TestAgentRead0025OrgDenied 普通员工查组织和岗位是 403，不是空列表；没有登录是 401。
func TestAgentRead0025OrgDenied(t *testing.T) {
	x := newAgentOrgCase(t)
	guest := *x.plain
	guest.token = ""
	for _, path := range []string{agentOrgs, agentPositions, agentTodos} {
		require.Equal(t, "FORBIDDEN", x.view.get(t, x.plain, path, 403)["error"].(object)["code"], path)
		require.Equal(t, "UNAUTHENTICATED", x.view.get(t, &guest, path, 401)["error"].(object)["code"], path)
	}
	// 本人资料不看账套，没有档案时仍是 200，false 和空列表都写出来。
	require.Equal(t, object{"linked": false, "name": "", "jobs": []any{}}, x.view.get(t, x.plain, agentMe, 200)["data"])
	require.Equal(t, "UNAUTHENTICATED", x.view.get(t, &guest, agentMe, 401)["error"].(object)["code"])
}

// TestAgentRead0025Positions 岗位四项和网页一致，停用的写出 false。
func TestAgentRead0025Positions(t *testing.T) {
	x := newAgentOrgCase(t)
	want := []object{{"name": "合成店员", "code": "P001", "org": "一店", "enabled": true}, {"name": "合成领班", "code": "P002", "org": "二[31m店 分部", "enabled": false}}
	require.Equal(t, want, x.view.rows(t, x.fixture, agentPositions))
	web := x.call(t, "positions?all=true", nil, 200)["items"].([]any)
	require.Len(t, web, len(want))
	x.view.sample(t, x.fixture, agentPositions)
}

// TestAgentRead0025Parameters 不支持的参数、写错的页数和正文一律 400，不悄悄忽略。
func TestAgentRead0025Parameters(t *testing.T) {
	x := newAgentOrgCase(t)
	bad := []string{"?page=0", "?page=-1", "?page=1.5", "?page=", "?page=x", "?page=1&page=2", "?pageSize=0", "?pageSize=101", "?pageSize=+1", "?page=1000001",
		"?page=99999999999999999999", "?day=2026-01-01", "?keyword=x", "?Page=1", "?page=1;pageSize=2", "?page=%zz", "?snapshot=x"}
	for _, path := range []string{agentOrgs, agentPositions, agentTodos} {
		for _, query := range bad {
			require.Equal(t, "VALIDATION", x.view.get(t, x.fixture, path+query, 400)["error"].(object)["code"], path+query)
		}
	}
	// 本人资料不能翻页，带任何参数都不行。
	for _, query := range append(bad, "?page=1", "?pageSize=20", "?userId=1") {
		x.view.get(t, x.fixture, agentMe+query, 400)
	}
	body := httptest.NewRequest(http.MethodGet, agentOrgs, strings.NewReader(`{"page":1}`))
	require.Equal(t, 400, x.view.send(x.fixture, body).Code)
	// 只有列明的四个地址和读取方法。
	require.Equal(t, 404, x.view.send(x.fixture, httptest.NewRequest(http.MethodPost, agentOrgs, nil)).Code)
	x.view.get(t, x.fixture, "/agent/v1/users", 404)
	x.view.get(t, x.fixture, agentOrgs+"/", 404)
}

// TestAgentRead0025Paging 每页两条拼起来和整页相同，没有重复和遗漏，超过末页返回空列表。
func TestAgentRead0025Paging(t *testing.T) {
	x := newAgentOrgCase(t)
	for _, path := range []string{agentOrgs, agentPositions} {
		all := x.view.rows(t, x.fixture, path)
		require.Equal(t, all, x.view.pages(t, x.fixture, path, 1))
		require.Equal(t, all, x.view.pages(t, x.fixture, path, 2))
		// 不带页数时用第 1 页、每页 20 条。
		meta := x.view.get(t, x.fixture, path, 200)["meta"].(object)
		require.Equal(t, []any{1.0, 20.0, float64(len(all)), false}, []any{meta["page"], meta["pageSize"], meta["total"], meta["hasMore"]})
		require.NotEmpty(t, meta["asOf"])
	}
}

// pages 逐页读到末尾，每页都核对总数和后面还有没有，再多读一页确认是空的。
func (v *agentView) pages(t *testing.T, f *fixture, path string, size int) []object {
	t.Helper()
	all := []object{}
	for page := 1; ; page++ {
		got := v.get(t, f, fmt.Sprintf("%s?page=%d&pageSize=%d", path, page, size), 200)
		rows, meta := agentRows(t, got), got["meta"].(object)
		all = append(all, rows...)
		total := int(meta["total"].(float64))
		require.Equal(t, page*size < total, meta["hasMore"])
		// 空页只会出现在最后一页之后。
		if len(rows) == 0 {
			require.Len(t, all, total)
			require.Greater(t, page, 1)
			return all
		}
	}
}

// TestAgentRead0025OrgQueries 组织和岗位多出十倍，查询次数不变。
func TestAgentRead0025OrgQueries(t *testing.T) {
	x := newAgentOrgCase(t)
	var n atomic.Int32
	x.db.Client.Intercept(countNameQueries28(&n))
	count := func(path string) int32 {
		n.Store(0)
		x.view.get(t, x.fixture, path+"?pageSize=100", 200)
		return n.Load()
	}
	// 原有 6 个组织和 2 个岗位，再加 60 个。
	before := []int32{count(agentOrgs), count(agentPositions)}
	ctx, rows := viewer.NewSystemViewerContext(t.Context()), []agentOrg{}
	for i := range uint32(60) {
		r := agentOrg{5000 + i, 2, "STORE", fmt.Sprint("分店", i), "ON"}
		rows = append(rows, r)
		x.db.Client.OrgUnit.Create().SetID(r.id).SetTenantID(1).SetParentID(2).SetCode(fmt.Sprint("C", r.id)).SetName(r.name).SetType("DIVISION").ExecX(ctx)
		x.db.Client.Position.Create().SetTenantID(1).SetOrgUnitID(r.id).SetCode(fmt.Sprint("Q", i)).SetName("合成岗位").SetStatus("ON").ExecX(ctx)
	}
	x.db.Client.HcmOrgVersion.CreateBulk(agentVersions(t, x.fixture, rows)...).ExecX(ctx)
	// 多出十倍以后，次数必须完全相同。
	require.Equal(t, before, []int32{count(agentOrgs), count(agentPositions)})
	require.Len(t, x.view.rows(t, x.fixture, agentOrgs), 66)
	t.Logf("组织和岗位的查询次数 %v", before)
}

// TestAgentRead0025OrgDue 有到期还没生效的组织版本时按冲突处理，接口不替网页去写库。
func TestAgentRead0025OrgDue(t *testing.T) {
	x := newAgentOrgCase(t)
	ctx := viewer.NewSystemViewerContext(t.Context())
	row := agentVersions(t, x.fixture, []agentOrg{{3, 1, "COMPANY", "品牌乙改名", "ON"}})[0]
	row.Mutation().ClearAppliedAt()
	// 昨天就该生效，按企业所在地的零点计，旧版同日结束。
	now := companyNow(t).AddDate(0, 0, -1)
	day := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	x.db.Client.HcmOrgVersion.Update().Where(hcmorgversion.OrgID(3)).SetValidUntil(day).ExecX(ctx)
	row.SetValidFrom(day).SetEffectiveAt(time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location()))
	made := row.SetApprovalID("org-due").SaveX(ctx)
	require.Equal(t, "CONFLICT", x.view.get(t, x.fixture, agentOrgs, 409)["error"].(object)["code"])
	require.Nil(t, x.db.Client.HcmOrgVersion.GetX(ctx, made.ID).AppliedAt)
}

// TestAgentRead0025Revoked 取完以后发现令牌已撤销，已取到的内容一个字都不输出。
func TestAgentRead0025Revoked(t *testing.T) {
	x := newAgentOrgCase(t)
	for _, path := range []string{agentMe, agentTodos, agentOrgs, agentPositions} {
		x.view.gate.after = func() error { return errAgentRevoked }
		got := x.view.get(t, x.fixture, path, 401)
		require.Equal(t, "UNAUTHENTICATED", got["error"].(object)["code"])
		require.NotContains(t, got, "data")
	}
	// 每个地址要求的范围各不相同，依次登记。
	require.Equal(t, []string{"profile:self", "todo:self", "org:read", "position:read"}, readNeeds(x.view.gate))
}

// readNeeds 依次要求过的范围。
func readNeeds(g *agentGate) []string {
	out := []string{}
	for _, need := range g.needs {
		out = append(out, string(need))
	}
	return slices.Clip(out)
}
