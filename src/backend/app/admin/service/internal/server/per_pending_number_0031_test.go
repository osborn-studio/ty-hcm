// 旧入口兼容回归。新办理按公司工号队列定案，不使用草稿里的候选号。
package server_test

import (
	"crypto/rand"
	"fmt"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/user"
	"go-wind-admin/pkg/entgo/viewer"
	"testing"
	"time"
)

// TestPER0031PendingNumber 送审前只显示余量结论，送审后显示本单真实留额状态。
func TestPER0031PendingNumber(t *testing.T) {
	a := approvalAt(t, func(items []object) []object { return grantOriginal0015(rosterItems(items)) }, "4001")
	ctx, db := viewer.NewSystemViewerContext(t.Context()), a.db.Client
	id := db.User.Query().Where(user.Username(a.reader.login["username"].(string))).OnlyIDX(ctx)
	perDirect(t, a.fixture, id, "roster")
	installSeat0032(t, a.fixture)
	onboardFixture(t, a)
	day := time.Now().UTC().Format(time.DateOnly)
	draft := a.noNumber0031(t, day)
	a.call(t, approvalPath+"publish", approvalRule(t, a.matchEnv, object{"mode": "PERSON", "personKey": "m2"}), 200)
	a.prepare0037(t)
	// 预览必须无写入，申请人和审批人不能获知拟发号码。
	p := a.reader.call(t, approvalPath+"preview", approvalAction(draft, "SUBMIT"), 200)
	if p["data"].(object)["staffNo"] != "可申请新工号" || db.HcmPerNumberHold.Query().ExistX(ctx) {
		t.Fatal("送审前不能预留或提前发号")
	}
	sent := approvalConfirm(t, a.reader, approvalAction(draft, "SUBMIT"))
	a.pendingNumber0031(t, day, "已预留工号名额")
	a.freezeNumber0037(t, "co1")
	a.pendingNumber0031(t, day, "工号待核")
	approvalConfirm(t, a.reader, approvalAction(sent, "WITHDRAW"))
}

// pendingNumber0031 不得用受理序或候选号代替待办结论。
func (a *approvalEnv) pendingNumber0031(t *testing.T, day, label string) {
	t.Helper()
	item := oneRoster(t, rosterQuery(t, a.reader, object{"day": day, "view": "PENDING"}))
	if item["staffNo"] != label || item["status"] != "PENDING" {
		t.Fatal("待入职号额或审批状态不符", item["staffNo"], item["status"])
	}
}

// noNumber0031 不发送工号和相应字段掩码，也不应被提示缺少工号。
func (a *approvalEnv) noNumber0031(t *testing.T, day string) object {
	t.Helper()
	q := draftCreate()
	q["updateMask"] = "arrivalDate,employerKey,relation,worksiteKey,positionKey,payGroup,quotaKey,occupancyKey"
	q["data"] = object{"arrivalDate": day, "employerKey": "co1", "relation": "full", "worksiteKey": "S1", "positionKey": "post1", "payGroup": "pay1", "quotaKey": "quota1", "occupancyKey": "occ1"}
	d := a.reader.call(t, draftPath+"create", q, 200)
	for _, name := range d["missing"].([]any) {
		if name == "staffNo" {
			t.Error("仍把手填工号当成必填项")
		}
	}
	// 仍走本次批准的席位和资料，不提供免审入口。
	a.policy(t, "APPROVAL", "occ1", object{"bookId": fmt.Sprint(a.book.ID), "company": "co1", "store": a.store, "sourceKey": "row-a", "sourceVersion": "1",
		"segmentNo": d["segmentNo"], "arrivalDate": day, "quota": "quota1", "unit": "unit1", "share": "share1", "amount": "1", "reserve": true})
	return a.reader.call(t, draftPath+"upload", draftFile(d, draftImage(t)), 200)
}

// TestPER0031TransferNumber 调入原件省略工号或带有已占的占位号，最终只发本公司下一号。
func TestPER0031TransferNumber(t *testing.T) {
	for _, kind := range []string{"missing", "occupied"} {
		t.Run(kind, func(t *testing.T) {
			a := transferSetup(t, true)
			operator := a.recoveryAgent(t)
			operator = perLoginHTTP(t, a.fixture, operator.login)
			a.allowPeriod(t, "", "")
			a.transferNumber0031(t, operator, kind)
		})
	}
}

// transferNumber0031 经办、接收、终审和执行全部使用实际原单和候选池。
func (a *transferEnv) transferNumber0031(t *testing.T, operator *fixture, kind string) {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	src := a.destination("co2")
	if kind == "missing" {
		delete(src, "staffNo")
	}
	draft := a.reader.call(t, transferPath+"create", a.sourceTarget0031(t, src), 200)
	seedMatrix12(t, a.approvalEnv, "co2")
	p := db.HcmPerPerson.Query().OnlyX(ctx)
	d := docket0015(t, a.approvalEnv, "transfer", p.PersonKey)
	db.HcmPerDocket.UpdateOne(d).SetOtherOrgID(4002).SetPersonID(p.ID).AddVersion(1).ExecX(ctx)
	// 沿用整单预留、两侧核验和跨公司实发断言。
	series0037(t, a.approvalEnv, db.HcmRevision.GetX(ctx, d.RevisionID), "co2")
	receiving0033(t, a)
	originalUse0033(t, a.termEnv)
	if kind == "occupied" {
		a.occupied0031(t, p)
	}
	sent := approvalConfirm(t, a.reader, approvalAction(draft, "SUBMIT"))
	a.transferSlots0033(t, d, p)
	executeMove0033(t, a, a.receiveMove0033(t, d, p, sent), operator)
}

// sourceTarget0031 调入核准件除工号外与原兼容流程相同。
func (a *transferEnv) sourceTarget0031(t *testing.T, target object) object {
	t.Helper()
	key, day := "move-"+rand.Text(), a.day.Format(time.DateOnly)
	spec := object{"bookId": fmt.Sprint(a.book.ID), "company": "co1", "employmentNo": a.job, "store": a.store, "axis": "TRANSFER",
		"effectiveOn": day, "service": "PER_TRANSFER", "authority": "LOCAL", "owner": "hr-office", "target": target}
	a.policy(t, "APPROVAL", "transfer-"+key, spec)
	a.policy(t, "APPROVAL", "occ2", object{"bookId": fmt.Sprint(a.book.ID), "company": "co2", "store": "4002", "sourceKey": key, "sourceVersion": "1",
		"segmentNo": "segment-02", "arrivalDate": day, "quota": "quota2", "unit": "unit2", "share": "share1", "amount": "1", "reserve": true})
	return object{"objectId": "a", "effectiveOn": day, "sourceKey": key, "sourceVersion": "1", "requestId": rand.Text()}
}

// occupied0031 另一名员工的实际旧号恰好与过时的客户端占位文本相同。
func (a *transferEnv) occupied0031(t *testing.T, p *ent.HcmPerPerson) {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	other := db.HcmPerPerson.Create().SetTenantID(p.TenantID).SetOriginBookID(p.OriginBookID).SetRevisionID(p.RevisionID).SetPersonKey("other-worker").
		SetPersonNo("P0031").SetDisplayName("另一名员工").SetState("ACTIVE").SetProofRef("prior").SaveX(ctx)
	db.HcmPerIdentifier.Create().SetTenantID(1).SetOriginBookID(a.book.ID).SetRevisionID(other.RevisionID).SetPersonID(other.ID).
		SetKind("STAFF").SetNamespace("co2").SetSourceKey("other-original").SetValueKey("0008").SetProofRef("worker").SetValidFrom(a.day).ExecX(ctx)
}
