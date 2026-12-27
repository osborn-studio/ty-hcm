// 双侧任职须独立判断公司与岗位，支援的最后工作日仍在期间内。
package directory

import (
	"testing"
	"time"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// impactCase11 甲在一店核准编制，乙派员工到同一店支援。
func impactCase11() (personnelImpact, approvalPayload, *ent.HcmRevision) {
	start := time.Date(2028, 1, 2, 0, 0, 0, 0, time.UTC)
	q := perstore.PolicyImpact{Company: "A", Position: "post", Units: []int64{4001}, Books: []int64{1}, Quota: "shared", From: start}
	x := personnelImpact{units: q.Units, position: q.Position, policy: &q}
	src := perstore.TermProof{Company: "B", Store: "4002", Day: "2028-01-01", Last: "2028-01-02", Axis: "SECONDMENT"}
	// 接收店与原店使用不同的岗位和名额。
	src.Target = &perstore.TransferTarget{EntryProof: perstore.EntryProof{Store: "4001", Company: "A", Position: "post", Quota: "shared"}}
	p := approvalPayload{}
	p.Store, p.Term = src.Store, &src
	p.Data = &api.PersonnelDraftData{EmployerKey: &src.Company, ArrivalDate: &src.Day}
	day := start.AddDate(0, 0, -1)
	return x, p, &ent.HcmRevision{BookID: 1, FormKey: "secondment", BusinessDate: &day}
}

// TestPER0011PolicySides 接收方共享同一额度时，即使雇主不同也不能当成无关预约。
func TestPER0011PolicySides(t *testing.T) {
	x, p, r := impactCase11()
	if !x.policyApplies(r, p, r.BusinessDate) {
		t.Fatal("漏掉接收侧本公司任职")
	}
	p.Term.Target.Company = "B"
	if !x.policyApplies(r, p, r.BusinessDate) {
		t.Fatal("共享额度被忽略")
	}
	p.Term.Target.Quota = "other"
	if x.policyApplies(r, p, r.BusinessDate) {
		t.Fatal("另一公司独立额度阻断签发")
	}
	// 原店同样在作用域时不漏掉本公司的派出任职。
	p.Term.Store, p.Store = "4001", "4001"
	p.Term.Company = "A"
	if !x.policyApplies(r, p, r.BusinessDate) {
		t.Fatal("未核原店")
	}
}

// TestPER0011PolicyInterval 明确截止日相邻才排除，末日重合和缺依据均须保留。
func TestPER0011PolicyInterval(t *testing.T) {
	x, p, r := impactCase11()
	p.Term.Last = "2028-01-01"
	if x.policyApplies(r, p, r.BusinessDate) {
		t.Fatal("前一日结束的支援不相交")
	}
	p.Term.Last = "2028-01-02"
	if !x.policyApplies(r, p, r.BusinessDate) {
		t.Fatal("支援最后一日仍占用")
	}
	p.Term.Last = ""
	if !x.policyApplies(r, p, r.BusinessDate) {
		t.Fatal("缺末日不能证明无交集")
	}
}
