// 事项 56 用实际流程核准终审可见的免占依据与改期人名。
package server_test

import (
	"crypto/rand"
	"fmt"
	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperentryaccess"
	"go-wind-admin/app/admin/service/internal/identity"
	"strings"
	"testing"
	"time"
)

// TestPER56Exempt 新免占必须连同原因交终审。
func TestPER56Exempt(t *testing.T) {
	a := beginMove7(t, formalApplicant0037{})
	a.term7(t, "relation_change")
	a.advance7(t, 1)
	in := a.action7(1)
	in["relation"], in["occupy"], in["exemptReason"] = "LABOR", false, "按次结算的合成劳务"
	sent := a.send7(t, relationChange46, in)
	row := a.checker.call(t, comparePath, compareQuery(sent), 200)
	require.Equal(t, in["exemptReason"], row["comparison"].(object)["after"].(object)["exemptReason"])
}

// TestPER56Date 待办筛选与对照都可核对改期员工。
func TestPER56Date(t *testing.T) {
	x, v, original := rescheduleApproved41(t)
	day := original.EffectiveOn.AddDate(0, 0, -1).Format(time.DateOnly)
	sent := dateDeskItem41(t, x, v.submitDate41(t, original, day, "date-name"))
	row := x.checker.call(t, comparePath, compareQuery(sent), 200)
	require.NotEmpty(t, row["name"])
	list := x.checker.call(t, approvalPath+"desk", object{"tab": "pending", "keyword": row["name"]}, 200)
	require.NotEmpty(t, list["items"])
}

// TestPER56DraftList 从列表定位作废，不能只测创建回执。
func TestPER56DraftList(t *testing.T) {
	x := startFormal0037(t)
	q := pageDraftInput()
	q["content"].(object)["name"] = "合成草稿"
	got := x.reader.call(t, pageDraftPath+"create", q, 200)
	row := pageList1(t, x.reader, "entries", object{"tab": "待发起"})
	require.Equal(t, got["target"], row["draftTarget"])
	body := draftVoidBody(object{"target": row["draftTarget"]})
	x.reader.call(t, "enterprise-personnel/drafts/void", body, 200)
}

// TestPER56ReturnWork 已获重聘权限时详情可定位选中的已离职工作。
func TestPER56ReturnWork(t *testing.T) {
	x := startFormalWith0037(t, formalOptions0037{Extend: exitCatalog4})
	a := x.prepareExit52(t, x.employ0037(t, formalApplicant0037{}))
	a.grant52(t, x.account, "confirm_exit")
	a.grant52(t, x.maker.User.UserID, "handle")
	a.issue52(t)
	a.confirm51(t)
	x.day = x.today0037()
	// 独立样本将经办权限覆盖到位，避免推进业务日时授权先到期。
	extendNoteGrants12(t, x.approvalEnv)
	q := object{"day": x.day, "tab": "EXITED"}
	list := x.reader.call(t, dailyPath61+"list", q, 200)
	row := list["items"].([]any)[0].(object)
	require.Contains(t, row["actions"], "REHIRE")
	q["key"], q["snapshot"] = row["key"], list["snapshot"]
	detail := x.reader.call(t, dailyPath61+"detail", q, 200)
	require.Equal(t, a.job.EmploymentNo, detail["items"].([]any)[0].(object)["employmentNo"])
}

// TestPER56ExitDate 恢复后新安排仍按最新获批日展示。
func TestPER56ExitDate(t *testing.T) {
	a, done := correctedExit5(t)
	last := a.last.AddDate(0, 0, 4).Format(time.DateOnly)
	first := approvalConfirm(t, a.reader, correction53(done, last))
	approvalConfirm(t, a.checker, approvalAction(first, "APPROVE"))
	q := object{"tab": "待离职"}
	current := a.reader.call(t, "enterprise-personnel/exits/list", q, 200)
	change := entryAction(current["items"].([]any)[0].(object), "RESCHEDULE_EXIT")
	next := a.last.AddDate(0, 0, 3).Format(time.DateOnly)
	change["exitChange"], change["reason"] = object{"lastDay": next}, "合成二次改日"
	sent := approvalConfirm(t, a.reader, change)
	approvalConfirm(t, a.checker, approvalAction(sent, "APPROVE"))
	out := a.reader.call(t, "enterprise-personnel/exits/list", q, 200)
	require.Equal(t, next, out["items"].([]any)[0].(object)["effectiveOn"])
}

