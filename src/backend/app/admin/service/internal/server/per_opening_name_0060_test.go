// 启用名单同名候选经共用同名任务逐人核对，未核清不能启用，其他独立名单不受阻。
package server_test

import (
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"strconv"
	"testing"
	"time"

	"context"
	"github.com/stretchr/testify/require"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperemployment"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperinvolvement"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperperson"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperreview"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpersecret"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpertaskpool"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperviewlog"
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
	require.Nil(t, c.task.Roster)
	// 仅打开资料未查阅候选原件，不能先作异人结论。
	rosterDecision60(t, c.x, c.task, 409)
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
	people := c.x.db.Client.HcmPerPerson.Query().Where(hcmperperson.DisplayName("同名待核员工")).IDsX(c.x.ctx)
	require.Len(t, people, 2)
	require.Contains(t, people, c.candidate.PersonID)
	require.Equal(t, 1, c.x.db.Client.HcmPerPerson.Query().Where(hcmperperson.DisplayName("同名待核员工"), hcmperperson.IDNEQ(c.candidate.PersonID)).CountX(c.x.ctx))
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

// openingNameContent60 把自定义行按顺序写入已核准模板，第一行数据是第 2 行。
func openingNameContent60(t *testing.T, rows ...[]string) string {
	t.Helper()
	raw, err := perfile.OpeningLayout.Template(nil)
	require.NoError(t, err)
	sheets, err := perfile.ReadWorkbook(raw)
	require.NoError(t, err)
	sheets[0].Rows = append(sheets[0].Rows, rows...)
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

// TestPER0060OpeningRosterReview 双方都没有照片时，缺号码、未打开和依据变化均拒绝出结论。
func TestPER0060OpeningRosterReview(t *testing.T) {
	x := openingNameEnv60(t)
	old := legacyOpening60(t, x)
	checkOpeningArchive60(t, x, old)
	wireOpeningNameHTTP60(t, x)
	sent := submitOpeningName60(t, x, openingNameRow60("合成上级", "0007", "000099"))
	page := nameTaskPage28(t, x.checker.call(t, "enterprise-personnel/names/tasks", object{}, 200))
	require.Len(t, page.Items, 1)
	task := page.Items[0]
	require.Equal(t, old.PersonID, task.CandidateId)
	require.Nil(t, task.Roster)
	// 登录后只列出任务不能留下打开凭证。
	require.Empty(t, x.db.Client.HcmPerViewLog.Query().Where(hcmperviewlog.ReviewID(task.ReviewId)).AllX(x.ctx))
	rosterDecision60(t, x, task, 409)
	checkRosterUnreadable60(t, x, task)
	checkRosterMissing60(t, x, task)
	reviewOpeningName60(t, x, sent, 409)
	// 旧档补齐已核号码后，原来的打开记录不能代替本次查阅。
	supplyMarker60(t, x, old)
	rosterDecision60(t, x, task, 409)
	finishRoster60(t, x, task, sent)
	checkOpeningArchive60(t, x, old)
}

// checkOpeningArchive60 核证从真实启用结果关联人员，办理前后原名单均不补写入职状态或人员号。
func checkOpeningArchive60(t *testing.T, x *formal0037, old *ent.HcmPerEmployment) {
	t.Helper()
	doc := x.db.Client.HcmPerDocket.Query().Where(hcmperdocket.RevisionID(old.RevisionID)).OnlyX(x.ctx)
	require.Equal(t, "REVIEW", doc.Kind)
	require.Equal(t, "REVIEW", doc.Stage)
	require.Nil(t, doc.PersonID)
}

// checkRosterMissing60 有原名册和在职经历但无已核证件标记，两种结论都拒绝。
func checkRosterMissing60(t *testing.T, x *formal0037, task *api.NameTask) {
	t.Helper()
	detail := nameTask28(t, x.checker, task.ReviewId)
	require.Empty(t, detail.Originals)
	checkOpeningRoster60(t, x, detail, "UNKNOWN")
	rosterDecision60(t, x, task, 409)
	q := rosterOpinion60(task)
	q["verdict"] = "SAME"
	x.checker.call(t, "enterprise-personnel/names/decide", q, 409)
	row := x.db.Client.HcmPerReview.GetX(x.ctx, task.ReviewId)
	require.Equal(t, "PENDING", row.State)
	require.Nil(t, row.ProofID)
}

// supplyMarker60 用原册已核号码模拟有人员标识的旧档，不用 STAFF 号替代。
func supplyMarker60(t *testing.T, x *formal0037, old *ent.HcmPerEmployment) {
	t.Helper()
	marker, err := x.store.Keys.DocumentMarker("OTHER", []byte("00ZK007"))
	require.NoError(t, err)
	x.db.Client.HcmPerIdentifier.Create().SetTenantID(1).SetOriginBookID(old.OriginBookID).SetRevisionID(old.RevisionID).
		SetPersonID(old.PersonID).SetKind("VERIFIED").SetNamespace("OTHER").SetSourceKey("verify").SetValueKey(marker).
		SetValidFrom(time.Now().UTC().AddDate(0, 0, -1)).SetProofRef(old.RelationProof).ExecX(x.ctx)
}

// rosterOpinion60 只提交人工意见和任务定位，核对依据全部由服务端取得。
func rosterOpinion60(task *api.NameTask) object {
	return object{"reviewId": fmt.Sprint(task.ReviewId), "candidateId": fmt.Sprint(task.CandidateId), "generation": task.Generation,
		"expected": fmt.Sprint(task.Version), "verdict": "DIFFERENT", "reason": "原名册、证件号码核对结果与工号经历证明是两人", "requestId": rand.Text()}
}

// rosterDecision60 同一任务每次使用独立命令，避免重放掩盖证据变化。
func rosterDecision60(t *testing.T, x *formal0037, task *api.NameTask, want int) {
	t.Helper()
	x.checker.call(t, "enterprise-personnel/names/decide", rosterOpinion60(task), want)
}

// finishRoster60 两次实际打开均只留资料记录，核清后原待核组才可采用。
func finishRoster60(t *testing.T, x *formal0037, task *api.NameTask, sent object) {
	t.Helper()
	detail := nameTask28(t, x.checker, task.ReviewId)
	require.Empty(t, detail.Originals)
	checkOpeningRoster60(t, x, detail, "DIFFERENT")
	logs := x.db.Client.HcmPerViewLog.Query().Where(hcmperviewlog.ReviewID(task.ReviewId)).AllX(x.ctx)
	require.Len(t, logs, 2)
	for _, log := range logs {
		require.Equal(t, "NAME_ROSTER", log.FieldCode)
		require.Nil(t, log.AssetID)
		require.Equal(t, "OPENED", log.Phase)
	}
	// 两名相同姓名的员工各自有一份工作，原档仍属于旧员工。
	rosterDecision60(t, x, detail, 200)
	checkRosterRevoked60(t, x, sent)
	require.Equal(t, "APPLIED", reviewOpeningName60(t, x, sent, 200)["state"])
	require.Equal(t, 2, x.db.Client.HcmPerPerson.Query().Where(hcmperperson.DisplayName("合成上级")).CountX(x.ctx))
	require.Equal(t, 2, x.db.Client.HcmPerEmployment.Query().CountX(x.ctx))
	require.Equal(t, 1, x.db.Client.HcmPerInvolvement.Query().Where(hcmperinvolvement.RevisionID(task.RevisionId), hcmperinvolvement.RoleCode("HANDLER")).CountX(x.ctx))
}

// checkRosterUnreadable60 密封名单损坏时不能使用无照片例外，也不能留下已看记录。
func checkRosterUnreadable60(t *testing.T, x *formal0037, task *api.NameTask) {
	t.Helper()
	db := x.db.Client
	sheet := db.HcmPerSecret.Query().Where(hcmpersecret.CaseID(task.CaseId), hcmpersecret.Item("TEMP")).OnlyX(x.ctx)
	require.NotNil(t, sheet.Cipher)
	db.HcmPerSecret.UpdateOneID(sheet.ID).SetCipher([]byte("损坏的合成名单")).ExecX(x.ctx)
	x.checker.call(t, nameTaskPath, object{"reviewId": fmt.Sprint(task.ReviewId)}, 503)
	require.Zero(t, db.HcmPerViewLog.Query().Where(hcmperviewlog.ReviewID(task.ReviewId)).CountX(x.ctx))
	db.HcmPerSecret.UpdateOneID(sheet.ID).SetCipher(*sheet.Cipher).ExecX(x.ctx)
}

// checkRosterRevoked60 启用核对权仍在但同名核对人失权，旧结论不能放行。
func checkRosterRevoked60(t *testing.T, x *formal0037, sent object) {
	t.Helper()
	b := &crossBook60{x: x}
	b.revokeIn(t, x.book.ID, x.checkerHR.User.UserID, "checkName")
	reviewOpeningName60(t, x, sent, 409)
	require.Equal(t, 1, x.db.Client.HcmPerEmployment.Query().CountX(x.ctx))
	b.restoreIn(t, x.book.ID, x.checkerHR.User.UserID, "checkName")
}

// checkOpeningRoster60 资料只取当前候选获准名册、真实号码比对和实际雇佣，不以工号替代号码。
func checkOpeningRoster60(t *testing.T, x *formal0037, detail *api.NameTask, comparison string) {
	t.Helper()
	old := x.db.Client.HcmPerEmployment.Query().Where(hcmperemployment.PersonID(detail.CandidateId)).OnlyX(x.ctx)
	roster := detail.GetRoster()
	require.NotNil(t, roster)
	require.Equal(t, "REVIEW", roster.Source)
	require.Equal(t, old.RevisionID, roster.SourceRevision)
	require.NotEqual(t, detail.RevisionId, roster.SourceRevision)
	require.Equal(t, comparison, roster.Comparison)
	require.Len(t, roster.History, 1)
	require.Equal(t, old.EmploymentNo, roster.History[0].EmploymentNo)
	require.Equal(t, old.ValidFrom.Format(time.DateOnly), roster.History[0].ValidFrom)
	require.Empty(t, roster.History[0].ValidUntil)
}

// legacyOpening60 仅在构造无核对记录的存量档时省略旧系统没有的标记，从不删除或更改历史。
func legacyOpening60(t *testing.T, x *formal0037) *ent.HcmPerEmployment {
	t.Helper()
	// 仅旧档初始化缺标记，随后补录必须走真实写入并接受唯一约束。
	legacy := true
	defer func() { legacy = false }()
	x.db.Client.HcmPerIdentifier.Use(func(next ent.Mutator) ent.Mutator {
		return ent.MutateFunc(func(ctx context.Context, m ent.Mutation) (ent.Value, error) {
			if v, ok := m.(*ent.HcmPerIdentifierMutation); ok && v.Op().Is(ent.OpCreate) {
				if k, _ := v.SourceKey(); legacy && k == "opening" {
					return &ent.HcmPerIdentifier{}, nil
				}
			}
			return next.Mutate(ctx, m)
		})
	})
	return openFirst60(t, x)
}
