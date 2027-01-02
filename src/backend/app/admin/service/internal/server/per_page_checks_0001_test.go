// 页面验收使用实际登录、受控审批以及仅统计次数的数据库拦截器。
package server_test

import (
	"context"
	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"sync/atomic"
	"testing"
	"time"
)

// pageEntries1 仅在本次合成企业中读取门店入职。
const pageEntries1 = "enterprise-personnel/entries/list"

// TestPERPage0004Batches 待发起稿与已发起的单据共用一次经办链，未建档单无须读取任职。
func TestPERPage0004Batches(t *testing.T) {
	x := startFormal0037(t)
	x.register0037(t)
	x.reader.call(t, pageDraftPath+"create", pageDraftInput(), 200)
	var owners, jobs atomic.Int32
	x.db.Client.HcmOrgVersion.Intercept(pageReadColumns(t))
	x.db.Client.HcmRevision.Intercept(pageReadColumns(t))
	x.db.Client.HcmPerInvolvement.Intercept(countNameQueries28(&owners))
	x.db.Client.HcmPerSegment.Intercept(countNameQueries28(&jobs))
	page := x.reader.call(t, pageEntries1, object{}, 200)
	require.Equal(t, "2", page["total"])
	// 经办链按账套读取，回避链另按企业读取。
	require.LessOrEqual(t, owners.Load(), int32(2))
	require.Zero(t, jobs.Load())
}

// TestPERPage0001Batch 比较一人与三人完整匹配的请求数、稳定分页和计划。
func TestPERPage0001Batch(t *testing.T) {
	x := startFormal0037(t)
	var n atomic.Int32
	x.db.Client.Intercept(countNameQueries28(&n))
	var first [2]int32
	for i := 1; i <= 3; i++ {
		x.prepareApplicant0037(t, formalApplicant0037{Name: "合成批量"}.applicant0037(i))
		d := x.register0037(t)
		x.fill0037(t, d)
		// 只统计读取，不把新建和填写计入次数。
		actual := pageCount1(t, x, &n)
		if i == 1 {
			first = actual
		}
		require.Equal(t, first, actual)
	}
	t.Logf("入职和工作台一至三人的读取次数分别为 %v", first)
	checkPageTurn1(t, x)
	checkPagePlan1(t, x)
}

// pageCount1 两个列表使用相同条件，各自单独计数。
func pageCount1(t *testing.T, x *formal0037, n *atomic.Int32) [2]int32 {
	t.Helper()
	var out [2]int32
	for j, path := range []string{pageEntries1, approvalPath + "desk"} {
		n.Store(0)
		got := x.reader.call(t, path, object{"keyword": "合成批量"}, 200)
		out[j] = n.Load()
		require.Positive(t, out[j])
		require.NotEqual(t, "0", got["total"])
	}
	return out
}

// checkPageTurn1 对照未分页的顺序，另一门店无项目也无件数。
func checkPageTurn1(t *testing.T, x *formal0037) {
	q := object{"page": 1, "pageSize": 2}
	one := x.reader.call(t, pageEntries1, q, 200)
	require.Equal(t, "3", one["total"])
	q["page"], q["snapshot"] = 2, one["snapshot"]
	two := x.reader.call(t, pageEntries1, q, 200)
	require.Equal(t, one["snapshot"], two["snapshot"])
	rows := append(one["items"].([]any), two["items"].([]any)...)
	require.Equal(t, x.reader.call(t, pageEntries1, object{}, 200)["items"], rows)
	require.Equal(t, "0", x.reader.call(t, pageEntries1, object{"storeId": "4002"}, 200)["total"])
	require.Equal(t, "0", x.checker.call(t, pageEntries1, object{}, 200)["total"])
}

// checkPagePlan1 只记录合成门店筛选的执行节点，不输出原单及人员内容。
func checkPagePlan1(t *testing.T, x *formal0037) {
	db, _ := guardDB14(t, x.fixture)
	const sql = `EXPLAIN (ANALYZE, COSTS OFF, TIMING OFF) SELECT case_id FROM hcm_per_docket WHERE tenant_id=$1 AND book_id=$2 AND kind=$3 AND (org_id=$4 OR other_org_id=$4)`
	var plan string
	ensure(t, db.QueryRowContext(t.Context(), sql, x.book.TenantID, x.book.ID, "ENTRY", 4001).Scan(&plan))
	require.NotEmpty(t, plan)
	t.Logf("门店索引查询实际计划 %s", plan)
}

