// 同名核对的任务、原件、结论和送审必须能从正式入口连续完成。
package server_test

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperreview"
	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/app/admin/service/internal/per"
	adminserver "go-wind-admin/app/admin/service/internal/server"
	"go-wind-admin/pkg/entgo/viewer"
	"google.golang.org/protobuf/encoding/protojson"
)

const nameTaskPath = "enterprise-personnel/names/task"

// nameCatalog28 只登记同名核对动作，授权仍走平台双人直授。
func nameCatalog28(items []object) []object {
	profile := object{"flow": "review", "node": "name", "states": []string{"VERIFY"}, "fields": object{"name": []string{"read"}, "identity.number": []string{"read"}, "identity.photo": []string{"original"}}}
	return append(items, object{"id": "per.checkName", "resource": "personnel", "action": "checkName", "objects": items[0]["objects"], "name": "核对同名", "profile": profile})
}

// startNameFormal0037 在正式切换前给原终审人补同名核对权，之后不再手插授权。
func startNameFormal0037(t *testing.T) *formal0037 {
	t.Helper()
	return startNameFormalWith0037(t, nameCatalog28)
}

// startNameFormalWith0037 按需扩展目录后启动正式入职环境，权限仍走正式直授。
func startNameFormalWith0037(t *testing.T, extend func([]object) []object) *formal0037 {
	t.Helper()
	t.Setenv(legacySwitch18, "1")
	t.Setenv("PLAT_PER_MATERIAL_DIR", t.TempDir())
	dir := t.TempDir()
	t.Setenv("PLAT_PER_SOURCE_DIR", dir)
	options := formalOptions0037{Extend: extend}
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
	return options.begin0037(t, a, ctx)
}

// TestPER0028FirstDispatchHTTP 首次派发后，被派到的 HR 看双方原件并交结论，经办随后送审。
func TestPER0028FirstDispatchHTTP(t *testing.T) {
	x := startNameFormal0037(t)
	x.store.Reviewers = directory.DispatchNameReviewers
	first := x.employ0037(t, formalApplicant0037{Name: "同名核对员工"})
	x.prepareApplicant0037(t, formalApplicant0037{Name: "同名核对员工"})
	d := x.register0037(t)
	v := x.fill0037(t, d)
	row := x.db.Client.HcmPerReview.Query().Where(hcmperreview.RevisionID(d.RevisionID), hcmperreview.Kind("NAME")).OnlyX(x.ctx)
	require.Equal(t, "PENDING", row.State)
	page := nameTaskPage28(t, x.checker.call(t, "enterprise-personnel/names/tasks", object{}, 200))
	require.Len(t, page.Items, 1)
	task := nameTask28(t, x.checker, page.Items[0].ReviewId)
	require.Len(t, task.Candidates, 1)
	require.Equal(t, first.PersonID, task.Candidates[0].CandidateId)
	require.NotEmpty(t, task.Originals)
	handler := adminserver.NewPersonnelHTTP(x.platform, x.db.Client, x.keys)
	x.platform.Materials = func(int64) data.SecretRepo { return x.store }
	x.http, x.reader.http, x.checker.http = handler, handler, handler
	decideName28(t, x.checker, task)
	for _, field := range []per.PhotoField{per.IDType, per.IDName, per.IDNumber, per.IDExpiry, per.CardNumber, per.CardBank, per.CardHolder} {
		v.verifyField0037(t, field)
	}
	approvalConfirm(t, v.reader, approvalAction(v.draft, "SUBMIT"))
}

// nameTaskPage28 按真实 protojson 数字字符串解码 HTTP 回包。
func nameTaskPage28(t *testing.T, raw object) *api.NameTaskPage {
	t.Helper()
	body, err := json.Marshal(raw)
	require.NoError(t, err)
	var out api.NameTaskPage
	require.NoError(t, protojson.Unmarshal(body, &out))
	return &out
}

// nameTask28 详情返回本候选的原件定位，测试不查询数据库猜资产号。
func nameTask28(t *testing.T, f *fixture, review int64) *api.NameTask {
	t.Helper()
	raw := f.call(t, nameTaskPath, object{"reviewId": fmt.Sprint(review)}, 200)
	body, err := json.Marshal(raw)
	require.NoError(t, err)
	var out api.NameTask
	require.NoError(t, protojson.Unmarshal(body, &out))
	return &out
}

// decideName28 逐件走正式核看入口，再提交带说明的异人结论。
func decideName28(t *testing.T, f *fixture, task *api.NameTask) {
	t.Helper()
	for _, file := range task.Originals {
		f.call(t, "enterprise-personnel/names/original", object{"reviewId": fmt.Sprint(task.ReviewId),
			"candidateId": fmt.Sprint(task.CandidateId), "assetId": fmt.Sprint(file.AssetId)}, 200)
	}
	f.call(t, "enterprise-personnel/names/decide", object{"reviewId": fmt.Sprint(task.ReviewId), "expected": fmt.Sprint(task.Version),
		"generation": task.Generation, "candidateId": fmt.Sprint(task.CandidateId), "verdict": "DIFFERENT",
		"reason": "已当面核对合成原件，确属异人", "requestId": rand.Text()}, 200)
}
