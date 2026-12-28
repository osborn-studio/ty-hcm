// 经办重派须重新核验，旧代结论只作历史留存。
package server_test

import (
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperreview"
	"testing"
)

// TestPER0036VerifyOwnerEpoch 换代后先拒绝送审，同代资料经重新核验后放行。
func TestPER0036VerifyOwnerEpoch(t *testing.T) {
	v := fullIntake36(t)
	verifyAllItems36(t, v)
	clearOffer36(t, v)
	db := v.db.Client
	q := approvalAction(v.draft, "SUBMIT")
	v.reader.call(t, approvalPath+"preview", q, 200)
	// 仅经办代次变化，照片和表单内容未变。
	v.d = db.HcmPerDocket.UpdateOneID(v.d.ID).AddOwnerEpoch(1).AddVersion(1).SaveX(v.ctx)
	v.reader.call(t, approvalPath+"preview", q, 409)
	ensureOffer36(t, v.originals21)
	verifyAllItems36(t, v)
	clearOffer36(t, v)
	v.reader.call(t, approvalPath+"preview", q, 200)
	// 每项原决定均保留为作废行。
	if db.HcmPerReview.Query().Where(hcmperreview.State("INVALID")).CountX(v.ctx) != 10 {
		t.Fatal("旧经办的结论未完整保留")
	}
}

// TestPER0036VerifyOwnerStamp 单独一项缺少本代经办依据也不能送审。
func TestPER0036VerifyOwnerStamp(t *testing.T) {
	v := fullIntake36(t)
	verifyAllItems36(t, v)
	clearOffer36(t, v)
	v.db.Client.HcmPerReview.Update().Where(hcmperreview.ObjectKey("phone")).ClearSetDigest().ExecX(v.ctx)
	v.reader.call(t, approvalPath+"preview", approvalAction(v.draft, "SUBMIT"), 409)
}
