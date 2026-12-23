// P21 跨店支援中段的按日切片：父段门店的核算映射在支援期内换版时，支援片按换版日切开后逐片核对父段，
// 两版首尾相接且同一主账不得因整片跨版被误作无权；重叠、缺日、换账或未授权均不放行，也不泄露无权父段。
// 父段整段不可见时其换版日不得成为子段的切片边界，否则子段的拆分行会暴露无权父段的换版时间。
// 样本全部为合成数据，复用 personnel_slices_quantity_test.go 的借调样本，只在内存中构造，不访问数据库。
// 工号、依据和组织树的资料核对不属于本样本，逐片只执行归组、可见性和父段核对。
package directory

import (
	"testing"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/orgfacts"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perroll"
)

// payrollSupportDay 父段核算映射的换版日，落在 2 月 20 至 22 日支援的中段。
const payrollSupportDay = "2028-02-21"

// payrollSupportWhole 父段所在乙店整月只有一版核算映射。
func payrollSupportWhole() []per.PrimaryBook {
	return []per.PrimaryBook{{BookID: payrollQuantityBook, Period: payrollQuantityMonth}}
}

// payrollSupportVersions 构造父段所在乙店的两版核算映射：首版自 2 月 16 日起至 firstUntil，
// 次版自 secondFrom 起到月末且账套为 second，用于首尾相接、重叠、缺日和换账各类样本。
func payrollSupportVersions(firstUntil, secondFrom string, second int64) []per.PrimaryBook {
	return []per.PrimaryBook{
		{BookID: payrollQuantityBook, Period: orgfacts.Period{From: "2028-02-16", Until: firstUntil}},
		{BookID: second, Period: orgfacts.Period{From: secondFrom, Until: payrollQuantityMonth.Until}},
	}
}

// payrollSupportData 复用借调合成样本装配整组事实：丙店是支援片自己的门店，核算整月一版且始终获权，
// 乙店核算范围取 books，authorized 决定乙店是否获权。
func payrollSupportData(books []per.PrimaryBook, authorized bool) (*payrollData, *payrollSubject) {
	subject, parent := payrollQuantityLoan(nil)
	c, _ := payrollQuantityLoanSlice(subject, parent, authorized)
	d := c.data
	whole := payrollSupportWhole()
	d.accounts[uint32(subject.segment.OrgID)] = payrollAccount{from: payrollQuantityMonth.From, primary: whole, target: whole}
	d.accounts[uint32(parent.OrgID)] = payrollAccount{from: payrollQuantityMonth.From, primary: books, target: books}
	return d, subject
}

// payrollSupportRun 对一个支援片执行与 run 相同的归组、可见性和父段核对后投影，资料核对不在本样本范围。
func payrollSupportRun(d *payrollData, s *payrollSubject, a payrollAccount, part perroll.Window) {
	c := &payrollSlice{data: d, subject: s, part: payrollPeriod(part), account: a}
	if !c.grouped() {
		return
	}
	if !c.visible() {
		d.batch.incomplete = true
		return
	}
	c.checkParent()
	c.emit()
}

// payrollSupportEmit 以 renderSubject 同一调用按日切出支援片并逐片核对后投影，再形成整组结论，返回可见行和统计。
func payrollSupportEmit(t *testing.T, d *payrollData, s *payrollSubject) ([]*api.PersonnelPayrollRow, perroll.Totals) {
	t.Helper()
	account := d.account(uint32(s.segment.OrgID), s.span.From)
	parts, err := perroll.Parts(d.batch.request.Month, payrollPartWindow(s.span), d.sourceBounds(s, account))
	if err != nil {
		t.Fatalf("支援片无法切开 %v", err)
	}
	// 循环只在内存中逐片核对已批量加载的父段，不含查询。
	for _, part := range parts {
		payrollSupportRun(d, s, account, part)
	}
	totals, err := d.batch.conclude()
	if err != nil {
		t.Fatalf("整组结论失败 %v", err)
	}
	return d.batch.items, totals
}

