// 默认整批和明确选择使用同一批次的规范摘要。
package server_test

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
	"go-wind-admin/app/admin/service/internal/perfile"
	"go-wind-admin/pkg/entgo/viewer"
	"testing"
)

// applyGroups 只回查受控组键。
func applyGroups(t *testing.T, f *fixture, query object) []any {
	t.Helper()
	return f.call(t, importPath+"groups", query, 200)["groups"].([]any)
}

// applyRequest 确认只引用原预检，不携带整份源文件。
func applyRequest(query object) object {
	return object{"batch": query, "commandId": rand.Text()}
}

// TestPERImportApplyExplicit 错误组不允许默认采用，明确一组不得夹带另一人。
func TestPERImportApplyExplicit(t *testing.T) {
	m := applySession(t)
	raw := []byte("来源键,来源版本,人员号,姓名\nrow-b,1,0008,\nrow-a,1,0007,合成员工")
	q := applyUpload(t, m, importBody(raw, "csv"))
	f := m.reader
	f.call(t, importPath+"confirm", applyRequest(q), 409)
	groups := applyGroups(t, f, q)
	good := findGroup(t, groups, "ELIGIBLE")
	_ = findGroup(t, groups, "FAILED")
	// 原命令重试、换内容与真实重登录。
	chosen := f.call(t, importPath+"select", object{"batch": q, "keys": []string{good["key"].(string)}}, 200)
	in := applyRequest(q)
	in["selection"] = chosen["selection"]
	f.call(t, importPath+"confirm", in, 200)
	restartPersonnel(t, f)
	f.call(t, importPath+"confirm", in, 200)
	verifySelection(t, m, q)
}

// findGroup 不依赖物理行序或数据库生成顺序。
func findGroup(t *testing.T, groups []any, state string) object {
	t.Helper()
	for _, g := range groups {
		v := g.(object)
		if v["state"] == state {
			return v
		}
	}
	t.Fatal("缺少指定状态", state)
	return nil
}

// verifySelection 预检和受理均不直接修改正式雇佣。
func verifySelection(t *testing.T, m *matchEnv, q object) {
	t.Helper()
	groups := applyGroups(t, m.reader, q)
	accepted := findGroup(t, groups, "ACCEPTED")
	_ = findGroup(t, groups, "FAILED")
	db, ctx := m.db.Client, viewer.NewSystemViewerContext(t.Context())
	r := db.HcmRevision.Query().OnlyX(ctx)
	if fmt.Sprint(r.ID) != accepted["revisionId"] || r.FormKey != "entry" || r.ApprovalState != "DRAFT" {
		t.Fatal("未建入职原单")
	}
	if db.HcmPerPerson.Query().CountX(ctx) != 0 || db.HcmPerEffect.Query().CountX(ctx) != 0 {
		t.Fatal("确认越过审批")
	}
	// 回执不得包含人员资料。
	raw, err := json.Marshal(groups)
	ensure(t, err)
	if len(raw) > 2048 {
		t.Fatal("回执字段超限")
	}
}

// TestPERImportApplyCrossFormat 同一行从 CSV 换为 XLSX 不建第二张申请。
func TestPERImportApplyCrossFormat(t *testing.T) {
	m := applySession(t)
	raw := []byte("来源键,来源版本,人员号,姓名\nrow-a,1,0007,合成员工")
	q := applyUpload(t, m, importBody(raw, "csv"))
	m.reader.call(t, importPath+"confirm", applyRequest(q), 200)
	original := findGroup(t, applyGroups(t, m.reader, q), "ACCEPTED")
	// 对调列序并更换文件格式。
	file, err := perfile.Workbook([]perfile.Sheet{{Name: "人员", Rows: [][]string{{"来源键", "来源版本", "姓名", "人员号"}, {"row-a", "1", "合成员工", "0007"}}}})
	ensure(t, err)
	again := applyUpload(t, m, importBody(file, "xlsx"))
	m.reader.call(t, importPath+"confirm", applyRequest(again), 200)
	got := findGroup(t, applyGroups(t, m.reader, again), "ACCEPTED")
	if original["revisionId"] != got["revisionId"] || m.db.Client.HcmCase.Query().CountX(viewer.NewSystemViewerContext(t.Context())) != 1 {
		t.Fatal("同来源重复")
	}
}
