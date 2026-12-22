// 支援父段核验仅使用合成任职事实，不触达数据库或网络服务。
package perstore

import (
	"errors"
	"testing"

	"go-wind-admin/app/admin/service/internal/orgfacts"
	"go-wind-admin/app/admin/service/internal/roles"
)

// TestPERSecondmentParentAcceptsApprovedCoverage 验证兼职、开放父段、跨账套和精确零值。
func TestPERSecondmentParentAcceptsApprovedCoverage(t *testing.T) {
	changes := []func(*orgfacts.Assignment, *orgfacts.Assignment){
		func(child, parent *orgfacts.Assignment) {},
		func(child, parent *orgfacts.Assignment) { parent.Kind = "PART_TIME" },
		func(child, parent *orgfacts.Assignment) { parent.Period.Until = "" },
		func(child, parent *orgfacts.Assignment) { child.FTE, parent.FTE = "0.00000000", "0" },
	}
	// 每个合法变体都必须沿用接收方核准的原额引用。
	for _, change := range changes {
		child, parent := perSecondmentPair()
		change(&child, &parent)
		if err := CheckSecondmentParent(child, parent, parent.Occupancy); err != nil {
			t.Fatalf("合法支援父段被拒绝：%v", err)
		}
	}
}

// perSecondmentPair 返回不同店、不同段号且边界完全覆盖的一段支援及父段。
func perSecondmentPair() (orgfacts.Assignment, orgfacts.Assignment) {
	parent := orgfacts.Assignment{
		TenantID: 7, OrgID: 701, BookID: 1, Person: "person-1", Employment: "employment-1",
		Segment: "segment-parent", Kind: "PRIMARY", Share: "share-a", FTE: "1",
		Employer: "employer-a", Worksite: "site-parent", Position: "position-parent",
		Quota: "quota-parent", Occupancy: "occupancy-parent", PayGroup: "pay-group-a",
		Payor: "payor-a", Currency: "CNY", Revision: 1, Evidence: "approval-parent",
		Period: orgfacts.Period{From: "2026-12-20", Until: "2026-12-23"},
	}
	// 接收方只替换支援核准的字段。
	child := parent
	child.OrgID, child.BookID, child.Segment, child.Kind = 702, 2, "segment-child", "SECONDMENT"
	child.Worksite, child.Position, child.Quota = "site-child", "position-child", "quota-child"
	child.Occupancy, child.FTE, child.Revision, child.Evidence = "occupancy-child", "1.00000000", 2, "approval-child"
	return child, parent
}

// perSecondmentCase 描述对合法支援父子关系的一项改动。
type perSecondmentCase struct {
	name   string                                                    // 场景名称
	change func(*orgfacts.Assignment, *orgfacts.Assignment, *string) // 单项冲突改动
}

// TestPERSecondmentParentRejectsIdentityConflicts 验证段种和实际身份不可错配或缺失。
func TestPERSecondmentParentRejectsIdentityConflicts(t *testing.T) {
	// 每项冲突都必须统一映射为业务冲突。
	for _, tc := range perSecondmentIdentityCases() {
		t.Run(tc.name, func(t *testing.T) { perSecondmentAssertConflict(t, tc) })
	}
}

// perSecondmentIdentityCases 提供非法段种、同店同段及身份缺失或错配。
func perSecondmentIdentityCases() []perSecondmentCase {
	return []perSecondmentCase{
		{"父段也是支援", func(c, p *orgfacts.Assignment, s *string) { p.Kind = "SECONDMENT" }},
		{"子段不是支援", func(c, p *orgfacts.Assignment, s *string) { c.Kind = "PRIMARY" }},
		{"同店", func(c, p *orgfacts.Assignment, s *string) { c.OrgID = p.OrgID }},
		{"接收店缺失", func(c, p *orgfacts.Assignment, s *string) { c.OrgID = 0 }},
		// 身份键不能跨企业、跨人员或跨关系。
		{"企业缺失", func(c, p *orgfacts.Assignment, s *string) { c.TenantID, p.TenantID = 0, 0 }},
		{"企业不同", func(c, p *orgfacts.Assignment, s *string) { c.TenantID++ }},
		{"同段号", func(c, p *orgfacts.Assignment, s *string) { c.Segment = p.Segment }},
		{"段号缺失", func(c, p *orgfacts.Assignment, s *string) { c.Segment, p.Segment = "", "" }},
		{"自然人不同", func(c, p *orgfacts.Assignment, s *string) { c.Person = "person-2" }},
		{"自然人缺失", func(c, p *orgfacts.Assignment, s *string) { c.Person, p.Person = "", "" }},
		{"雇佣不同", func(c, p *orgfacts.Assignment, s *string) { c.Employment = "employment-2" }},
		{"雇佣缺失", func(c, p *orgfacts.Assignment, s *string) { c.Employment, p.Employment = "", "" }},
		{"雇主不同", func(c, p *orgfacts.Assignment, s *string) { c.Employer = "employer-b" }},
		{"雇主缺失", func(c, p *orgfacts.Assignment, s *string) { c.Employer, p.Employer = "", "" }},
	}
}

