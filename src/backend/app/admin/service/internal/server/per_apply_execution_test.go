// 采用后完整走入职审批、指令执行及来源回查。
package server_test

import (
	"go-wind-admin/pkg/entgo/viewer"
	"testing"
	"time"
)

// executionImports 核算组织与审批目录沿用同一实际门店。
func executionImports(t *testing.T) *approvalEnv {
	t.Helper()
	t.Setenv("PLAT_PER_MATERIAL_DIR", t.TempDir())
	f := personnelFixture(t, func(items []object) []object {
		items[0]["objects"].([]object)[0]["key"] = "4001"
		return importCatalog(approvalItems(items))
	})
	m := entryAt(t, f, "4001", "import", "upload", "withdraw")
	return approvalChecker(t, signTab(t, m, "人员", "CREATE"))
}

// TestPERImportApplyExecution 审批后须待真实执行成功才回显已生效。
func TestPERImportApplyExecution(t *testing.T) {
	a := executionImports(t)
	spec := onboardFixture(t, a)
	q := applyUpload(t, a.matchEnv, applyCSV("row-a,1,0007,合成员工"))
	a.reader.call(t, importPath+"confirm", applyRequest(q), 200)
	v := findGroup(t, applyGroups(t, a.reader, q), "ACCEPTED")
	v["revisionNo"], v["version"] = "1", "1"
	saved := a.fillEntry(t, true, time.Now().UTC().Format(time.DateOnly), v)
	// 只有独立终审后才能执行到岗。
	a.call(t, approvalPath+"publish", approvalRule(t, a.matchEnv, object{"mode": "PERSON", "personKey": "m2"}), 200)
	sent := approvalConfirm(t, a.reader, approvalAction(saved, "SUBMIT"))
	approved := approvalConfirm(t, a.checker, approvalAction(sent, "APPROVE"))
	_ = findGroup(t, applyGroups(t, a.reader, q), "ACCEPTED")
	authorizeOnboard(t, a, spec)
	approvalConfirm(t, a.reader, entryAction(approved, "DISPATCH"))
	_ = findGroup(t, applyGroups(t, a.reader, q), "APPLIED")
	if a.db.Client.HcmPerEmployment.Query().CountX(viewer.NewSystemViewerContext(t.Context())) != 1 {
		t.Fatal("雇佣数量错误")
	}
}
