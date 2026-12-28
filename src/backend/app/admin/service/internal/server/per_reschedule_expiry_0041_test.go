// 改期证件有效期重核须先看原件，结论按新日期和照片版本追加且不改原核验行。
package server_test

import (
	"fmt"
	"github.com/stretchr/testify/require"
	instruction "go-wind-admin/app/admin/service/internal/data/ent/hcmperinstruction"
	s "go-wind-admin/app/admin/service/internal/data/ent/hcmperseat"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	"go-wind-admin/app/admin/service/internal/per"
)

// TestPER0041ExpiryRecheckHTTP 新日更晚先 CHECK_EXPIRY，看原件重核后放行可回读。
func TestPER0041ExpiryRecheckHTTP(t *testing.T) {
	x, v, original := rescheduleApproved41(t)
	day := original.EffectiveOn.AddDate(0, 0, 1).Format(time.DateOnly)
	q := object{"caseId": fmt.Sprint(original.CaseID), "revisionId": fmt.Sprint(original.RevisionID), "day": day,
		"reason": "员工实际到店日变化", "requestId": "date-expiry-submit"}
	preview := v.reader.call(t, "enterprise-personnel-reschedule/preview", object{
		"caseId": q["caseId"], "revisionId": q["revisionId"], "day": day, "requestId": "date-expiry-pv"}, 200)
	if preview["action"] != "CHECK_EXPIRY" {
		t.Fatal("新日更晚未要求重核证件", preview)
	}
	v.reader.call(t, "enterprise-personnel-reschedule/submit", q, 409)
	if n := x.db.Client.HcmPerDocket.Query().Where(d.Kind("ENTRY_DATE")).CountX(x.ctx); n != 0 {
		t.Fatal("缺少重核结论却建了改期子单", n)
	}
	expiry := object{"caseId": q["caseId"], "revisionId": q["revisionId"], "day": day, "conclusion": "CURRENT", "requestId": "date-expiry-recheck"}
	// 没有有权核验的 HR 资格不能下结论，没看原件也不能下结论。
	v.checker.call(t, "enterprise-personnel-reschedule/expiry", expiry, 403)
	v.reader.call(t, "enterprise-personnel-reschedule/expiry", expiry, 409)
	x.checkExpiryLookup41(t, v, original, day)
}

// checkExpiryLookup41 看原件后重核成功，原核验行不动，换日不再沿用。
func (x *formal0037) checkExpiryLookup41(t *testing.T, v *intake0035, original *ent.HcmPerDocket, day string) {
	t.Helper()
	d := x.db.Client.HcmPerDocket.GetX(x.ctx, original.ID)
	photo, err := data.CurrentPhoto(d, per.IDExpiry, original.EffectiveOn.Format(time.DateOnly), "MANUAL")
	ensure(t, err)
	body := v.reader.call(t, verifyPath+"material/view", object{
		"caseId": fmt.Sprint(original.CaseID), "assetId": fmt.Sprint(photo.Asset), "edition": fmt.Sprint(photo.Edition)}, 200)
	key := fmt.Sprint(body["readKey"])
	v.reader.call(t, verifyPath+"material/shown", object{
		"caseId": fmt.Sprint(original.CaseID), "assetId": fmt.Sprint(photo.Asset), "edition": fmt.Sprint(photo.Edition), "readKey": key}, 200)
	x.replayExpiry41(t, v, original, day)
	x.previewExpiry41(t, v, original, day)
	x.delayExpiry41(t, v, original, day)
}

// replayExpiry41 同号重放只取第一次受理的结论，更换结论必须冲突。
func (x *formal0037) replayExpiry41(t *testing.T, v *intake0035, original *ent.HcmPerDocket, day string) {
	t.Helper()
	before := x.db.Client.HcmPerReview.Query().AllX(x.ctx)
	expiry := object{"caseId": fmt.Sprint(original.CaseID), "revisionId": fmt.Sprint(original.RevisionID), "day": day,
		"conclusion": "CURRENT", "requestId": "date-expiry-recheck"}
	got := v.reader.call(t, "enterprise-personnel-reschedule/expiry", expiry, 200)
	if got["day"] != day || got["conclusion"] != "CURRENT" {
		t.Fatal("重核回执不符", got)
	}
	// 同一请求只受理一次，旧修订核验仍保持原样。
	again := v.reader.call(t, "enterprise-personnel-reschedule/expiry", expiry, 200)
	if again["day"] != got["day"] || again["conclusion"] != got["conclusion"] {
		t.Fatal("重放回读结果不符", again)
	}
	x.compareReviews41(t, before)
	// 同一请求换结论必须冲突。
	changed := object{"caseId": expiry["caseId"], "revisionId": expiry["revisionId"], "day": day, "conclusion": "EXPIRED",
		"reason": "已核对原件，补办凭据符合要求", "requestId": expiry["requestId"]}
	v.reader.call(t, "enterprise-personnel-reschedule/expiry", changed, 409)
}

