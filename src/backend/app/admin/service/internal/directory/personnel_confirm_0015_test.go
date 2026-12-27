// 核对跨店接收与异动取消共用流程用途时仍按各自动作验权。
package directory

import (
	"testing"

	"go-wind-admin/app/admin/service/internal/scopeproof"
)

// TestPER0015ConfirmActions 接收、取消和复核不能互代，也不能改写终审用途。
func TestPER0015ConfirmActions(t *testing.T) {
	a := &approvalTicket{ticket: &ticket{workSession: &workSession{}}}
	member := &scopeproof.Colleague{Person: "reviewer"}
	// 三种动作共用确认用途，批准仍使用批准用途。
	for action, purpose := range map[string]string{
		"receive": "confirm", "cancel": "confirm", "cancel_confirm": "confirm", "approve": "approve",
	} {
		q := a.approvalRequest(member, action, "approve", "PENDING")
		// 同时检查动作本身，防止借同一流程用途拼接授权。
		if q.Flow != purpose || q.Action != action {
			t.Errorf("%s 的用途应为 %s，实际为 %s 和 %s", action, purpose, q.Action, q.Flow)
		}
	}
}
