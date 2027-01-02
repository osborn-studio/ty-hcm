// 停权时已经结束过旧登录的，本人重新登录一次就能补交。
package server_test

import (
	"testing"
	"time"

	hcmperentryaccess "go-wind-admin/app/admin/service/internal/data/ent/hcmperentryaccess"
)

// TestPER0035RetakeOnceHTTP 停权和结束登录在同一时刻落账，重新登录后直接看到要补交的内容。
func TestPER0035RetakeOnceHTTP(t *testing.T) {
	at := time.Now()
	x, v, old := retakeOnce0035(t, &at, at)
	v.retake0035(t, x.relogin0035(t, v), old)
}

// TestPER0035RetakeStaleHTTP 登录在停权以前结束过、或还没停权，都要先结束现有登录再补交。
func TestPER0035RetakeStaleHTTP(t *testing.T) {
	at := time.Now()
	for name, cut := range map[string]*time.Time{"逾期批准后才停权": &at, "截止了还没停权": nil} {
		t.Run(name, func(t *testing.T) {
			// 原工作的截止日已经过去，结束登录的时刻晚于截止日，但早于实际停权。
			x, v, old := retakeOnce0035(t, cut, at.Add(-time.Minute))
			x.relogin0035(t, v).call(t, selfRead0037Path, object{"caseId": old["caseId"]}, 401)
			v.retake0035(t, x.relogin0035(t, v), old)
		})
	}
}

// retakeOnce0035 第二家公司填写中原工作已过截止日，按给定时刻记录实际停权和上次结束登录。
func retakeOnce0035(t *testing.T, cut *time.Time, ended time.Time) (*formal0037, *intake0035, object) {
	t.Helper()
	x := startFormal0037(t)
	first := x.employ0037(t, formalApplicant0037{})
	x.prepareApplicant0037(t, formalApplicant0037{Company: "co2", Existing: first.PersonID})
	v, f := x.selfOpen0035(t, x.register0037(t))
	// 首次打开才沿用在用资料，之后再补照片。
	v.selfRead0037(t, f)
	v.selfPhoto0037(t, f, "ID_BOTH")
	v.selfPhoto0037(t, f, "BANK_CARD")
	old := v.selfRead0037(t, f)
	// 已批准的最后工作日是两天前，还没停权时没有停权时刻。
	x.db.Client.HcmPerExitCurrent.Create().SetTenantID(first.TenantID).SetBookID(first.OriginBookID).SetEmploymentID(first.ID).
		SetRevisionID(first.RevisionID).SetApprovalID(first.RevisionID).SetLastDay(ended.UTC().AddDate(0, 0, -2)).
		SetSubmitBindingID(x.prior.owner.Binding).SetState("PENDING").SetCutKey("cut").SetNillableCutAt(cut).ExecX(x.ctx)
	// 与停权任务的落账结果相同：账号升一代，本人仍有效的入口跟到同一代。
	row := x.db.Client.HcmPerEntryAccess.Query().Where(hcmperentryaccess.CaseID(v.d.CaseID)).OnlyX(x.ctx)
	x.db.Client.HcmAccountEpoch.UpdateOneID(row.UserID).SetInvalidatedAt(ended).AddVersion(1).ExecX(x.ctx)
	x.db.Client.HcmPerEntryAccess.UpdateOne(row).AddEpoch(1).AddVersion(1).ExecX(x.ctx)
	f.call(t, selfRead0037Path, object{"caseId": old["caseId"]}, 401)
	return x, v, old
}
