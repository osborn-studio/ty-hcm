// 启用名单同名候选经共用同名任务逐人核对，未核清不能启用，其他独立名单不受阻。
package server_test

import (
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"strconv"
	"testing"

	"github.com/stretchr/testify/require"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperemployment"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperperson"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperreview"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpertaskpool"
	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/app/admin/service/internal/perfile"
	adminserver "go-wind-admin/app/admin/service/internal/server"
)

// sameNameCase60 保存一次同名待核名单和候选员工。
type sameNameCase60 struct {
	x         *formal0037
	candidate *ent.HcmPerEmployment
	sent      object
	row       *ent.HcmPerReview
	task      *api.NameTask
}

// TestPER0060OpeningSameNameReview 同名待核未结论前整组不能启用，其他独立名单可完成。
func TestPER0060OpeningSameNameReview(t *testing.T) {
	c := newSameNameCase60(t)
	c.checkPending(t)
	c.checkIndependent(t)
	c.complete(t)
}

// newSameNameCase60 先建在册候选，再提交同名不同证件的启用名单。
func newSameNameCase60(t *testing.T) *sameNameCase60 {
	t.Helper()
	x := openingNameEnv60(t)
	grantOpeningName60(t, x)
	// 授予后重新登录，经办和核对会话使用最新授权代次。
	x.reader = reloginOpeningName60(t, x, x.reader)
	x.checker = reloginOpeningName60(t, x, x.checker)
	candidate := x.employ0037(t, formalApplicant0037{Name: "同名待核员工"})
	// 首管启用已授予经办和核对人的启用资格并发布启用模板与公司启用日。
	wireOpeningNameHTTP60(t, x)
	sent := submitOpeningName60(t, x, openingNameRow60("同名待核员工", "0007", "000099"))
	row := x.db.Client.HcmPerReview.Query().Where(hcmperreview.RevisionID(x.openingRevision60(t, sent)), hcmperreview.Kind("NAME")).OnlyX(x.ctx)
	return &sameNameCase60{x: x, candidate: candidate, sent: sent, row: row}
}

// checkPending 待核时只有独立核对人可见任务，整组同名未决不能启用。
func (c *sameNameCase60) checkPending(t *testing.T) {
	t.Helper()
	require.Equal(t, "PENDING", c.row.State)
	require.Equal(t, c.candidate.PersonID, *c.row.CandidateID)
	require.Equal(t, 1, c.x.db.Client.HcmPerTaskPool.Query().Where(hcmpertaskpool.ReviewID(c.row.ID), hcmpertaskpool.ClosedAtIsNil()).CountX(c.x.ctx))
	// 经办即使获同名核对权也不能接到自己经办组，独立核对人可见唯一任务。
	require.Empty(t, nameTaskPage28(t, c.x.reader.call(t, "enterprise-personnel/names/tasks", object{}, 200)).Items)
	page := nameTaskPage28(t, c.x.checker.call(t, "enterprise-personnel/names/tasks", object{}, 200))
	require.Len(t, page.Items, 1)
	c.task = nameTask28(t, c.x.checker, page.Items[0].ReviewId)
	require.Len(t, c.task.Candidates, 1)
	require.Equal(t, c.candidate.PersonID, c.task.Candidates[0].CandidateId)
	require.NotEmpty(t, c.task.Originals)
	// 同名无结论时整组拒绝启用。
	reviewOpeningName60(t, c.x, c.sent, 409)
}

// checkIndependent 另一自然人的独立名单不受同名组阻塞，可完成启用。
func (c *sameNameCase60) checkIndependent(t *testing.T) {
	t.Helper()
	before := c.x.db.Client.HcmPerEmployment.Query().CountX(c.x.ctx)
	other := submitOpeningName60(t, c.x, openingNameRow60("独立名单员工", "0009", "000098"))
	reviewOpeningName60(t, c.x, other, 200)
	require.Equal(t, before+1, c.x.db.Client.HcmPerEmployment.Query().CountX(c.x.ctx))
	require.Equal(t, 1, c.x.db.Client.HcmPerPerson.Query().Where(hcmperperson.DisplayName("独立名单员工")).CountX(c.x.ctx))
}

