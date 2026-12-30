// 事项 58 回归只用正式 HTTP 和各自独立的合成账套。
package server_test

import (
	"crypto/rand"
	"encoding/json"
	"github.com/stretchr/testify/require"
	direct58 "go-wind-admin/app/admin/service/internal/data/ent/hcmdirectgrant"
	ev58 "go-wind-admin/app/admin/service/internal/data/ent/hcmperevidence"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/pkg/entgo/viewer"
	"testing"
	"time"
)

// TestPER58ProfileDesk 两端都可刷新，核对前不得把待审的证件作为现值。
func TestPER58ProfileDesk(t *testing.T) {
	x := startProfileNameFormal26(t)
	job := x.employ0037(t, formalApplicant0037{})
	profileNameHTTP26(x)
	before := x.current26(t, job.PersonID, "ID")
	tc := identityCase26{field: "ID", kind: "CN_ID", value: document0037(90)}
	q := identityInput26(t, tc, x.basisProfile26(t, job.PersonID, "ID"))
	sent := x.reader.call(t, profilePath26+"identity", q, 200)
	require.Equal(t, "PENDING", sent["state"])
	// 原员工已存在的工作和待审更正都不应影响全表。
	for _, f := range []*fixture{x.reader, x.checker} {
		f.call(t, approvalPath+"desk", object{"tab": "pending"}, 200)
	}
	require.Equal(t, before.ID, x.current26(t, job.PersonID, "ID").ID)
}

// TestPER58CrossDay 同一个取消申请跨过原离职日后给现经办补核入口。
func TestPER58CrossDay(t *testing.T) {
	x := startFormalWith0037(t, formalOptions0037{Extend: pageExitCatalog1})
	a := x.prepareExit52(t, x.employ0037(t, formalApplicant0037{}))
	a.issue52(t)
	q := entryAction(a.ready, "CANCEL_EXIT")
	q["reason"] = "人员继续任职"
	sent := approvalConfirm(t, a.reader, q)
	// 原截止已过，申请不能直接获批。
	a.choose0037(t, a.last.AddDate(0, 0, 1).Format(time.DateOnly))
	row := pageList1(t, a.reader, "exits", object{})
	linked := row["linked"].([]any)[0].(object)
	require.Equal(t, sent["caseId"], linked["caseId"])
	require.Contains(t, linked["actions"], "RECHECK_EXIT")
	require.Contains(t, row["situation"], "补核")
}

// TestPER58ExitProgress 系统待核项也需要按本次离职单展示进度。
func TestPER58ExitProgress(t *testing.T) {
	a, done := correctedExit5(t)
	row := pageList1(t, a.reader, "exits", object{"tab": "已离职"})
	require.Equal(t, done["caseId"], row["caseId"])
	require.Equal(t, "0/7", row["handover"])
}

// TestPER58LeftReport 终审后原经办离任，独立门店仍可以记录真实报到事实。
func TestPER58LeftReport(t *testing.T) {
	a := execution0017(t)
	a.revokeEntry0016(t)
	a.leftHandler58(t)
	code, out := postAs42(t, a.officer, "report", a.reportBody42(a.before.BusinessDate.Format(time.DateOnly), "门店记录当日到岗"))
	require.Equal(t, 200, code, out)
	require.Equal(t, "REPORTED", out["state"])
}

// leftHandler58 用原授权链和真实工作截止准备离任。
func (a *registeredExecution) leftHandler58(t *testing.T) {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	loc, err := time.LoadLocation(a.book.TimeZone)
	ensure(t, err)
	end, err := time.Parse(time.DateOnly, time.Now().In(loc).Format(time.DateOnly))
	ensure(t, err)
	p := db.HcmPerPerson.Create().SetTenantID(1).SetOriginBookID(1).SetRevisionID(a.before.ID).SetPersonKey("m1").
		SetPersonNo("old01").SetDisplayName("原经办").SetProofRef("verified").SetState("ACTIVE").SaveX(ctx)
	a.endedJob16(t, p.ID, end)
	// 核准的雇佣结束与当前账号原绑定终止分别有据。
	db.HcmPersonBinding.UpdateOneID(a.before.OwnerBindingID).SetEndedAt(time.Now().UTC()).AddVersion(1).ExecX(ctx)
	authorizeOnboard(t, a.approvalEnv, a.spec)
}

