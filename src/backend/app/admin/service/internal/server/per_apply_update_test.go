// 更新只能修改已有本人原单，不能跳过原版本或抹去缺列。
package server_test

import (
	"encoding/json"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/pkg/entgo/viewer"
	"testing"
)

// uploadChanges 更新人员与雇佣的非空工号。
func uploadChanges(t *testing.T, m *matchEnv) object {
	t.Helper()
	q := dependentUpload(t, true)
	q["mode"] = "UPDATE"
	return applyUpload(t, m, q)
}

// TestPERImportApplyDraft 更新现有草稿并保留文件未带的原工号。
func TestPERImportApplyDraft(t *testing.T) {
	m := applyMode(t, "人员", "UPDATE")
	q := draftCreate()
	q["updateMask"], q["data"] = "staffNo", object{"staffNo": "0005"}
	initial := m.reader.call(t, draftPath+"create", q, 200)
	batch := uploadChanges(t, m)
	m.reader.call(t, importPath+"confirm", applyRequest(batch), 200)
	got := findGroup(t, applyGroups(t, m.reader, batch), "ACCEPTED")
	// 回读真实草稿核对缺列保留。
	if got["revisionId"] != initial["revisionId"] {
		t.Fatal("更新时重建原单")
	}
	row := m.db.Client.HcmRevision.Query().OnlyX(viewer.NewSystemViewerContext(t.Context()))
	var p struct{ Data *api.PersonnelDraftData }
	ensure(t, json.Unmarshal(row.Payload, &p))
	if row.Version != 2 || p.Data.GetStaffNo() != "0005" || p.Data.GetPositionKey() != "p1" {
		t.Fatal("缺列覆盖或岗位未更新")
	}
}

// TestPERImportApplyOriginal 原单是在预检之后才新建的，不能补借给旧预检。
func TestPERImportApplyOriginal(t *testing.T) {
	m := applySession(t)
	batch := applyUpload(t, m, applyCSV("row-a,1,0007,合成员工"))
	m.reader.call(t, draftPath+"create", draftCreate(), 200)
	m.reader.call(t, importPath+"confirm", applyRequest(batch), 409)
	if m.db.Client.HcmRevision.Query().CountX(viewer.NewSystemViewerContext(t.Context())) != 1 {
		t.Fatal("多建原单")
	}
}