// compareReviews41 证据只追加，原有核验状态和代次保持不变。
func (x *formal0037) compareReviews41(t *testing.T, before []*ent.HcmPerReview) {
	t.Helper()
	after := x.db.Client.HcmPerReview.Query().AllX(x.ctx)
	if len(after) != len(before) {
		t.Fatal("重核改写了原核验行", len(before), len(after))
	}
	for i := range before {
		if before[i].State != after[i].State || before[i].Generation != after[i].Generation || before[i].Version != after[i].Version {
			t.Fatal("原核验行发生变化", before[i].ID)
		}
	}
	if n := x.db.Client.HcmPerEvidence.Query().CountX(x.ctx); n < 1 {
		t.Fatal("重核结论未追加证据", n)
	}
}

// previewExpiry41 重核只对同一新日期有效。
func (x *formal0037) previewExpiry41(t *testing.T, v *intake0035, original *ent.HcmPerDocket, day string) {
	t.Helper()
	// 重核后原请求可预览并提交，新日期另需重核。
	pv := v.reader.call(t, "enterprise-personnel-reschedule/preview", object{
		"caseId": fmt.Sprint(original.CaseID), "revisionId": fmt.Sprint(original.RevisionID), "day": day, "requestId": "date-expiry-pv2"}, 200)
	if pv["action"] != "PLAN" {
		t.Fatal("重核后预览仍未放行", pv)
	}
	next := original.EffectiveOn.AddDate(0, 0, 2).Format(time.DateOnly)
	pv2 := v.reader.call(t, "enterprise-personnel-reschedule/preview", object{
		"caseId": fmt.Sprint(original.CaseID), "revisionId": fmt.Sprint(original.RevisionID), "day": next, "requestId": "date-expiry-pv3"}, 200)
	if pv2["action"] != "CHECK_EXPIRY" {
		t.Fatal("换日仍沿用旧重核结论", pv2)
	}
	// 已过期仍通过必须写明原因。
	v.reader.call(t, "enterprise-personnel-reschedule/expiry", object{
		"caseId": fmt.Sprint(original.CaseID), "revisionId": fmt.Sprint(original.RevisionID), "day": next,
		"conclusion": "EXPIRED", "requestId": "date-expiry-expired"}, 400)
}

// delayExpiry41 推迟后释放新日以前的预占，剩余日期沿用原单位。
func (x *formal0037) delayExpiry41(t *testing.T, v *intake0035, original *ent.HcmPerDocket, day string) {
	t.Helper()
	out := v.reader.call(t, "enterprise-personnel-reschedule/submit", object{
		"caseId": fmt.Sprint(original.CaseID), "revisionId": fmt.Sprint(original.RevisionID), "day": day,
		"reason": "员工实际到店日变化", "requestId": "date-expiry-submit-ok"}, 200)
	if out["caseId"] == "" {
		t.Fatal("重核后提交未建改期子单", out)
	}
	approvalConfirm(t, x.checker, approvalAction(dateDeskItem41(t, x, out), "APPROVE"))
	held := x.db.Client.HcmPerSeat.Query().Where(s.State("HELD")).OnlyX(x.ctx)
	if held.ValidFrom.Format(time.DateOnly) != day {
		t.Fatal("推迟后仍保留提前期间", held.ValidFrom, day)
	}
}

// TestPER0041ExpiryBackToOriginalHTTP 提前后重新申请推回原批准日，按当代指令判断是否换日。
func TestPER0041ExpiryBackToOriginalHTTP(t *testing.T) {
	f, v := currentDates43(t, 1)
	f.approve(t, f.reader.call(t, datePath41+"submit", f.input(0, "advance-original"), 200))
	f.delay43(t, v, 1)
	db, ctx := f.x.db.Client, f.x.ctx
	exec := originalExecution41(t, f.x, f.docket)
	current := db.HcmPerInstruction.Query().Where(instruction.ExecutionID(exec.ID), instruction.SealedAtIsNil()).OnlyX(ctx)
	require.EqualValues(t, 3, current.Generation)
	require.True(t, current.EffectiveDay.Equal(*f.before.BusinessDate))
	require.Equal(t, f.before.ID, db.HcmPerSeat.Query().Where(s.State("HELD")).OnlyX(ctx).RevisionID)
	// 重新获批后该日成为当前有效日，不再接受同日重核新请求。
	q := f.input(1, "same-day-after-delay")
	delete(q, "reason")
	q["conclusion"] = "CURRENT"
	f.reader.call(t, datePath41+"expiry", q, 400)
}