// TestPER58RestoreBeforeReview 乙从没有在职关系的新稿转入现值重认，不能继续使用自行录入的卡。
func TestPER58RestoreBeforeReview(t *testing.T) {
	x := startFormal0037(t)
	first := x.employ0037(t, formalApplicant0037{Card: "000012345678"})
	x.prepareApplicant0037(t, formalApplicant0037{Company: "co2", Existing: first.PersonID})
	v := x.fill0037(t, x.register0037(t))
	original := x.db.Client.HcmPerPerson.GetX(x.ctx, first.PersonID)
	require.NotEmpty(t, original.DisplayName)
	restore := x.pauseWork0035(first.ID)
	f := x.relogin0035(t, v)
	f.call(t, selfRead0037Path, object{"caseId": v.draft["caseId"]}, 401)
	f = x.relogin0035(t, v)
	// 完成重拍及本人重认后，已经提交的核验稿必须在恢复时退回。
	v.selfRead0037(t, f)
	v.resumePhotos0035(t, f, "SAME")
	v.selfDeclare0037(t, f, v.selfRead0037(t, f))
	require.Equal(t, "VERIFY", v.selfRead0037(t, f)["stage"])
	// 甲恢复工作后乙仍是未送审稿。
	restore()
	now := v.selfRead0037(t, f)
	require.Equal(t, "SUPPLEMENT", now["stage"])
	require.NotContains(t, now["allowed"], "bank.number")
	require.Equal(t, "000012345678", now["values"].(object)["bank.number"])
	require.Len(t, now["confirm"], 6)
}

// TestPER58CutList 不等本人访问，截止后经办列表即须显示待补交。
func TestPER58CutList(t *testing.T) {
	x := startFormal0037(t)
	first := x.employ0037(t, formalApplicant0037{})
	x.prepareApplicant0037(t, formalApplicant0037{Company: "co2", Existing: first.PersonID})
	v := x.fill0037(t, x.register0037(t))
	x.db.Client.HcmPerEmployment.Intercept(endWork0035(first.ID))
	out := x.reader.call(t, "enterprise-personnel/entries/list", object{"keyword": x.person.Name, "tab": "等员工"}, 200)
	require.Equal(t, "1", out["total"])
	require.Equal(t, "2", out["counts"].(object)["全部"])
	row := out["items"].([]any)[0].(object)
	require.Equal(t, "待补交", row["progress"])
	require.Equal(t, v.draft["caseId"], row["caseId"])
}

// TestPER58LegacyDesk 与旧员工补号相同的缺证档案，在独立核对前不得改变现值。
func TestPER58LegacyDesk(t *testing.T) {
	x := materialSession26(t)
	job := x.employ0037(t, formalApplicant0037{})
	removeProfiles60(t, x, job.PersonID, "ID")
	basis := x.basisProfile26(t, job.PersonID, "ID")
	receipt := x.legacyProof58(t, basis, "PROOF")
	// 未送审时双方均可刷新；补号只收证明、不收原件仍必须拒绝。
	x.checkLegacyDesk58(t)
	tc := identityCase26{field: "ID", kind: "CN_ID", value: document0037(90)}
	q := identityInput26(t, tc, basis)
	delete(q, "proof")
	delete(q, "extension")
	q["proofId"], q["proofEdition"] = receipt["assetId"], receipt["assetEdition"]
	x.reader.call(t, profilePath26+"identity", q, 409)
	// 补齐证件两面后允许使用此前归单的证明。
	x.legacyProof58(t, basis, "ID_BOTH")
	q["requestId"] = rand.Text()
	sent := x.reader.call(t, profilePath26+"identity", q, 200)
	require.Equal(t, "PENDING", sent["state"])
	x.checkLegacyDesk58(t)
}

// checkLegacyDesk58 证明归单前后，双方的待办查询均应可用。
func (x *formal0037) checkLegacyDesk58(t *testing.T) {
	for _, f := range []*fixture{x.reader, x.checker} {
		f.call(t, approvalPath+"desk", object{"tab": "pending"}, 200)
	}
}

// legacyProof58 证明与证件原件分别归入同一资料更正草稿。
func (x *formal0037) legacyProof58(t *testing.T, basis object, category string) object {
	raw := draftImage(t)
	base := cardUploadBase27(cardUpload27Input{personID: basis["personId"].(string), basis: basis["basis"].(string), requestID: rand.Text(), edition: 1, raw: raw})
	base["purpose"], base["category"] = "ID", category
	return runMaterialUpload27(t, x.reader, base, raw)
}

// TestPER58LockedHandoff 仅原实到期间可办后，核准的出勤交接才能原样接续。
func TestPER58LockedHandoff(t *testing.T) {
	var other *fixture
	f, report := blocked71(t, func(x *formal0037) { other = x.approvalAgent(t, "entry", "verify") })
	row := f.arrivalRow42(t, report)
	id := f.x.attendance0043(t, f.registeredExecution, row)
	q := f.stopPreview71(t)
	require.Equal(t, "TERMINATED", f.checker.call(t, approvalPath+"change", q, 200)["execution"])
	f.alignRetention71()
	old := f.db.Client.HcmPerDocket.GetX(f.x.ctx, f.docket.ID)
	other.call(t, reissuePath43, reissueRequest43(old), 409)
	// 仅撤锁，绝不将未结事项写成已结。
	lock := f.db.Client.HcmPerPeriodLock.Query().OnlyX(f.x.ctx)
	lock.Update().SetRevokedAt(time.Now().UTC()).AddVersion(1).ExecX(f.x.ctx)
	other.call(t, reissuePath43, reissueRequest43(old), 200)
	require.Equal(t, "PENDING", f.db.Client.HcmPerFollowup.GetX(f.x.ctx, id).Status)
	// 新单只接续同一个报到事项。
	var link perstore.ReissueBasis
	proof := f.db.Client.HcmPerEvidence.Query().Where(ev58.EventKey("ENTRY_REISSUE")).OnlyX(f.x.ctx)
	require.NoError(t, json.Unmarshal(proof.Basis, &link))
	require.Equal(t, []int64{id}, link.Unsettled)
}

