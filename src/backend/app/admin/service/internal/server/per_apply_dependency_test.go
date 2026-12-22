// 同人任职不得因缺雇佣表降级成人员单。
package server_test

import (
	"go-wind-admin/app/admin/service/internal/perfile"
	"go-wind-admin/pkg/entgo/viewer"
	"testing"
)

// dependentUpload 同一人跨表，开关只控制是否补齐雇佣。
func dependentUpload(t *testing.T, withJob bool) object {
	t.Helper()
	tables := []perfile.Sheet{
		{Name: "人员", Rows: [][]string{{"来源键", "来源版本", "人员号", "姓名"}, {"row-a", "1", "0007", "合成员工"}}},
		{Name: "任职", Rows: [][]string{{"来源键", "来源版本", "人员号", "雇佣号", "段号", "门店", "岗位", "开始日", "FTE"},
			{"assignment-a", "1", "0007", "j1", "s1", "S1", "p1", "2026-01-02", "1"}}},
	}
	if withJob {
		// 在同一个工作簿中按需补全雇佣表。
		tables = append(tables, perfile.Sheet{Name: "雇佣", Rows: [][]string{{"来源键", "来源版本", "人员号", "雇佣号", "雇主", "开始日"},
			{"job-a", "1", "0007", "j1", "co1", "2026-01-02"}}})
	}
	raw, err := perfile.Workbook(tables)
	ensure(t, err)
	return importBody(raw, "xlsx")
}

// TestPERImportApplyDependency 缺少依赖行必须整组失败，不能受理其中的人员行。
func TestPERImportApplyDependency(t *testing.T) {
	m := applySession(t)
	q := applyUpload(t, m, dependentUpload(t, false))
	f := m.reader
	g := findGroup(t, applyGroups(t, f, q), "FAILED")
	if g["issue"] != "MISSING_JOB" || g["rows"] != float64(2) {
		t.Fatal("缺表被拆开", g)
	}
	f.call(t, importPath+"confirm", applyRequest(q), 409)
	if m.db.Client.HcmCase.Query().CountX(viewer.NewSystemViewerContext(t.Context())) != 0 {
		t.Fatal("部分提交")
	}
}

// TestPERImportApplyLinked 三表全部指向同一张包含岗位和雇主的申请。
func TestPERImportApplyLinked(t *testing.T) {
	m := applySession(t)
	q := applyUpload(t, m, dependentUpload(t, true))
	f := m.reader
	f.call(t, importPath+"confirm", applyRequest(q), 200)
	g := findGroup(t, applyGroups(t, f, q), "ACCEPTED")
	if g["rows"] != float64(3) {
		t.Fatal("缺少关联行")
	}
	// 一组仅能生成一个审批原单。
	ctx := viewer.NewSystemViewerContext(t.Context())
	db := m.db.Client
	if db.HcmRevision.Query().CountX(ctx) != 1 || db.HcmPerEmployment.Query().CountX(ctx) != 0 {
		t.Fatal("原单或雇佣数量错误")
	}
}
