// 同名核对的任务、原件、结论和送审必须能从正式入口连续完成。
package server_test

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/app/admin/service/internal/per"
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
	return startNameGrants28(t, extend, nil)
}

// startNameGrants28 正式切换前允许以原审批流程配置本例所需的额外核对来源。
func startNameGrants28(t *testing.T, extend func([]object) []object, more func(*approvalEnv)) *formal0037 {
	t.Helper()
	t.Setenv(legacySwitch18, "1")
	t.Setenv("PLAT_PER_MATERIAL_DIR", t.TempDir())
	dir := t.TempDir()
	t.Setenv("PLAT_PER_SOURCE_DIR", dir)
	// 目录扩展只影响动作清单，不绕过直授权限校验。
	options := formalOptions0037{Extend: extend}
	f := personnelFixture(t, options.catalog0037)
	id, login := bindEditor(t, f)
	for _, action := range []string{"entry", per.ConfigLoad, "upload", "withdraw", "verify"} {
		perDirect(t, f, id, action)
	}
	// 独立核对人由正式审批夹具建立，再授予配置确认和同名核对权。
	ctx := viewer.NewSystemViewerContext(t.Context())
	book := f.db.Client.HcmBook.Query().OnlyX(ctx)
	a := approvalChecker(t, &matchEnv{"4001", f, perLoginHTTP(t, f, login), book, dir})
	perDirect(t, f, a.account, per.ConfigConfirm)
	perDirect(t, f, a.account, "checkName")
	if more != nil {
		more(a)
	}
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
	row := pendingNameReview28(t, x, d)
	require.Equal(t, first.PersonID, *row.CandidateID)
	// 核对人从 HTTP 打开任务并确认候选及原件清单，再逐件核看交结论。
	task := openSingleNameTask28(t, x)
	require.Len(t, task.Candidates, 1)
	require.Equal(t, first.PersonID, task.Candidates[0].CandidateId)
	require.NotEmpty(t, task.Originals)
	nameHTTP28(x)
	decideName28(t, x.checker, task)
	verifyPhotoFields28(t, v)
	approvalConfirm(t, v.reader, approvalAction(v.draft, "SUBMIT"))
}

// openSingleNameTask28 从 HTTP 任务列表打开唯一待办并回读详情。
func openSingleNameTask28(t *testing.T, x *formal0037) *api.NameTask {
	t.Helper()
	page := nameTaskPage28(t, x.checker.call(t, "enterprise-personnel/names/tasks", object{}, 200))
	require.Len(t, page.Items, 1)
	return nameTask28(t, x.checker, page.Items[0].ReviewId)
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