// perSecondmentAssertConflict 核对单项改动返回既定冲突错误。
func perSecondmentAssertConflict(t *testing.T, tc perSecondmentCase) {
	t.Helper()
	child, parent := perSecondmentPair()
	sourceSeat := parent.Occupancy
	tc.change(&child, &parent, &sourceSeat)
	if err := CheckSecondmentParent(child, parent, sourceSeat); !errors.Is(err, roles.ErrConflict) {
		t.Fatalf("冲突核验得 %v，望 %v", err, roles.ErrConflict)
	}
}

// TestPERSecondmentParentRejectsCredentialConflicts 验证接收凭据、原额引用和两侧核准依据。
func TestPERSecondmentParentRejectsCredentialConflicts(t *testing.T) {
	// 空凭据和重复占用均不得通过。
	for _, tc := range perSecondmentCredentialCases() {
		t.Run(tc.name, func(t *testing.T) { perSecondmentAssertConflict(t, tc) })
	}
}

// TestPERSecondmentParentRejectsTermConflicts 验证共用份额及支付条件保持精确一致。
func TestPERSecondmentParentRejectsTermConflicts(t *testing.T) {
	// 缺值、异值和非法定点数量都必须拒绝。
	for _, tc := range perSecondmentTermCases() {
		t.Run(tc.name, func(t *testing.T) { perSecondmentAssertConflict(t, tc) })
	}
}

// perSecondmentCredentialCases 提供岗位、名额、占用、工作地和核准引用反例。
func perSecondmentCredentialCases() []perSecondmentCase {
	return []perSecondmentCase{
		{"原额引用为空", func(c, p *orgfacts.Assignment, s *string) { *s = "" }},
		{"原额引用不符", func(c, p *orgfacts.Assignment, s *string) { *s = "occupancy-other" }},
		{"父段占用为空", func(c, p *orgfacts.Assignment, s *string) { p.Occupancy = "" }},
		{"子段占用为空", func(c, p *orgfacts.Assignment, s *string) { c.Occupancy = "" }},
		// 独立的接收凭据不能直接复用主职字段。
		{"子段复用原占用", func(c, p *orgfacts.Assignment, s *string) { c.Occupancy = p.Occupancy }},
		{"子段岗位为空", func(c, p *orgfacts.Assignment, s *string) { c.Position = "" }},
		{"父段岗位为空", func(c, p *orgfacts.Assignment, s *string) { p.Position = "" }},
		{"子段名额为空", func(c, p *orgfacts.Assignment, s *string) { c.Quota = "" }},
		{"父段名额为空", func(c, p *orgfacts.Assignment, s *string) { p.Quota = "" }},
		{"子段核准为空", func(c, p *orgfacts.Assignment, s *string) { c.Evidence = "" }},
		{"父段核准为空", func(c, p *orgfacts.Assignment, s *string) { p.Evidence = "" }},
		{"子段工作地为空", func(c, p *orgfacts.Assignment, s *string) { c.Worksite = "" }},
		{"父段工作地为空", func(c, p *orgfacts.Assignment, s *string) { p.Worksite = "" }},
	}
}

