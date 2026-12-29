// 待到岗的未入职确认和亲验按各自的业务时点判断。
package server_test

import (
	"slices"
	"testing"
	"time"
)

// TestPER0063FutureDesk 在未来生效的正式批准单上，未报到者可提前办理未入职。
func TestPER0063FutureDesk(t *testing.T) {
	x := startFormal0037(t)
	// 上级今天启用，只有新人的计划日期是明天。
	x.manager0037(t)
	x.day = time.Now().In(x.zone).AddDate(0, 0, 1).Format(time.DateOnly)
	d := x.register0037(t)
	v, ap := x.approve0037(t, d)
	// 原经办尚无到岗执行权，不能提前亲验。
	if slices.Contains(liveProgress63(t, v.reader, d.CaseID).Actions, "MISMATCH") {
		t.Fatal("未授权经办人可查验")
	}
	perDirect(t, v.fixture, float64(x.maker.User.UserID), "execute")
	checkEarlyDesk63(t, v.reader, d.CaseID)
	reasonVault0016(t, v.reader)
	q := cancel0017(ap, "NO_SHOW")
	q["reason"] = "已向本人和门店确认不入职"
	if approvalConfirm(t, v.reader, q)["execution"] != "TERMINATED" || x.db.Client.HcmPerDocket.GetX(x.ctx, d.ID).Stage != "CANCELLED" {
		t.Fatal("提前确认后原单未取消")
	}
}

// checkEarlyDesk63 在同一单同时验证两种独立的日期条件。
func checkEarlyDesk63(t *testing.T, f *fixture, id int64) {
	t.Helper()
	p := liveProgress63(t, f, id)
	if p.Tab != "待到岗" || !slices.Contains(p.Actions, "NO_SHOW") {
		t.Error("正式批准后可提前确认未入职", p)
	}
	if !slices.Contains(p.Actions, "MISMATCH") {
		t.Error("已获执行权应能提前查验", p)
	}
	// 未到期不得按原计划确认或执行，未授改期权不得按实改期。
	for _, act := range []string{"ARRIVED", "ACTUAL_DATE", "DISPATCH"} {
		if slices.Contains(p.Actions, act) {
			t.Error("提前开放执行或允许越权改期", act)
		}
	}
}
