// 合并账套只复用已核结果，严禁重复发放及跨币种直接相加。
package orgfacts

import "testing"

// posting 模拟集团汇总对原主账套的一笔核准引用。
func posting() Posting {
	return Posting{TenantID: 1, OrgID: 11, BookID: 9, PrimaryBookID: 3, Business: "COST", Source: "line", Result: "approved",
		Currency: "CNY", Amount: "100.00", Period: month().Period, Revision: 1, Evidence: "source-proof"}
}

// TestConsolidate 同源结果只出现一次，不同币种各自保留核准总额。
func TestConsolidate(t *testing.T) {
	a, b := posting(), posting()
	b.Source, b.Currency, b.Result = "other", "HKD", "second"
	got, err := Consolidate(month(), []Posting{a, b, a})
	expect(t, err, nil)
	if len(got) != 2 || got[0] != a || got[1] != b {
		t.Fatal("重复发放或擅自换算金额")
	}
	// 观察日没有订单拆分权，必须保留原行期间及批准金额。
	s := month()
	s.Period.Until = "2028-02-02"
	got, err = Consolidate(s, []Posting{a, a})
	expect(t, err, nil)
	if len(got) != 1 || got[0] != a {
		t.Fatal("观察日覆盖已核总额或期间")
	}
}

// TestPostingConflict 主账套必须唯一，不能以变更单号、组织或部分重叠期间再发一笔。
func TestPostingConflict(t *testing.T) {
	a, b := posting(), posting()
	b.PrimaryBookID = 0
	_, err := Consolidate(month(), []Posting{b})
	expect(t, err, ErrMissing)
	// 每次只改变原批准行的一个关键条件。
	for _, change := range []func(*Posting){
		func(r *Posting) { r.PrimaryBookID++ }, func(r *Posting) { r.Result = "different" }, func(r *Posting) { r.OrgID++ },
		func(r *Posting) { r.Period.From = "2028-02-17" }, func(r *Posting) { r.Amount = "101" }, func(r *Posting) { r.Currency = "USD" },
	} {
		b = a
		change(&b)
		rows, err := Consolidate(month(), []Posting{a, b})
		expect(t, err, ErrConflict)
		if rows != nil {
			t.Fatal("不能部分采用")
		}
	}
}