// TestPER56Cleared 彻底清除的旧证件不得阻断恢复后的补件。
func TestPER56Cleared(t *testing.T) {
	a, done := clearedExit55(t)
	sent := approvalConfirm(t, a.reader, correction53(done, ""))
	approvalConfirm(t, a.checker, approvalAction(sent, "APPROVE"))
	tx, err := a.db.Client.Tx(a.ctx)
	require.NoError(t, err)
	defer func() { require.NoError(t, tx.Rollback()) }()
	// 不经授权读取原文，只核对缺证件时种类也不再冒充有效。
	kind, err := (data.SecretRepo{}).DailyKind(a.ctx, tx, a.job)
	require.NoError(t, err)
	require.Empty(t, kind)
}

// TestPER56RosterMarker 核准名单产生可追溯的核对标记，同名异人必须逐人复核。
func TestPER56RosterMarker(t *testing.T) {
	x := openingNameEnv60(t)
	old := openFirst60(t, x)
	wireOpeningNameHTTP60(t, x)
	row := openingNameRow60("合成上级", "0007", "000099")
	sent := submitOpeningName60(t, x, row)
	page := nameTaskPage28(t, x.checker.call(t, "enterprise-personnel/names/tasks", object{}, 200))
	require.Len(t, page.Items, 1)
	require.Equal(t, old.PersonID, page.Items[0].CandidateId)
	reviewOpeningName60(t, x, sent, 409)
	nameTask28(t, x.checker, page.Items[0].ReviewId)
	finishRoster60(t, x, page.Items[0], sent)
}

// TestPER56Followup 日程、假期等人工系统事项完成后仍能按原版更正。
func TestPER56Followup(t *testing.T) {
	c := followupIssue51(t)
	draft := c.reader.call(t, issuePath50, c.issueInput50(t), 200)
	sent := approvalConfirm(t, c.reader, approvalAction(draft, "SUBMIT"))
	ready := approvalConfirm(t, c.checker, approvalAction(sent, "APPROVE"))
	c.actualCut51(t)
	approvalConfirm(t, c.officer, entryAction(ready, "CONFIRM_EXIT"))
	perDirect(t, c.fixture, c.userID, "handle")
	query := object{"caseId": draft["caseId"]}
	// 查看当前版本的交接依据。
	rows := postFollowup38(t, c.reader, followupCall38{"detail", query}, 200)["items"].([]any)
	require.Len(t, rows, 7)
	for _, v := range rows {
		row := v.(object)
		t.Log("系统交接", row["kind"])
		q := object{"caseId": draft["caseId"], "followupId": row["id"], "expectedEdition": row["edition"], "expectedVersion": row["version"], "proofRef": "original-check", "requestId": rand.Text()}
		closed := postFollowup38(t, c.reader, followupCall38{"close", q}, 200)
		q["expectedVersion"], q["proofRef"], q["correctionKey"], q["requestId"] = closed["version"], "latest-check", rand.Text(), rand.Text()
		corrected := postFollowup38(t, c.reader, followupCall38{"correct", q}, 200)
		require.Equal(t, row["id"], corrected["priorId"])
	}
}

// TestPER56Completed 员工入职后只查本单工资，不能带出审批内容。
func TestPER56Completed(t *testing.T) {
	x := startFormal0037(t)
	x.prepareApplicant0037(t, formalApplicant0037{})
	d := x.register0037(t)
	v, ap := x.approve0037(t, d)
	x.arrive0037(t, v, ap)
	acc := x.db.Client.HcmPerEntryAccess.Query().Where(hcmperentryaccess.CaseID(d.CaseID), hcmperentryaccess.StateNEQ("INVALID")).OnlyX(x.ctx)
	f := x.selfLogin0037(t, v, identity.EntryScope{User: uint32(acc.UserID)})
	view := v.selfRead0037(t, f)
	require.Equal(t, "COMPLETED", view["stage"])
	require.NotEmpty(t, view["offer"])
	require.Equal(t, "6300.00", view["offer"].(object)["amount"])
	require.Empty(t, view["offer"].(object)["payGroup"])
}

