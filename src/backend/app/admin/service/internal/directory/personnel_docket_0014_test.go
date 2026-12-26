// 当前办理记录不能挪用别单的修订、公司、经办绑定和门店。
package directory

import (
	"go-wind-admin/app/admin/service/internal/data/ent"
	"testing"
)

// docketFixture14 首稿尚未送审，主体是登记键，尚无人员档案和工作。
func docketFixture14() (*approvalTicket, *ent.HcmPerDocket) {
	c := &ent.HcmCase{ID: 3, TenantID: 1, BookID: 2, BusinessCode: "PER", CompanyKey: "co1", CurrentNo: 1}
	r := &ent.HcmRevision{ID: 4, TenantID: 1, BookID: 2, CaseID: 3, RevisionNo: 1, OwnerMemberID: 5, OwnerBindingID: 6, FormKey: "entry", ApprovalState: "DRAFT"}
	a := &approvalTicket{ticket: &ticket{record: c, row: r}}
	a.body.Store = "4001"
	d := &ent.HcmPerDocket{ID: 7, TenantID: 1, BookID: 2, CaseID: 3, RootCaseID: 3, RevisionID: 4, Kind: "ENTRY", SubjectKey: "reg", CompanyKey: "co1", OrgID: 4001, OwnerMember: 5, OwnerBindingID: 6, OwnerEpoch: 1, FillEpoch: 1, MatchEpoch: 1, Version: 1}
	return a, d
}

// TestPER0014DocketScope 受理必须同时核对冻结修订、业务范围和当前责任人。
func TestPER0014DocketScope(t *testing.T) {
	a, d := docketFixture14()
	if !a.matchesDocket(d) {
		t.Fatal("合法未建档登记被拒")
	}
	for name, alter := range docketMutations14() {
		changed := *d
		alter(&changed)
		if a.matchesDocket(&changed) {
			t.Errorf("%s 错配仍能受理", name)
		}
	}
}

// docketMutations14 每次只替换一处真实关联，不改动其他授权。
func docketMutations14() map[string]func(*ent.HcmPerDocket) {
	return map[string]func(*ent.HcmPerDocket){
		"企业":   func(d *ent.HcmPerDocket) { d.TenantID++ },
		"账套":   func(d *ent.HcmPerDocket) { d.BookID++ },
		"原单":   func(d *ent.HcmPerDocket) { d.CaseID++ },
		"当前修订": func(d *ent.HcmPerDocket) { d.RevisionID++ },
		"类型":   func(d *ent.HcmPerDocket) { d.Kind = "EXIT" },
		// 不以空白登记或其他业务范围冒用原授权。
		"主体":   func(d *ent.HcmPerDocket) { d.SubjectKey = " " },
		"法人":   func(d *ent.HcmPerDocket) { d.CompanyKey = "co2" },
		"门店":   func(d *ent.HcmPerDocket) { d.OrgID++ },
		"经办绑定": func(d *ent.HcmPerDocket) { d.OwnerBindingID++ },
		"经办成员": func(d *ent.HcmPerDocket) { d.OwnerMember++ },
		"代次":   func(d *ent.HcmPerDocket) { d.OwnerEpoch = 0 },
		"根单":   func(d *ent.HcmPerDocket) { d.RootCaseID++ },
	}
}