// perSecondmentTermCases 提供份额、FTE 和支付条件缺失或不符的反例。
func perSecondmentTermCases() []perSecondmentCase {
	return []perSecondmentCase{
		{"份额不同", func(c, p *orgfacts.Assignment, s *string) { c.Share = "share-b" }},
		{"份额为空", func(c, p *orgfacts.Assignment, s *string) { c.Share, p.Share = "", "" }},
		{"FTE数值不同", func(c, p *orgfacts.Assignment, s *string) { c.FTE = "1.00000001" }},
		{"FTE为空", func(c, p *orgfacts.Assignment, s *string) { c.FTE, p.FTE = "", "" }},
		// 十进制格式错误与付款条件冲突都拒绝。
		{"子段FTE非法", func(c, p *orgfacts.Assignment, s *string) { c.FTE = "1e0" }},
		{"父段FTE非法", func(c, p *orgfacts.Assignment, s *string) { p.FTE = "0.000000001" }},
		{"工资组不同", func(c, p *orgfacts.Assignment, s *string) { c.PayGroup = "pay-group-b" }},
		{"工资组为空", func(c, p *orgfacts.Assignment, s *string) { c.PayGroup, p.PayGroup = "", "" }},
		{"发薪方不同", func(c, p *orgfacts.Assignment, s *string) { c.Payor = "payor-b" }},
		{"发薪方为空", func(c, p *orgfacts.Assignment, s *string) { c.Payor, p.Payor = "", "" }},
		{"币种不同", func(c, p *orgfacts.Assignment, s *string) { c.Currency = "USD" }},
		{"币种为空", func(c, p *orgfacts.Assignment, s *string) { c.Currency, p.Currency = "", "" }},
	}
}

// TestPERSecondmentParentRejectsInvalidPeriods 验证严格日期、有限子段和父段完整覆盖。
func TestPERSecondmentParentRejectsInvalidPeriods(t *testing.T) {
	// 截止日均按首个失效日处理，零长段和越界段一律拒绝。
	for _, tc := range perSecondmentPeriodCases() {
		t.Run(tc.name, func(t *testing.T) { perSecondmentAssertConflict(t, tc) })
	}
}

// TestPERSecondmentParentDoesNotModifyInputs 验证纯核验不会改写两段事实或原额引用。
func TestPERSecondmentParentDoesNotModifyInputs(t *testing.T) {
	child, parent := perSecondmentPair()
	sourceSeat := parent.Occupancy
	oldChild, oldParent, oldSourceSeat := child, parent, sourceSeat
	if err := CheckSecondmentParent(child, parent, sourceSeat); err != nil {
		t.Fatalf("合法支援父段被拒绝：%v", err)
	}
	// 所有输入均为值语义，核验后必须逐项保持原值。
	if child != oldChild || parent != oldParent || sourceSeat != oldSourceSeat {
		t.Fatal("核验修改了输入")
	}
}

// perSecondmentPeriodCases 提供非法公历日、零长区间及未被父段覆盖的反例。
func perSecondmentPeriodCases() []perSecondmentCase {
	return []perSecondmentCase{
		{"子段起点为空", func(c, p *orgfacts.Assignment, s *string) { c.Period.From = "" }},
		{"子段起点未补零", func(c, p *orgfacts.Assignment, s *string) { c.Period.From = "2026-2-20" }},
		{"子段起点非真实日期", func(c, p *orgfacts.Assignment, s *string) { c.Period.From = "2026-02-30" }},
		{"子段截止为空", func(c, p *orgfacts.Assignment, s *string) { c.Period.Until = "" }},
		// 半开期间必须在父段内且非空。
		{"子段截止非真实日期", func(c, p *orgfacts.Assignment, s *string) { c.Period.Until = "2026-02-30" }},
		{"子段零长", func(c, p *orgfacts.Assignment, s *string) { c.Period.Until = c.Period.From }},
		{"子段倒序", func(c, p *orgfacts.Assignment, s *string) { c.Period.Until = "2026-12-19" }},
		{"父段起点为空", func(c, p *orgfacts.Assignment, s *string) { p.Period.From = "" }},
		{"父段起点非法", func(c, p *orgfacts.Assignment, s *string) { p.Period.From = "2026-13-01" }},
		{"父段截止非法", func(c, p *orgfacts.Assignment, s *string) { p.Period.Until = "2026-12-23T00:00:00Z" }},
		{"父段零长", func(c, p *orgfacts.Assignment, s *string) { p.Period.Until = p.Period.From }},
		{"父段倒序", func(c, p *orgfacts.Assignment, s *string) { p.Period.Until = "2026-12-19" }},
		{"子段早于父段", func(c, p *orgfacts.Assignment, s *string) { c.Period.From = "2026-12-19" }},
		{"子段晚于父段截止", func(c, p *orgfacts.Assignment, s *string) { c.Period.Until = "2026-12-24" }},
		{"子段起于父段排他截止", perSecondmentAfterParent},
	}
}

// perSecondmentAfterParent 将子段起点移到父段的排他截止日。
func perSecondmentAfterParent(c, p *orgfacts.Assignment, s *string) {
	p.Period.From, p.Period.Until = "2026-12-01", c.Period.From
}
