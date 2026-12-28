// 同一工资组也可能在岗位变化时需要不同工资单位。
package perstore

import (
	"testing"

	"go-wind-admin/app/admin/service/internal/data/ent"
)

// TestPER0047UnitDocket 同组新单位的单据要向 0033 报告调薪冲突。
func TestPER0047UnitDocket(t *testing.T) {
	d := &ent.HcmPerDocket{TenantID: 1, CaseID: 4, RevisionID: 7, BookID: 1, CompanyKey: "co1", Kind: "MOVE", Stage: "APPROVING"}
	r := &ent.HcmRevision{CaseID: 4, ID: 7, BookID: 1, Payload: []byte(`{"Payroll":{"NewAmount":true},"TransferFrom":{"pay_group":"group1"},"Term":{"company":"co1","effectiveOn":"2027-04-01","axis":"TRANSFER","target":{"company":"co1","payGroup":"group1"}}}`)}
	m, err := readMatter(d, r)
	if err != nil || m.GroupChange || !m.UnitChange || m.Kind != "MOVE" {
		t.Fatal("同组换单位没有标记待遇互斥", err)
	}
}