// TestPER56Archive 已取消的原单仅由有权的经办在保留期内按原件查看并回执。
func TestPER56Archive(t *testing.T) {
	x := startFormal0037(t)
	v := x.fill0037(t, x.register0037(t))
	x.cancelDraft43(t, v.d)
	q := object{"caseId": fmt.Sprint(v.d.CaseID), "purpose": "DETAIL"}
	got := x.reader.call(t, verifyPath+"read", q, 200)
	require.NotEmpty(t, got["values"])
	// 证件号和卡号默认遮住，点「查看」才给完整内容。
	requireMasked16(t, got, map[string]string{"identity.number": x.person.Identity, "bank.number": x.person.Card})
	require.Equal(t, x.person.Identity, x.entryMask16(t, q, "identity.number"))
	require.Equal(t, x.person.Card, x.entryMask16(t, q, "bank.number"))
	// 按本单详情用途检查原件及查看限制。
	require.Len(t, got["originals"], 2)
	require.Empty(t, got["items"])
	f := got["originals"].([]any)[0].(object)
	arg := object{"caseId": q["caseId"], "assetId": f["assetId"], "edition": f["edition"]}
	x.checker.call(t, verifyPath+"material/view", arg, 403)
	arg["readKey"] = x.reader.call(t, verifyPath+"material/view", arg, 200)["readKey"]
	x.reader.call(t, verifyPath+"material/shown", arg, 200)
}

// TestPER56Cut 本人查看已完成单据仍受当前工作的有效截止约束。
func TestPER56Cut(t *testing.T) {
	x := startFormalWith0037(t, formalOptions0037{Extend: exitCatalog4})
	a := x.prepareExit52(t, x.employ0037(t, formalApplicant0037{}))
	a.grant52(t, x.account, "confirm_exit")
	a.issue52(t)
	a.confirm51(t)
	tx, err := x.db.Client.Tx(x.ctx)
	require.NoError(t, err)
	defer func() { require.NoError(t, tx.Rollback()) }()
	row := tx.HcmPerDocket.Query().Where(hcmperdocket.Kind("ENTRY"), hcmperdocket.RevisionID(a.job.RevisionID)).OnlyX(x.ctx)
	hidden, err := (identity.EntryCut{Tenant: row.TenantID, At: a.last.AddDate(0, 0, 2)}).Ended(x.ctx, tx.Client(), []int64{row.CaseID})
	require.NoError(t, err)
	require.True(t, hidden[row.CaseID])
}

// TestPER56OrgPreview 新申请预览列出单据但不能执行或泄露个人资料。
func TestPER56OrgPreview(t *testing.T) {
	x := orgScenario(t)
	id := x.open(t)
	structuralRequest(t, x, id, "DISABLE")
	registerDocket(t, x, docketOwner(t, x), orgDocket{store: int64(id.(float64)), state: "DRAFT"})
	tree := x.call(t, treeRoute, nil, 200)
	q := object{"requestKey": rand.Text(), "guardVersion": tree["guardVersion"], "change": object{"action": "DISABLE", "orgId": id, "effectiveOn": x.tomorrow, "reason": "停止运营"}}
	reply := x.call(t, uxPreview, q, 200)
	require.Equal(t, "BLOCKED", reply["route"])
	review := reply["review"].(object)
	require.Equal(t, tree["guardVersion"], review["guardVersion"])
	require.Contains(t, fmt.Sprint(review["warnings"]), "入职")
	require.NotContains(t, fmt.Sprint(reply), "reg-DRAFT")
	x.call(t, uxApply, q, 409)
}

