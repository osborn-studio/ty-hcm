// 未装配材料核对服务时不能以默认授权送审或批准。
package directory

import (
	"testing"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/flow"
)

// TestPER0015MissingViewService 未接入时不能用空原件清单或旧核看通过。
func TestPER0015MissingViewService(t *testing.T) {
	x := &workSession{}
	p := &personnelTaskPool{docket: &ent.HcmPerDocket{RevisionID: 1}}
	ticket := &approvalTicket{ticket: &ticket{workSession: x, row: &ent.HcmRevision{ID: 1}}, pool: p}
	if err := x.entryOriginals(ApprovalRevisions{Tenant: 1, Book: 1, IDs: []int64{1}}, []*approvalTicket{ticket}); err != nil || p.complete {
		t.Fatal("缺材料服务仍标为齐全")
	}
	// 只有独立的来源资格而无核看服务仍不得批准。
	p.chosen = &poolAssignment{PoolSource: flow.PoolSource{ViewSet: "current"}}
	p.task = &ent.HcmTask{ID: 1}
	p.complete = true
	if err := ticket.approvalViewed("APPROVE"); err != nil || p.plan != nil {
		t.Fatal("缺材料服务时生成了核看凭据")
	}
}
