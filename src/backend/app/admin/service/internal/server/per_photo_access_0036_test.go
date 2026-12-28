// 同一原件对已有核验权限的人和只有审批权限的人分别核实。
package server_test

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
	"testing"

	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperreview"
)

// TestPER0036ForeignCard 审批身份不能核本人材料，代录核验人也不能把已认定为他人的卡核通过。
func TestPER0036ForeignCard(t *testing.T) {
	v := start0035(t)
	q := v.form0035(t)
	ensure(t, v.capture0035(q))
	db, ctx := v.db.Client, v.ctx
	var input data.FormContent
	ensure(t, json.Unmarshal(v.d.Form, &input))
	rejectForeign36(t, v, input)
	row := db.HcmPerReview.Query().Where(hcmperreview.RevisionID(v.d.RevisionID)).OnlyX(ctx)
	d := db.HcmPerDocket.GetX(ctx, v.d.ID)
	var after data.FormContent
	ensure(t, json.Unmarshal(d.Form, &after))
	if row.State != "RETURNED" || row.ReasonRef == nil || row.ObjectKey != "bank.holder" || after.Card != input.Card || after.Originals.Files[0] != input.Originals.Files[0] {
		t.Fatal("他人卡退回未留证或改写了原件")
	}
	// 未补交前仍不能送审。
	v.reader.call(t, approvalPath+"preview", approvalAction(v.draft, "SUBMIT"), 409)
}

// rejectForeign36 只允许经办查看并按确认的异人结论退回。
func rejectForeign36(t *testing.T, v *intake0035, input data.FormContent) {
	t.Helper()
	db, ctx := v.db.Client, v.ctx
	card := input.Card
	withVerifyForm36(t, v.originals21, func() {
		// 审批人没有核验职责，证件和原件查看均被拒绝。
		v.checker.call(t, verifyPath+"material/view", object{"caseId": fmt.Sprint(v.d.CaseID), "assetId": fmt.Sprint(v.file.ID), "edition": fmt.Sprint(v.file.Edition)}, 403)
		v.checker.call(t, verifyPath+"material/view", object{"caseId": fmt.Sprint(v.d.CaseID), "assetId": fmt.Sprint(card.ID), "edition": fmt.Sprint(card.Edition)}, 403)
		// 经办已看卡照仍不能把他人卡通过。
		key := viewKeyForAsset36(t, v.originals21, card.ID, card.Edition)
		req := itemRequest36(itemTarget36(t, v.originals21), "bank.holder", 1)
		req["readKey"], req["explanation"], req["otherOwner"] = key, "已核原件", true
		v.reader.call(t, verifyPath+"item/verify", req, 400)
		if db.HcmPerReview.Query().Where(hcmperreview.RevisionID(v.d.RevisionID)).ExistX(ctx) {
			t.Fatal("越权或他人卡写入通过结论")
		}
		// 经办核实为他人卡后只能提出退回，不能替换原照片或原值。
		delete(req, "pass")
		delete(req, "verified")
		req["requestId"], req["explanation"] = rand.Text(), "已与本人核对，确属他人卡"
		v.reader.call(t, verifyPath+"item/verify", req, 200)
	})
}