// TestPER56OrgSettled 在职名单已核对入册的原单不再算待核实，影响名单只列仍在办的入职单及日期。
func TestPER56OrgSettled(t *testing.T) {
	x := startFormal0037(t)
	x.manager0037(t)
	d := x.register0037(t)
	// 名单原单的步骤停在核对，是否办结以执行回执为准。
	opening := x.db.Client.HcmPerDocket.Query().Where(hcmperdocket.Kind("REVIEW")).OnlyX(x.ctx)
	require.Equal(t, "REVIEW", opening.Stage)
	require.Equal(t, opening.OrgID, x.db.Client.HcmPerDocket.GetX(x.ctx, d.ID).OrgID)
	tree := x.call(t, treeRoute, nil, 200)
	q := object{"requestKey": rand.Text(), "guardVersion": tree["guardVersion"], "change": object{"action": "DISABLE", "orgId": opening.OrgID, "effectiveOn": x.day, "reason": "停止运营"}}
	reply := x.call(t, uxPreview, q, 200)
	require.Equal(t, "BLOCKED", reply["route"])
	warnings := reply["review"].(object)["warnings"].([]any)
	require.Equal(t, []any{"待核实入职单 1 · 计划日期 " + x.day}, warnings)
}

// TestPER56OpeningEntry 正式身份证与启用模板的两种类别指向同一人，已发单必须拦住送核。
func TestPER56OpeningEntry(t *testing.T) {
	x := openingNameEnv60(t)
	first := x.employ0037(t, formalApplicant0037{})
	person := x.person
	x.prepareApplicant0037(t, formalApplicant0037{Company: "co2", Existing: first.PersonID})
	x.register0037(t)
	wireOpeningNameHTTP60(t, x)
	row := openingNameRow60(person.Name, "0009", person.Identity)
	row[1], row[2], row[13] = strings.TrimPrefix(person.Phone, "+86"), "身份证", person.Card
	q := openingRequest60("rule-HISTORY", openingNameContent60(t, row))
	q["snapshot"] = x.reader.call(t, openingPath60+"preview", q, 200)["snapshot"]
	x.reader.call(t, openingPath60+"submit", q, 409)
}

// TestPER56RenamedCandidate 在职员工合法改名后，已批待到岗单也必须重派同名核对。
func TestPER56RenamedCandidate(t *testing.T) {
	x := startProfileNameFormal26(t)
	job := x.employ0037(t, formalApplicant0037{})
	name := "合成待到岗重名"
	x.prepareApplicant0037(t, formalApplicant0037{Name: name})
	d := x.register0037(t)
	x.approve0037(t, d)
	profileNameHTTP26(x)
	q := x.identityInputFor26(t, job.PersonID, "NAME", object{"value": name})
	sent := x.reader.call(t, profilePath26+"identity", q, 200)
	approvalConfirm(t, x.checker, approvalAction(sent, "APPROVE"))
	require.Equal(t, name, x.db.Client.HcmPerPerson.GetX(x.ctx, job.PersonID).DisplayName)
	rows := activeNameRows28(t, x, d.RevisionID)
	require.Len(t, rows, 1)
	requireReissuedRow28(t, x, d, rows[0])
}

// TestPER56ReturnCut 乙退回到新修订后甲截止，不得因原审批代次使乙的员工与经办无法打开。
func TestPER56ReturnCut(t *testing.T) {
	x := startFormal0037(t)
	first := x.employ0037(t, formalApplicant0037{})
	x.prepareApplicant0037(t, formalApplicant0037{Company: "co2", Existing: first.PersonID})
	v := x.fill0037(t, x.register0037(t))
	v.verifyAllEntries37(t)
	sent := approvalConfirm(t, v.reader, approvalAction(v.draft, "SUBMIT"))
	v.view(t, v.checker, sent)
	q := approvalAction(sent, "RETURN")
	q["reason"] = "请复核原件"
	approvalConfirm(t, v.checker, q)
	// 日界前后均从正式本人入口重新装载。
	f := x.relogin0035(t, v)
	old := v.selfRead0037(t, f)
	x.db.Client.HcmPerEmployment.Intercept(endWork0035(first.ID))
	t.Run("经办回读", func(t *testing.T) { x.reader.call(t, pageEntries1, object{}, 200) })
	f.call(t, selfRead0037Path, object{"caseId": old["caseId"]}, 401)
	v.retake0035(t, x.relogin0035(t, v), old)
}