// payrollSupportLeaks 返回覆盖指定业务日却带出父段的可见行，没有泄露时为空。
func payrollSupportLeaks(rows []*api.PersonnelPayrollRow, days []string) *api.PersonnelPayrollRow {
	for _, day := range days {
		for _, row := range rows {
			if row.MonthFirst <= day && day <= row.MonthLast && row.ParentSegment != "" {
				return row
			}
		}
	}
	return nil
}

// TestPERSlicesSupportParentVersionsHeadToTail 已获权父段门店的核算映射在支援中段换版、两版首尾相接且同一主账时，
// 支援片须按换版日切成两片并逐片核到同一获权父段：整组完整、可采用，两行都带出原段号，不得因整片跨版误作无权。
func TestPERSlicesSupportParentVersionsHeadToTail(t *testing.T) {
	d, s := payrollSupportData(payrollSupportVersions(payrollSupportDay, payrollSupportDay, payrollQuantityBook), true)
	rows, totals := payrollSupportEmit(t, d, s)
	// 同一完整授权、同一唯一主账：逐片核验后整组不得标记不完整。
	if d.batch.incomplete || len(d.batch.issues) != 0 || !d.batch.adoptable() {
		t.Fatalf("父段核算两版首尾相接被误作无权，不完整 %v，问题 %v，可采用 %v", d.batch.incomplete, d.batch.issues, d.batch.adoptable())
	}
	// 前后相接时恰好两段：20 日一片、21 至 22 日一片，仍是同一人员、雇佣和任职段。
	want := []struct{ first, last string }{{"2028-02-20", "2028-02-20"}, {"2028-02-21", "2028-02-22"}}
	if len(rows) != len(want) || totals.Rows != len(want) || totals.Segments != 1 || totals.People != 1 {
		t.Fatalf("支援片未按换版日切成两段，行 %+v，统计 %+v", rows, totals)
	}
	for i, row := range rows {
		// 两片各自核到同一获权父段和同一主账，来源不被隐藏。
		if row.MonthFirst != want[i].first || row.MonthLast != want[i].last || row.ParentSegment != "S2" || row.BookId != "17" {
			t.Fatalf("第 %d 片未带出获权父段或主账 %+v", i, row)
		}
	}
}

// TestPERSlicesSupportParentVersionsRendered 经 renderSubject 实际逐片处理，父段换版落在支援中段时须切出两行且不标记
// 整组不完整，两行都带出获权父段；资料核对所需的工号、依据和组织树不在本合成样本内，其问题码不属于本用例断言。
func TestPERSlicesSupportParentVersionsRendered(t *testing.T) {
	d, s := payrollSupportData(payrollSupportVersions(payrollSupportDay, payrollSupportDay, payrollQuantityBook), true)
	d.renderSubject(s)
	// 整片跨版不得被当作无权而标记整组不完整。
	if d.batch.incomplete || len(d.batch.items) != 2 {
		t.Fatalf("实际逐片处理未按换版日切成两行，不完整 %v，行 %+v", d.batch.incomplete, d.batch.items)
	}
	want := []string{"2028-02-20", "2028-02-21"}
	for i, row := range d.batch.items {
		// 两行依次自 20 日、21 日起，均带出获权父段。
		if row.MonthFirst != want[i] || row.ParentSegment != "S2" {
			t.Fatalf("第 %d 行未按换版日切分或未带出获权父段 %+v", i, row)
		}
	}
}

// payrollSupportAbnormal 父段核算异常的合成样本，bad 为核算异常、不得带出父段的业务日。
var payrollSupportAbnormal = []struct {
	name  string            // 子用例名
	books []per.PrimaryBook // 乙店两版核算映射
	bad   []string          // 不得带出父段的业务日
}{
	{"两版重叠", payrollSupportVersions("2028-02-22", "2028-02-21", payrollQuantityBook), []string{"2028-02-21"}},
	{"中间缺日", payrollSupportVersions("2028-02-21", "2028-02-22", payrollQuantityBook), []string{"2028-02-21"}},
	{"次版换账", payrollSupportVersions("2028-02-21", "2028-02-21", payrollQuantityBook+1), []string{"2028-02-21", "2028-02-22"}},
}

