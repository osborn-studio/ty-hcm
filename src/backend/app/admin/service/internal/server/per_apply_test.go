// 在已签认的单店范围从真实文件建立原业务申请。
package server_test

import (
	"crypto/sha256"
	"fmt"
	"go-wind-admin/app/admin/service/internal/perfile"
	"go-wind-admin/pkg/entgo/viewer"
	"testing"
)

// applySession 保留原始来源核验和单店经办资格。
func applySession(t *testing.T) *matchEnv {
	t.Helper()
	return applyTab(t, "人员")
}

// applyTab 签认固定表单、来源和办理范围。
func applyTab(t *testing.T, tab string) *matchEnv {
	t.Helper()
	return applyMode(t, tab, "CREATE")
}

// applyMode 更新和新增分别签认，避免混用预检凭据。
func applyMode(t *testing.T, tab, mode string) *matchEnv {
	t.Helper()
	t.Setenv("PLAT_PER_MATERIAL_DIR", t.TempDir())
	f := personnelFixture(t, func(items []object) []object {
		rows := importCatalog(approvalItems(items))
		if tab == "历史" {
			return historyApprove11(rows)
		}
		return rows
	})
	m := entryAt(t, f, "S1", "import", "import_download", "upload")
	return signTab(t, m, tab, mode)
}

// signTab 签认既有核准来源的模板。
func signTab(t *testing.T, m *matchEnv, tab, mode string) *matchEnv {
	t.Helper()
	spec := object{"bookId": fmt.Sprint(m.book.ID), "store": m.store, "source": "staff", "template": perfile.Version,
		"mode": mode, "tab": tab, "mapping": fmt.Sprintf("%x", sha256.Sum256([]byte("[null]")))}
	m.policy(t, "TEMPLATE", "staff", spec)
	return m
}

// applyUpload 预检完成也不允许生成正式记录。
func applyUpload(t *testing.T, m *matchEnv, q object) object {
	t.Helper()
	m.reader.call(t, importPath+"upload", q, 200)
	query := object{"objectId": "a", "requestId": q["requestId"]}
	out := importResult(t, m.reader, query)
	if out["state"] != "WAITING" || out["eligible"] != true {
		t.Fatal("未签认", out["state"])
	}
	if m.db.Client.HcmPerEmployment.Query().CountX(viewer.NewSystemViewerContext(t.Context())) != 0 {
		t.Fatal("绕开审批")
	}
	// 后续动作只用受理号和冻结摘要。
	query["batchId"], query["digest"] = out["batchId"], out["digest"]
	return query
}

// TestPERImportApplyGroups 按同人聚合并在授权下返回非敏感组键。
func TestPERImportApplyGroups(t *testing.T) {
	m := applySession(t)
	raw := []byte("来源键,来源版本,人员号,姓名\nrow-a,1,0007,合成员工\nrow-b,1,0008,")
	query := applyUpload(t, m, importBody(raw, "csv"))
	got := m.reader.call(t, importPath+"groups", query, 200)
	if len(got["groups"].([]any)) != 2 {
		t.Fatal("应有独立的两组")
	}
}
