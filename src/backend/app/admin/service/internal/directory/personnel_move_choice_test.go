// HR 按工资组直接办理，不能要求以批准记录代替业务选择。
package directory

import (
	"testing"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
)

// TestPER0047SelectPay 更换计薪单位时用同单金额，客户端可不指定后端政策键。
func TestPER0047SelectPay(t *testing.T) {
	amount := "2000.50"
	occupy := true
	d := &api.PersonnelMoveTarget{Company: "co2", ObjectId: "b", DepartmentId: "4002", Position: "post2", Relation: "FULL_TIME", PayGroup: "hour", Occupy: &occupy, TransferType: "CROSS_COMPANY"}
	q := &api.PersonnelMoveRequest{Kind: "TRANSFER", Target: d, Amount: &amount}
	if !validMoveTarget(q) {
		t.Fatal("按工资组选择不应强制手填政策号")
	}
	// 自动择组同样要求编制选择，且不得携带旧来源。
	d.Occupy = nil
	if validMoveTarget(q) {
		t.Fatal("未选占用不能推断为免占")
	}
	d.Occupy = &occupy
	q.TargetKey, q.TargetVersion = "old", "1"
	if validMoveTarget(q) {
		t.Fatal("不允许新旧来源混用")
	}
}