// TestPERSlicesSupportParentVersionsAbnormal 父段两版同日重叠、中间缺一天或次版换到其他主账时均不得放行：
// 整组标记不完整、不可采用，异常日所在的片不带出父段，不把无法唯一核实的父段当作来源。
func TestPERSlicesSupportParentVersionsAbnormal(t *testing.T) {
	for _, tc := range payrollSupportAbnormal {
		t.Run(tc.name, func(t *testing.T) {
			d, s := payrollSupportData(tc.books, true)
			rows, _ := payrollSupportEmit(t, d, s)
			if !d.batch.incomplete || d.batch.adoptable() {
				t.Fatalf("%s 被放行，不完整 %v，问题 %v，可采用 %v", tc.name, d.batch.incomplete, d.batch.issues, d.batch.adoptable())
			}
			// 异常日所在的片不得带出父段。
			if row := payrollSupportLeaks(rows, tc.bad); row != nil {
				t.Fatalf("%s 异常日的片泄露父段 %+v", tc.name, row)
			}
		})
	}
}

// TestPERSlicesSupportParentVersionsUnauthorized 父段两版首尾相接但父段门店未获权时，逐片核对也不得放行：
// 整组不完整、不可采用，任何片都不带出原段号，也不以问题码暴露父段。
func TestPERSlicesSupportParentVersionsUnauthorized(t *testing.T) {
	d, s := payrollSupportData(payrollSupportVersions(payrollSupportDay, payrollSupportDay, payrollQuantityBook), false)
	rows, _ := payrollSupportEmit(t, d, s)
	if !d.batch.incomplete || d.batch.adoptable() || len(d.batch.issues) != 0 {
		t.Fatalf("父段未获权时放行或泄露，不完整 %v，问题 %v，可采用 %v", d.batch.incomplete, d.batch.issues, d.batch.adoptable())
	}
	// 未获权的父段不得成为任何片的来源。
	if row := payrollSupportLeaks(rows, []string{"2028-02-20", "2028-02-21", "2028-02-22"}); row != nil {
		t.Fatalf("父段未获权时泄露原段号 %+v", row)
	}
}

// TestPERSlicesSupportParentSingleVersionUnchanged 父段门店整月只有一版核算映射时不增加切片：
// 支援仍为一行并带出获权父段，可采用，按父段换版切片不改变原有单版行为。
func TestPERSlicesSupportParentSingleVersionUnchanged(t *testing.T) {
	d, s := payrollSupportData(payrollSupportWhole(), true)
	rows, totals := payrollSupportEmit(t, d, s)
	if d.batch.incomplete || len(d.batch.issues) != 0 || !d.batch.adoptable() {
		t.Fatalf("单版父段被误判，不完整 %v，问题 %v，可采用 %v", d.batch.incomplete, d.batch.issues, d.batch.adoptable())
	}
	// 单版父段下支援整片一行，失败时整组报告，不按下标取行。
	if totals.Rows != 1 || len(rows) != 1 {
		t.Fatalf("单版父段的支援片被拆分，行 %+v，统计 %+v", rows, totals)
	}
	// 首末日不变并带出获权父段。
	row := rows[0]
	if row.MonthFirst != "2028-02-20" || row.MonthLast != "2028-02-22" || row.ParentSegment != "S2" {
		t.Fatalf("单版父段的支援片未带出父段 %+v", rows)
	}
}

// payrollSupportOther 既不属于拟核账套、也不是父段责任行的其他账套，用作外账和只读汇总账套。
const payrollSupportOther = payrollQuantityBook + 1

