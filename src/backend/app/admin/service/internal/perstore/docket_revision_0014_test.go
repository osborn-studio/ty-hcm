// 已接手的原稿保留原创建人。只有当时提交身份及当前代次获准时才可开后继。
package perstore

import (
	"errors"
	"testing"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/flow"
)

// TestPER0014ReassignedRevision 用同一份审批决定复核一代原稿和二代接手稿的原始提交绑定。
func TestPER0014ReassignedRevision(t *testing.T) {
	x := revisionSample()
	x.withdraw()
	g, v := x.guard, x.guard.progress
	row := *g.row
	row.OwnerBindingID++
	d := &ent.HcmPerDocket{TenantID: row.TenantID, BookID: row.BookID, CaseID: row.CaseID, RevisionID: row.ID,
		OwnerEpoch: 1, OwnerMember: int64(v.Owner.MemberID), OwnerBindingID: v.Owner.BindingID}
	q := DocketRevision{Record: g.record, Row: &row, Docket: d, Progress: v, Owner: v.Owner}
	if _, err := q.Return(x.action); !errors.Is(err, flow.ErrConflict) {
		t.Fatal("首稿允许替换经办人", err)
	}
	// 仅已审核且真实交接过的原稿，按实际提交人核验。
	d.OwnerEpoch = 2
	closed, err := q.Return(x.action)
	if err != nil || closed.State != "WITHDRAWN" || row.OwnerBindingID == v.Owner.BindingID {
		t.Fatal("接手后不能撤回或改动了原绑定", err)
	}
	row.SubmitterBindingID = &row.OwnerBindingID
	if _, err = q.Return(x.action); !errors.Is(err, flow.ErrConflict) {
		t.Fatal("错绑仍可撤回", err)
	}
}