// TestPERPage0001Locked 已查验且日期受阻不得再按未到岗处理。
func TestPERPage0001Locked(t *testing.T) {
	x, a := approved0043(t)
	day := a.before.BusinessDate.Format(time.DateOnly)
	report := a.report42(t, day, "94")
	a.inspect42(t, report["arrivalId"].(string), 200)
	arrivalLock44(t, x, a, day)
	approvalConfirm(t, a.reader, entryAction(a.ready, "BLOCK"))
	row := pageList1(t, a.reader, "entries", object{"tab": "待到岗"})
	require.Equal(t, "已报到，实际日期受阻", row["progress"])
	require.NotContains(t, row["actions"], "NO_SHOW")
}

// TestPERPage0001Return 同一已发单审批退回后回到核验。
func TestPERPage0001Return(t *testing.T) {
	x := startFormal0037(t)
	v := x.fillFormal0037(t, formalApplicant0037{})
	sent := approvalConfirm(t, x.reader, approvalAction(v.draft, "SUBMIT"))
	q := approvalAction(sent, "RETURN")
	q["reason"] = "合成核验"
	approvalConfirm(t, x.checker, q)
	row := pageList1(t, x.reader, "entries", object{"tab": "等 HR 核验"})
	require.Equal(t, "审批退回", row["progress"])
	require.NotContains(t, row["actions"], "WITHDRAW")
}

// TestPERPage0001Book 未选账不展示人事分组，选择后不得沿用旧令牌。
func TestPERPage0001Book(t *testing.T) {
	f := bookFixture(t)
	rows := approvedOpening(t, f)
	f.token = f.call(t, "login", f.login, 200)["access_token"].(string)
	book := f.call(t, "books", bookPayload(rows[0], "A"), 200)
	first := perLoginHTTP(t, f, f.login)
	// 本人资料不依赖账套，除此之外只有选账入口。
	require.Equal(t, map[string]string{"EnterpriseBooks": "Directory", "MyProfile": "Directory"}, pageRoutes1(entryRoot(t, first, "3")))
	first.call(t, "books/select", object{"bookId": book["id"]}, 200)
	_, code := entryGet(t, first, "routes", "3")
	require.Equal(t, 401, code)
}

// TestPERPage0001Disabled 原待办仍有受理资格时能进入工作台，停用即拒绝。
func TestPERPage0001Disabled(t *testing.T) {
	a := approvalSetup(t)
	m := pageRoutes1(entryRoot(t, a.checker, "3"))
	require.Equal(t, "WorkspaceHome", m["PersonnelPending"])
	require.Equal(t, "WorkspaceHome", m["PersonnelMine"])
	require.Equal(t, "WorkspaceHome", m["PersonnelHandled"])
	require.NotContains(t, m, "PersonnelEntry")
	stop := confirmInput(t, a.fixture, actionInput(detail(t, a.fixture, object{"id": a.account}), "DISABLE"))
	a.call(t, changePath, stop, 200)
	_, code := entryGet(t, a.checker, "routes", "3")
	require.Equal(t, 401, code)
}

// pageReadColumns 列表无须组织审批证据或修订表单版本文本。
func pageReadColumns(t *testing.T) ent.Interceptor {
	return ent.InterceptFunc(func(next ent.Querier) ent.Querier {
		return ent.QuerierFunc(func(ctx context.Context, q ent.Query) (ent.Value, error) {
			v, err := next.Query(ctx, q)
			// 只检查已返回的字段，不改变实体或查询结果。
			switch rows := v.(type) {
			case []*ent.HcmOrgVersion:
				if len(rows) > 0 && rows[0].Evidence != "" {
					t.Error("列表读取组织审批证据")
				}
			case []*ent.HcmRevision:
				if len(rows) > 0 && rows[0].FormVersion != "" {
					t.Error("列表回传已由数据库校验的表单版本")
				}
			}
			return v, err
		})
	})
}