// complete 共用入口交回异人结论后原组可继续，且不重复建人。
func (c *sameNameCase60) complete(t *testing.T) {
	t.Helper()
	decideName28(t, c.x.checker, c.task)
	reviewOpeningName60(t, c.x, c.sent, 200)
	require.Equal(t, "PASSED", c.x.db.Client.HcmPerReview.GetX(c.x.ctx, c.row.ID).State)
	require.Equal(t, 1, c.x.db.Client.HcmPerPerson.Query().Where(hcmperperson.DisplayName("同名待核员工")).CountX(c.x.ctx))
	require.Equal(t, 1, c.x.db.Client.HcmPerEmployment.Query().Where(hcmperemployment.EmployerKey("co1"), hcmperemployment.PersonID(c.candidate.PersonID)).CountX(c.x.ctx))
}

// openingNameEnv60 复用正式启用前置，补同名核对权并接入共用任务入口。
func openingNameEnv60(t *testing.T) *formal0037 {
	t.Helper()
	x := startNameFormal0037(t)
	o := &originals21{approvalEnv: x.approvalEnv, store: x.store}
	x.store.Uses = data.UseGuard{Clock: o, Scopes: o.scopes}
	x.store.Reviewers = directory.DispatchNameReviewers
	return x
}

// wireOpeningNameHTTP60 在同名核对和启用接口上换用带仓储守卫的新处理器。
func wireOpeningNameHTTP60(t *testing.T, x *formal0037) {
	t.Helper()
	h := adminserver.NewPersonnelHTTP(x.platform, x.db.Client, x.keys)
	// 装配后改用带用途守卫的同名仓储，避免读取不经过保留期限判断。
	x.platform.Materials = func(int64) data.SecretRepo { return x.store }
	x.http, x.reader.http, x.checker.http = h, h, h
}

// reloginOpeningName60 刷新授权后的业务会话，旧令牌不得继续办理。
func reloginOpeningName60(t *testing.T, x *formal0037, old *fixture) *fixture {
	t.Helper()
	return perLoginHTTP(t, x.fixture, old.login)
}

// grantOpeningName60 给经办补同名核对权，验证经办仍不能接自己经办的同名组。
func grantOpeningName60(t *testing.T, x *formal0037) {
	t.Helper()
	perDirect(t, x.fixture, x.maker.User.UserID, "checkName")
}

// openingNameContent60 把自定义行写入已核准模板，每份名单只办一个自然人组。
func openingNameContent60(t *testing.T, row []string) string {
	t.Helper()
	raw, err := perfile.OpeningLayout.Template(nil)
	require.NoError(t, err)
	sheets, err := perfile.ReadWorkbook(raw)
	require.NoError(t, err)
	sheets[0].Rows = append(sheets[0].Rows, row)
	raw, err = perfile.Workbook(sheets)
	require.NoError(t, err)
	return base64.StdEncoding.EncodeToString(raw)
}

// openingNameRow60 新员工与在册候选同名但证件不同，需人工判异人。
func openingNameRow60(name, staffNo, document string) []string {
	return []string{name, "13800000009", "其他", document, staffNo, "co1", "4001", "4001", "post1", "全职", "pay2", "6800.00",
		"合成银行", "000000000002", "2020-01-03", "正式", "", "是", "是", ""}
}

// submitOpeningName60 从正式预检和提交入口创建待核组。
func submitOpeningName60(t *testing.T, x *formal0037, row []string) object {
	t.Helper()
	q := openingRequest60("rule-HISTORY", openingNameContent60(t, row))
	q["snapshot"] = x.reader.call(t, openingPath60+"preview", q, 200)["snapshot"]
	sent := x.reader.call(t, openingPath60+"submit", q, 200)
	require.Equal(t, "PENDING", sent["state"])
	return sent
}

// reviewOpeningName60 独立核对决定按原组与快照重放，不接收页面自造结果。
func reviewOpeningName60(t *testing.T, x *formal0037, sent object, want int) object {
	t.Helper()
	check := object{"objectId": "a", "requestId": rand.Text(), "groupId": sent["groupId"], "decision": "PASS", "snapshot": sent["snapshot"]}
	return x.checker.call(t, openingPath60+"review", check, want)
}

// openingRevision60 按待核组编号反查本次独立修订，不用组名猜版本。
func (x *formal0037) openingRevision60(t *testing.T, sent object) int64 {
	t.Helper()
	id, err := strconv.ParseInt(fmt.Sprint(sent["groupId"]), 10, 64)
	require.NoError(t, err)
	group := x.db.Client.HcmPerGroup.GetX(x.ctx, id)
	require.NotNil(t, group.RevisionID)
	return *group.RevisionID
}
