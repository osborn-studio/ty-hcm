// 用本人真实开通、填写、核验和确认验证用工安排调整。
package server_test

import (
	"crypto/rand"
	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperreview"
	"testing"
	"time"
)

// arrangePath2 仅选账模式注册。
const arrangePath2 = "enterprise-personnel/drafts/arrange"

// arrangeRequest2 每次从锁内最新版本发起。
func arrangeRequest2(t *testing.T, x *formal0037, v *intake0035) object {
	return object{"target": itemTarget36(t, v.originals21), "terms": x.issueTerms0037(), "requestId": rand.Text()}
}

// TestPERPage0002Arrange 员工看到最新安排，重发不重复密封。
func TestPERPage0002Arrange(t *testing.T) {
	x := startFormal0037(t)
	v, f := x.selfOpen0035(t, x.register0037(t))
	q := arrangeRequest2(t, x, v)
	q["terms"].(object)["amount"] = "7351"
	got := x.reader.call(t, arrangePath2, q, 200)
	require.Equal(t, "FILL", got["stage"])
	require.Equal(t, got, x.reader.call(t, arrangePath2, q, 200))
	// 旧版本和原号异义一律拒绝。
	q["terms"].(object)["amount"] = "7352"
	x.reader.call(t, arrangePath2, q, 409)
	q["requestId"] = rand.Text()
	x.reader.call(t, arrangePath2, q, 409)
	view := v.selfRead0037(t, f)
	require.Equal(t, "7351.00", view["offer"].(object)["amount"])
	require.NotContains(t, string(v.d.Form), "7351.00")
}

// TestPERPage0002Reconfirm 改日期只撤销有效期核验，原件和其他项目不重填。
func TestPERPage0002Reconfirm(t *testing.T) {
	x := startFormal0037(t)
	v, f := x.selfOpen0035(t, x.register0037(t))
	x.selfBegin0037(t, v, f, v.selfRead0037(t, f))
	v.selfPhoto0037(t, f, "ID_BOTH")
	v.selfPhoto0037(t, f, "BANK_CARD")
	v.selfDeclare0037(t, f, v.selfRead0037(t, f))
	v.readDraft0037(t)
	v.verifyAllEntries37(t)
	// 日期变化后只有员工可以确认。
	q := arrangeRequest2(t, x, v)
	day, err := time.Parse(time.DateOnly, x.day)
	require.NoError(t, err)
	q["terms"].(object)["start"] = day.AddDate(0, 0, 1).Format(time.DateOnly)
	got := x.reader.call(t, arrangePath2, q, 200)
	require.Equal(t, "SUPPLEMENT", got["stage"])
	require.Equal(t, got, x.reader.call(t, arrangePath2, q, 200))
	checkReconfirm2(t, x, v, f)
}

// checkReconfirm2 没有重认不能提交，确认后能回到核验。
func checkReconfirm2(t *testing.T, x *formal0037, v *intake0035, f *fixture) {
	rows := x.db.Client.HcmPerReview.Query().Where(hcmperreview.RevisionID(v.d.RevisionID), hcmperreview.Kind("FIELD")).AllX(x.ctx)
	require.Len(t, rows, 10)
	for _, r := range rows {
		require.Equal(t, r.ObjectKey == "identity.expiry", r.State == "INVALID")
	}
	// 待补交不允许继续改安排。
	x.reader.call(t, arrangePath2, arrangeRequest2(t, x, v), 409)
	view := v.selfRead0037(t, f)
	require.Contains(t, view["confirm"], "arrangement")
	body := v.selfBody0037(t, nil)
	body["truth"] = true
	f.call(t, "my-entry/declare", body, 409)
	v.selfDeclare0037(t, f, view)
}
