// 改名遇到在职同名交由共用同名入口核对；异人通过与批准时新出现同名均须走真实 HTTP。
package server_test

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperreview"
	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/server"
	"go-wind-admin/pkg/entgo/viewer"
)

// profileNameCatalog26 同时登记资料更正和同名核对两项正式目录。
func profileNameCatalog26(rows []object) []object {
	return nameCatalog28(profileCatalog26(rows))
}

// startProfileNameFormal26 按正式切换流程安装资料更正、同名核对和原终审人权限。
func startProfileNameFormal26(t *testing.T) *formal0037 {
	t.Helper()
	t.Setenv(legacySwitch18, "1")
	t.Setenv("PLAT_PER_MATERIAL_DIR", t.TempDir())
	dir := t.TempDir()
	t.Setenv("PLAT_PER_SOURCE_DIR", dir)
	options := formalOptions0037{Extend: profileNameCatalog26}
	f := personnelFixture(t, options.catalog0037)
	id, login := bindEditor(t, f)
	for _, action := range []string{"entry", per.ConfigLoad, "upload", "withdraw", "verify"} {
		perDirect(t, f, id, action)
	}
	ctx := viewer.NewSystemViewerContext(t.Context())
	book := f.db.Client.HcmBook.Query().OnlyX(ctx)
	a := approvalChecker(t, &matchEnv{"4001", f, perLoginHTTP(t, f, login), book, dir})
	perDirect(t, f, a.account, per.ConfigConfirm)
	perDirect(t, f, a.account, "checkName")
	x := options.begin0037(t, a, ctx)
	x.store.Reviewers = directory.DispatchNameReviewers
	profileRule26(t, x)
	return x
}

// profileNameHTTP26 完成正式入职后装配核对决定所需的企业密封服务，保留测试隔离的材料目录。
func profileNameHTTP26(x *formal0037) {
	handler := server.NewPersonnelHTTP(x.platform, x.db.Client, x.keys)
	x.http, x.reader.http, x.checker.http = handler, handler, handler
	x.platform.Materials = func(int64) data.SecretRepo { return x.store }
}

// TestPER0026FormalProfileNameReview 同名异人可提交并只派独立核对人，核清后原批准入口才可采用。
func TestPER0026FormalProfileNameReview(t *testing.T) {
	x := startProfileNameFormal26(t)
	target := x.employ0037(t, formalApplicant0037{})
	candidate := x.employ0037(t, formalApplicant0037{Name: "合成更正姓名"})
	before := x.current26(t, target.PersonID, "NAME")
	out := x.reader.call(t, profilePath26+"identity", x.identityInputFor26(t, target.PersonID, "NAME", object{"value": "合成更正姓名"}), 200)
	require.Equal(t, "PENDING", out["state"])
	// 待核同名期间终审预览不能放行。
	x.checker.call(t, approvalPath+"preview", approvalAction(out, "APPROVE"), 409)
	page := nameTaskPage28(t, x.checker.call(t, "enterprise-personnel/names/tasks", object{}, 200))
	require.Len(t, page.Items, 1)
	task := nameTask28(t, x.checker, page.Items[0].ReviewId)
	require.Len(t, task.Candidates, 1)
	require.Equal(t, candidate.PersonID, task.Candidates[0].CandidateId)
	require.NotEmpty(t, task.Originals)
	profileNameHTTP26(x)
	decideName28(t, x.checker, task)
	row := x.db.Client.HcmPerReview.Query().Where(hcmperreview.RevisionID(parseRevision26(t, out)), hcmperreview.Kind("NAME")).OnlyX(x.ctx)
	require.Equal(t, "PASSED", row.State)
	require.Equal(t, "DIFFERENT", *row.Verdict)
	approved := approvalConfirm(t, x.checker, approvalAction(out, "APPROVE"))
	require.Equal(t, "APPROVED", approved["state"])
	require.Equal(t, "合成更正姓名", x.db.Client.HcmPerPerson.GetX(x.ctx, target.PersonID).DisplayName)
	require.NotEqual(t, before.ID, x.current26(t, target.PersonID, "NAME").ID)
}

// TestPER0026FormalProfileLateName 批准时新出现同名须补核，旧批准不采用，核清后回原审批步骤。
func TestPER0026FormalProfileLateName(t *testing.T) {
	x := startProfileNameFormal26(t)
	target := x.employ0037(t, formalApplicant0037{})
	before := x.current26(t, target.PersonID, "NAME")
	out := x.reader.call(t, profilePath26+"identity", x.identityInputFor26(t, target.PersonID, "NAME", object{"value": "后续同名"}), 200)
	require.Equal(t, "PENDING", out["state"])
	require.Zero(t, x.db.Client.HcmPerReview.Query().Where(hcmperreview.RevisionID(parseRevision26(t, out)), hcmperreview.Kind("NAME")).CountX(x.ctx))
	// 批准前出现同名的另一在职人员，批准入口须生成待核任务且不采用新值。
	candidate := x.employ0037(t, formalApplicant0037{Name: "后续同名"})
	x.checker.call(t, approvalPath+"preview", approvalAction(out, "APPROVE"), 409)
	require.Equal(t, before.ID, x.current26(t, target.PersonID, "NAME").ID)
	page := nameTaskPage28(t, x.checker.call(t, "enterprise-personnel/names/tasks", object{}, 200))
	require.Len(t, page.Items, 1)
	task := nameTask28(t, x.checker, page.Items[0].ReviewId)
	require.Equal(t, candidate.PersonID, task.Candidates[0].CandidateId)
	profileNameHTTP26(x)
	decideName28(t, x.checker, task)
	approved := approvalConfirm(t, x.checker, approvalAction(out, "APPROVE"))
	require.Equal(t, "APPROVED", approved["state"])
	require.Equal(t, "后续同名", x.db.Client.HcmPerPerson.GetX(x.ctx, target.PersonID).DisplayName)
}

// parseRevision26 从回执读取实际修订行号。
func parseRevision26(t *testing.T, out object) int64 {
	t.Helper()
	raw, ok := out["revisionId"]
	require.True(t, ok)
	var id int64
	for _, c := range fmt.Sprint(raw) {
		if c < '0' || c > '9' {
			t.Fatalf("修订号非数字 %v", raw)
		}
		id = id*10 + int64(c-'0')
	}
	return id
}
