// 预检后的资格、批准依据和实际人员都须重核。
package server_test

import (
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperpolicy"
	"go-wind-admin/pkg/entgo/viewer"
	"testing"
	"time"
)

// applyCSV 只设置人员记录的业务字段。
func applyCSV(rows string) object {
	return importBody([]byte("来源键,来源版本,人员号,姓名\n"+rows), "csv")
}

// TestPERImportApplyStale 失效的模板与批准依据都不得用于新申请。
func TestPERImportApplyStale(t *testing.T) {
	for _, kind := range []string{"TEMPLATE", "APPROVAL"} {
		t.Run(kind, func(t *testing.T) {
			m := applySession(t)
			q := applyUpload(t, m, applyCSV("row-a,1,0007,合成员工"))
			ctx := viewer.NewSystemViewerContext(t.Context())
			db := m.db.Client
			db.HcmPerPolicy.Query().Where(hcmperpolicy.Kind(kind)).OnlyX(ctx).Update().
				// 原批准过期后再确认不得留下修订。
				SetValidUntil(time.Date(2021, 1, 1, 0, 0, 0, 0, time.UTC)).ExecX(ctx)
			m.reader.call(t, importPath+"confirm", applyRequest(q), 409)
			if db.HcmRevision.Query().CountX(ctx) != 0 {
				t.Fatal("失效后仍有原单")
			}
		})
	}
}

// TestPERImportApplyIdentity 不能借用同一批准键提交其他人员。
func TestPERImportApplyIdentity(t *testing.T) {
	m := applySession(t)
	q := applyUpload(t, m, applyCSV("row-a,1,0008,其他人员"))
	m.reader.call(t, importPath+"confirm", applyRequest(q), 409)
	if m.db.Client.HcmCase.Query().CountX(viewer.NewSystemViewerContext(t.Context())) != 0 {
		t.Fatal("错人")
	}
}

// TestPERImportApplyReplay 受理响应丢失后不得用原命令置换选择。
func TestPERImportApplyReplay(t *testing.T) {
	m := applySession(t)
	q := applyUpload(t, m, applyCSV("row-a,1,0007,合成员工"))
	in := applyRequest(q)
	f := m.reader
	f.call(t, importPath+"confirm", in, 200)
	in["selection"] = "invalid"
	f.call(t, importPath+"confirm", in, 409)
	if len(applyGroups(t, f, q)) != 1 {
		t.Fatal("重复确认")
	}
}
