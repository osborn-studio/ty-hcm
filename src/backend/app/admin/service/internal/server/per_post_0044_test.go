// 调动后的部门由生效日的岗位名册决定，不能把门店号当作部门号。
package server_test

import (
	"testing"

	p "go-wind-admin/app/admin/service/internal/data/ent/hcmperpostversion"
	j "go-wind-admin/app/admin/service/internal/data/ent/hcmpersegment"
	"go-wind-admin/pkg/entgo/viewer"
)

// TestPER0044Department 实际换岗后读取岗位所属部门，不能回退成所在门店。
func TestPER0044Department(t *testing.T) {
	s, q := groupSetup47(t, "MONTH")
	db, ctx := s.db.Client, viewer.NewSystemViewerContext(t.Context())
	post := db.HcmPerPostVersion.Query().Where(p.OrgID(4001), p.QuotaKey("quota2")).OnlyX(ctx)
	db.HcmPerPostVersion.UpdateOne(post).SetDepartmentID(4101).ExecX(ctx)
	q["target"].(object)["departmentId"] = "4101"
	sent := s.sentMove44(t, q)
	s.groupResult47(t, sent, "MONTH")
	next := db.HcmPerSegment.Query().Where(j.ValidUntilIsNil(), j.Kind("PRIMARY")).OnlyX(ctx)
	if next.OrgID != 4001 || next.DepartmentID == nil || *next.DepartmentID != 4101 {
		t.Fatal("新主岗遗漏实际部门或误用门店号")
	}
}

// TestPER0044DepartmentChanged 原岗位名册在批准后换部门，整张原单不能沿用旧批准。
func TestPER0044DepartmentChanged(t *testing.T) {
	s, q := groupSetup47(t, "MONTH")
	db, ctx := s.db.Client, viewer.NewSystemViewerContext(t.Context())
	sent := s.sentMove44(t, q)
	ready := approvalConfirm(t, s.checker, approvalAction(sent, "APPROVE"))
	post := db.HcmPerPostVersion.Query().Where(p.OrgID(4001), p.QuotaKey("quota2")).OnlyX(ctx)
	db.HcmPerPostVersion.UpdateOne(post).SetDepartmentID(4101).ExecX(ctx)
	s.officer.call(t, approvalPath+"preview", entryAction(ready, "DISPATCH"), 409)
	if db.HcmPerSegment.Query().OnlyX(ctx).ValidUntil != nil || db.HcmPerPay.Query().OnlyX(ctx).ValidUntil != nil {
		t.Fatal("原单失效仍切了主岗或待遇")
	}
}