// TestPER58CardName 先核全组工作与姓名读权，再按被换卡人姓名过滤。
func TestPER58CardName(t *testing.T) {
	c, item, _ := pendingAccess27(t)
	name := c.x.db.Client.HcmPerPerson.GetX(c.x.ctx, c.person).DisplayName
	require.NotEmpty(t, name)
	q := object{"tab": "pending", "matter": "银行卡核对", "keyword": name}
	desk := func(f *fixture) object { return f.call(t, approvalPath+"desk", q, 200) }
	require.Empty(t, desk(c.x.reader)["items"])
	page := desk(c.x.checker)
	require.Len(t, page["items"], 1)
	row := page["items"].([]any)[0].(object)
	require.Equal(t, name, row["employeeName"])
	require.Equal(t, item["reviewId"], row["resultRef"])
	require.NotContains(t, row, "staffNo")
	// 无关姓名、撤权后的准确姓名都不得命中。
	q["keyword"] = "其他员工"
	require.Empty(t, desk(c.x.checker)["items"])
	q["keyword"] = name
	revokeCardGrant27(t, c.x, "checker", cardGrants27{checker: c.checkGrant})
	require.Empty(t, desk(c.x.checker)["items"])
}

// TestPER58RehireRestore 跨公司复聘在乙单独立填写后，甲撤销离职，乙须改为本人重认。
func TestPER58RehireRestore(t *testing.T) {
	a, done := confirmedRehireWith51(t, restoreCatalog5)
	a.grant52(t, a.maker.User.UserID, "roster")
	a.prepareApplicant0037(t, formalApplicant0037{Company: "co2", Entry: a.today0037(), Existing: a.job.PersonID})
	v, f := a.selfOpen0035(t, a.register0037(t))
	view := v.selfRead0037(t, f)
	require.Contains(t, view["allowed"], "bank.number")
	current := (formalApplicant0037{Phone: "+8613900000399", Card: "000018888888"}).applicant0037(1)
	v.selfSave0037(t, f, changes58(t, view, current))
	v.retake51(t, f)
	v.selfDeclare0037(t, f, v.selfRead0037(t, f))
	// 还未送审，独立审批撤销甲的离职。
	sent := approvalConfirm(t, a.reader, correction53(done, ""))
	approvalConfirm(t, a.checker, approvalAction(sent, "APPROVE"))
	f = a.relogin0035(t, v)
	now := v.selfRead0037(t, f)
	require.Equal(t, "SUPPLEMENT", now["stage"])
	require.Equal(t, "000012345678", now["values"].(object)["bank.number"])
	require.Len(t, now["confirm"], 6)
}

// TestPER58NextDayRehire 跨截止日回到同人档案时，失效的工作不得让新单变成共用只读稿。
func TestPER58NextDayRehire(t *testing.T) {
	x := startFormalWith0037(t, formalOptions0037{Extend: restoreCatalog5})
	a := x.prepareExit52(t, x.employ0037(t, formalApplicant0037{}))
	a.grant52(t, a.account, "confirm_exit")
	renewEntry58(t, a)
	a.grant52(t, a.maker.User.UserID, "roster")
	a.issue52(t)
	a.confirm51(t)
	// 业务日已过原工作的最后一天，专号仍须按真实会话时限校验。
	a.prepareApplicant0037(t, formalApplicant0037{Existing: a.job.PersonID, Entry: a.today0037()})
	v, f := a.selfOpen0035(t, a.register0037(t))
	view := v.selfRead0037(t, f)
	require.Contains(t, view["allowed"], "bank.number")
	require.NotContains(t, view["values"], "bank.photo")
}

// changes58 与实际填写页面一致，只传入有变化的字段，必须包含新卡。
func changes58(t *testing.T, view object, current formalApplicant0037) map[string]string {
	t.Helper()
	values, _ := view["values"].(object)
	changes := current.details0037()
	for key, v := range changes {
		if values[key] == v {
			delete(changes, key)
		}
	}
	require.Contains(t, changes, "bank.number")
	return changes
}

// renewEntry58 日切前按真实流程替换当日失效的直授，保留次日发单资格。
func renewEntry58(t *testing.T, a *formalExit52) {
	t.Helper()
	old := a.db.Client.HcmDirectGrant.Query().Where(direct58.UserID(int64(a.maker.User.UserID)), direct58.ItemID("per.entry"), direct58.RevokedAtIsNil()).OnlyX(a.ctx)
	revokeGrant26(t, a.formal0037, object{"id": old.ID, "version": old.Version})
	a.grant52(t, a.maker.User.UserID, "entry")
}
