// 原始批准资格与单组申请容量都是独立的约束。
package server_test

import (
	"go-wind-admin/pkg/entgo/viewer"
	"testing"
)

// TestPERImportApplyTooMany 不允许将同一人拆成多张首次入职原单。
func TestPERImportApplyTooMany(t *testing.T) {
	m := applySession(t)
	q := applyUpload(t, m, applyCSV("row-a,1,0007,合成员工\nrow-b,1,0007,合成员工"))
	g := findGroup(t, applyGroups(t, m.reader, q), "FAILED")
	if g["issue"] != "GROUP_LIMIT" || g["rows"] != float64(2) {
		t.Fatal("同人主行不唯一", g)
	}
	m.reader.call(t, importPath+"confirm", applyRequest(q), 409)
}

// TestPERImportApplyPending 缺原批准依据只保留待核，不能默认为合格。
func TestPERImportApplyPending(t *testing.T) {
	m := applySession(t)
	q := applyUpload(t, m, applyCSV("not-signed,1,0007,合成员工"))
	_ = findGroup(t, applyGroups(t, m.reader, q), "PENDING")
	m.reader.call(t, importPath+"confirm", applyRequest(q), 409)
	if m.db.Client.HcmRevision.Query().CountX(viewer.NewSystemViewerContext(t.Context())) != 0 {
		t.Fatal("待核行越权")
	}
}

// TestPERImportApplyRevoked 撤掉导入权限后不再允许查选择或受理。
func TestPERImportApplyRevoked(t *testing.T) {
	t.Setenv("PLAT_PER_MATERIAL_DIR", t.TempDir())
	f := personnelFixture(t, func(items []object) []object { return importCatalog(approvalItems(items)) })
	id, login := bindEditor(t, f)
	perDirect(t, f, id, "entry")
	grant := perDirect(t, f, id, "import")
	reader := directLogin(t, f, login)
	q := importSample()
	// 撤掉文件权限后原记录不能继续办理。
	reader.call(t, importPath+"upload", q, 200)
	query := object{"requestId": q["requestId"], "objectId": "a"}
	result := importResult(t, reader, query)
	query["batchId"], query["digest"] = result["batchId"], result["digest"]
	revoke := directRequest(t, f, id, "REVOKE")
	revoke["recordId"], revoke["recordVersion"] = grant["id"], grant["version"]
	directCommit(t, f, revoke)
	reader.call(t, importPath+"groups", query, 403)
	reader.call(t, importPath+"confirm", applyRequest(query), 403)
}
