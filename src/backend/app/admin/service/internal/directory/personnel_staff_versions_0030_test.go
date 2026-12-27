// 返聘在真实事务中读取同一工作相接的历史主号，不按写入顺序或号码大小选择。
package directory

import (
	"errors"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// rehireSource30 上游已锁定可读的公司、根和完整的已离职工作。
func rehireSource30(t *testing.T) *staffSource {
	t.Helper()
	session := periodSession17(t)
	start := time.Date(2028, 1, 1, 0, 0, 0, 0, time.UTC)
	until := start.AddDate(0, 9, 0)
	exit := "confirmed"
	job := &ent.HcmPerEmployment{ID: 31, TenantID: 1, OriginBookID: 1, PersonID: 11, EmployerKey: "A", ValidFrom: start, ValidUntil: &until, ExitRef: &exit}
	q := &perstore.StaffLookup{TenantID: 1, Root: "person", Company: "A", Start: "2028-10-01", Complete: true, CanRead: true, Rehire: true}
	owners := map[int64]*ent.HcmPerStaffOwner{
		1: {ID: 1, CompanyKey: "A", TenantID: 1, SubjectKey: "person", StaffNo: "A00990"},
		2: {ID: 2, CompanyKey: "A", TenantID: 1, SubjectKey: "person", StaffNo: "A00012"},
	}
	return &staffSource{approvalTicket: &approvalTicket{ticket: &ticket{workSession: session}}, q: q, people: []int64{11}, jobs: []*ent.HcmPerEmployment{job}, owners: owners}
}

// use30 写入实际工作主号，两行都属于同一已核实的历史雇佣。
func (x *staffSource) use30(owner int64, first, last time.Time) *ent.HcmPerStaffUse {
	return x.Tx.HcmPerStaffUse.Create().SetTenantID(1).SetOriginBookID(1).SetRevisionID(1).SetCompanyKey("A").
		SetPersonID(11).SetEmploymentID(31).SetOwnerID(owner).SetRole("WORK").SetValidFrom(first).SetValidUntil(last).SaveX(x.ctx)
}

// TestPER0030RehireVersions 返聘沿用最近的经核主号，旧号仍按原期间可查。
func TestPER0030RehireVersions(t *testing.T) {
	x := rehireSource30(t)
	j := x.jobs[0]
	change := j.ValidFrom.AddDate(0, 6, 0)
	x.use30(2, change, *j.ValidUntil)
	x.use30(1, j.ValidFrom, change)
	if err := x.uses(); err != nil {
		t.Fatal("连续主号被拒", err)
	}
	got, err := x.q.Resolve()
	if err != nil || got != "A00012" {
		t.Fatal("返聘未选末号", got, err)
	}
	// 沿用公司的最新号不能覆盖切换前的原始记录。
	x.q.Start = "2028-06-30"
	if old, err := x.q.NumberOnDay(); err != nil || old != "A00990" {
		t.Fatal("前号不可回查", old, err)
	}
}

// TestPER0030RehireGap 两端都在工作范围内，但中间缺一天，必须回原册核对。
func TestPER0030RehireGap(t *testing.T) {
	x := rehireSource30(t)
	j := x.jobs[0]
	change := j.ValidFrom.AddDate(0, 6, 0)
	x.use30(2, change, *j.ValidUntil)
	x.use30(1, j.ValidFrom, change.AddDate(0, 0, -1))
	if err := x.uses(); !errors.Is(err, ErrConflict) {
		t.Fatal("中间缺日仍沿用", err)
	}
}