// payrollSupportForeign 构造父段所在乙店均属其他主账套的两版核算映射：换版日仍落在支援中段，
// 但拟核账套 17 在乙店没有任何主核算责任，父段任何一天都不归本组。
func payrollSupportForeign() []per.PrimaryBook {
	books := payrollSupportVersions(payrollSupportDay, payrollSupportDay, payrollSupportOther)
	books[0].BookID = payrollSupportOther
	return books
}

// payrollSupportOutside 乙店两版均属其他主账套时拟核账套 17 在乙店没有责任行，与取数口径 payrollBooksOf 一致。
func payrollSupportOutside(d *payrollData, s *payrollSubject) {
	org := uint32(d.parents[*s.segment.ParentID].OrgID)
	account := d.accounts[org]
	account.target = payrollBooksOf(account.primary, payrollQuantityBook)
	d.accounts[org] = account
}

// payrollSupportSummary 当前登录账套改为只读汇总账套：仅子段所在丙店有整月汇总范围，父段所在乙店没有。
func payrollSupportSummary(d *payrollData, s *payrollSubject) {
	d.batch.Actor.BookID = payrollSupportOther
	org := uint32(s.segment.OrgID)
	account := d.accounts[org]
	account.current = []per.PrimaryBook{{BookID: payrollSupportOther, Period: payrollQuantityMonth}}
	d.accounts[org] = account
}

// payrollSupportHidden 父段整段不可见的合成样本：父段换版日仍落在支援中段，但没有任何一片能见到父段。
var payrollSupportHidden = []struct {
	name       string                                  // 子用例名
	books      []per.PrimaryBook                       // 乙店两版核算映射
	authorized bool                                    // 乙店是否获权
	prepare    func(d *payrollData, s *payrollSubject) // 场景所需的账套调整，空表示不调整
}{
	{"父段门店未授权", payrollSupportVersions(payrollSupportDay, payrollSupportDay, payrollQuantityBook), false, nil},
	{"父段两版均非拟核账套", payrollSupportForeign(), true, payrollSupportOutside},
	{"汇总账套仅覆盖子段", payrollSupportVersions(payrollSupportDay, payrollSupportDay, payrollQuantityBook), true, payrollSupportSummary},
}

// TestPERSlicesSupportParentVersionsHidden 父段整段不可见时（门店未授权、两版均属其他主账套，或当前登录的汇总账套
// 只对子段门店给出整月汇总范围），父段的换版日不得成为子段的切片边界：支援片只允许一行完整的 20 至 22 日，
// 不带出原段号，整组不完整、不可采用，也不以问题码暴露父段。
func TestPERSlicesSupportParentVersionsHidden(t *testing.T) {
	for _, tc := range payrollSupportHidden {
		t.Run(tc.name, func(t *testing.T) {
			d, s := payrollSupportData(tc.books, tc.authorized)
			if tc.prepare != nil {
				tc.prepare(d, s)
			}
			rows, totals := payrollSupportEmit(t, d, s)
			if !d.batch.incomplete || d.batch.adoptable() || len(d.batch.issues) != 0 {
				t.Fatalf("%s 被放行或泄露，不完整 %v，问题 %v，可采用 %v", tc.name, d.batch.incomplete, d.batch.issues, d.batch.adoptable())
			}
			// 父段不可见时支援片不得按其换版日拆行。
			payrollSupportHiddenRow(t, tc.name, rows, totals)
		})
	}
}

// payrollSupportHiddenRow 断言父段整段不可见的支援片只有完整三日的一行且不带出父段，失败时整组报告。
func payrollSupportHiddenRow(t *testing.T, name string, rows []*api.PersonnelPayrollRow, totals perroll.Totals) {
	t.Helper()
	if len(rows) != 1 || totals.Rows != 1 {
		t.Fatalf("%s 父段的换版时间经子段拆行泄露，行 %+v，统计 %+v", name, rows, totals)
	}
	row := rows[0]
	if row.MonthFirst != "2028-02-20" || row.MonthLast != "2028-02-22" || row.ParentSegment != "" {
		t.Fatalf("%s 支援片未保持完整或带出父段 %+v", name, rows)
	}
}
