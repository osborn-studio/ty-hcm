// 新版核算接收已核准来源投影，不接触工资原文和外部存储。
package directory

import (
	"slices"
	"testing"

	"go-wind-admin/app/admin/service/internal/perroll"
)

// monthWork 以闰年二月为核算月，跨过月初、月末各一日。
func monthWork() PayrollMonth {
	span := perroll.Window{From: "2028-01-31", Until: "2028-03-02"}
	terms := PayTerms{Group: "月薪", Payor: "甲", Currency: "CNY", Unit: "月"}
	p := PayrollMonth{Month: "2028-02", Zone: "Asia/Shanghai", Tenant: 1, Book: 2, Job: 9007199254740993, Employment: "00009", Period: span}
	p.Axes = []PayAxis{payAxis("STAFF", "0007", 1, span), payAxis("STATUS", "正式", 2, span), payAxis("RELATION", "全职", 3, span), payAxis("PAY_BASIS", "9007199254740999", 4, span)}
	p.Rates = []PayRate{{ID: 9007199254740999, Revision: 41, AmountID: 31, Terms: terms, Period: span}}
	// 组、发薪方和单位均须由已核政策给出。
	p.Posts = []PayPost{monthPost(span, terms)}
	return p
}

// payAxis 业务行号和版本不随切片位置改变。
func payAxis(name, value string, id int64, span perroll.Window) PayAxis {
	return PayAxis{Name: name, Value: value, ID: id, Revision: id + 40, Version: 3, Period: span, Digest: orgDigest(name, value, id)}
}

// monthPost 成本行由既有成本核验器先核守恒，授权只提供获准的交集。
func monthPost(span perroll.Window, terms PayTerms) PayPost {
	post := PayPost{ID: 101, Number: "00001", Kind: "PRIMARY", Share: "原额", FTE: "1.0", Terms: terms, Period: span}
	post.Books = []perroll.Book{{ID: 2, Period: span}, {ID: 9, Period: span, GroupOnly: true}}
	for i, k := range []string{"ORG", "POSITION", "QUOTA", "PAY_GROUP", "EMPLOYER", "PAYOR", "WORKSITE", "OPERATOR", "DECLARANT", "LEGAL", "COST", "SCOPE"} {
		// 用实际工资组和支付主体构造来源。
		value := k
		if k == "PAY_GROUP" {
			value = terms.Group
		}
		if k == "PAYOR" {
			value = terms.Payor
		}
		post.Sources = append(post.Sources, payAxis(k, value, int64(i+10), span))
	}
	return post
}

// TestPER0065Month 同日换两项只切一次，月末单日保留零份额、长号和工号前零。
func TestPER0065Month(t *testing.T) {
	p := monthWork()
	p.Posts[0].FTE = "0.00"
	splitAxis(&p.Axes, 0, "2028-02-29", "0008")
	splitAxis(&p.Posts[0].Sources, 1, "2028-02-29", "岗位乙")
	rows, err := p.Preview()
	if err != nil || len(rows) != 2 {
		t.Fatal("月界", err)
	}
	if rows[0].Period.From != "2028-02-01" || rows[0].Period.Until != "2028-02-29" || rows[1].Period.Until != "2028-03-01" {
		t.Fatal("自然月切片")
	}
	// 不把权限引用或主号放入 basis_ids。
	if rows[0].Staff != "0007" || rows[1].Staff != "0008" || rows[0].PayID != 9007199254740999 || rows[0].FTE != "0" || len(rows[0].BasisIDs) != 11 {
		t.Fatal("零、引用或长号丢失")
	}
	if rows[0].Digest == rows[1].Digest || !rows[0].CountPay || !rows[1].CountFTE {
		t.Fatal("错误标记")
	}
}

// splitAxis 另起一条批准版本而不修改之前的内容。
func splitAxis(axes *[]PayAxis, index int, day, value string) {
	old := &(*axes)[index]
	next := payAxis(old.Name, value, old.ID+1000, perroll.Window{From: day, Until: old.Period.Until})
	old.Period.Until = day
	*axes = append(*axes, next)
}

// TestPER0065EveryBoundary 每项依据单独变化时都能触发切分，来源取数顺序不改变凭据。
func TestPER0065EveryBoundary(t *testing.T) {
	for i := range monthWork().Posts[0].Sources {
		p := monthWork()
		src := &p.Posts[0].Sources
		splitAxis(src, i, "2028-02-10", (*src)[i].Value)
		got, err := p.Preview()
		if err != nil || len(got) != 2 || got[0].Period.Until != "2028-02-10" {
			t.Fatal(i, "来源未切", err)
		}
		// 处于相同切片内的来源按稳定版本重新计算。
		slices.Reverse(*src)
		other, err := p.Preview()
		if err != nil || len(other) != 2 || got[0].Digest != other[0].Digest || got[1].Digest != other[1].Digest {
			t.Fatal("重算不稳定", i, err)
		}
	}
}

// raiseInMonth 只变更工资金额和 PAY_BASIS 版本，不调整实际任职及其他轴。
func raiseInMonth(p *PayrollMonth) {
	splitAxis(&p.Axes, 3, "2028-02-15", "9007199254741000")
	next := p.Rates[0]
	next.ID, next.AmountID, next.Revision = 9007199254741000, 32, 42
	next.Period.From = "2028-02-15"
	p.Rates[0].Period.Until = next.Period.From
	p.Rates = append(p.Rates, next)
}

// TestPER0065Salary 两个相接待遇版本只切输出行，重叠、断档和错位均拒绝。
func TestPER0065Salary(t *testing.T) {
	p := monthWork()
	raiseInMonth(&p)
	got, e := p.Preview()
	if e != nil || len(got) != 2 || got[0].Segment != got[1].Segment || got[1].PayID != p.Rates[1].ID || len(p.Posts) != 1 {
		t.Fatal("调薪切错", e)
	}
	// 后一版不得改变已结束的前一版凭据。
	p.Rates[1].AmountID++
	after, e := p.Preview()
	if e != nil || after[0].Digest != got[0].Digest || after[1].Digest == got[1].Digest {
		t.Fatal("更改历史")
	}
	checkRateGaps(t)
}

// checkRateGaps 缺口与重叠均不得形成部分结果。
func checkRateGaps(t *testing.T) {
	t.Helper()
	for i, change := range badRates() {
		q := monthWork()
		raiseInMonth(&q)
		change(&q)
		if rows, e := q.Preview(); e == nil || len(rows) != 0 {
			t.Errorf("待遇不完整仍可签 %d", i)
		}
	}
}

// badRates 逐项构造错误的待遇或审批组合。
func badRates() []func(*PayrollMonth) {
	return []func(*PayrollMonth){
		func(p *PayrollMonth) { p.Rates[0].Period.Until = "2028-02-16" },
		func(p *PayrollMonth) { p.Rates[1].Period.From = "2028-02-16" },
		func(p *PayrollMonth) { p.Axes[4].Value = "9007199254740999" },
		func(p *PayrollMonth) { p.Axes[4].Period.From = "2028-02-16" },
		func(p *PayrollMonth) { p.Rates[0].AmountID = 0 },
		// 单位、币种、发薪方与核准工资组逐项比对。
		func(p *PayrollMonth) { p.Rates[0].Terms.Group = "日薪" },
		func(p *PayrollMonth) { p.Rates[0].Terms.Payor = "乙" },
		func(p *PayrollMonth) { p.Rates[0].Terms.Currency = "USD" },
		func(p *PayrollMonth) { p.Rates[0].Terms.Unit = "小时" },
	}
}

// TestPER0065Coverage 授权、工作和岗位轴均须唯一，主核算不得由汇总责任代替。
func TestPER0065Coverage(t *testing.T) {
	for i := range monthWork().Axes {
		p := monthWork()
		p.Axes = slices.Delete(p.Axes, i, i+1)
		assertNoSlices(t, p, i)
	}
	for i := range monthWork().Posts[0].Sources {
		p := monthWork()
		s := &p.Posts[0].Sources
		*s = slices.Delete(*s, i, i+1)
		assertNoSlices(t, p, i)
	}
	// 非法账套、重叠、缺值和无授权不能返回残片。
	for i, change := range badCoverage() {
		p := monthWork()
		change(&p)
		assertNoSlices(t, p, i)
	}
}

// assertNoSlices 预检异常不得留下可用于签发的内容。
func assertNoSlices(t *testing.T, p PayrollMonth, i int) {
	t.Helper()
	if rows, e := p.Preview(); e == nil || len(rows) != 0 {
		t.Errorf("缺口未拒绝 %d", i)
	}
}

// badCoverage 同一组内的一项错配即阻断。
func badCoverage() []func(*PayrollMonth) {
	return []func(*PayrollMonth){
		func(p *PayrollMonth) { p.Book = 9 },
		func(p *PayrollMonth) { p.Posts[0].Books[1].GroupOnly = false },
		func(p *PayrollMonth) { p.Posts[0].FTE = "" },
		func(p *PayrollMonth) { p.Posts[0].Sources[0].Digest = "" },
		func(p *PayrollMonth) { p.Posts[0].Sources[1].Revision = 0 },
		func(p *PayrollMonth) { p.Axes = append(p.Axes, p.Axes[0]) },
		// 覆盖到月中有一天空档或重叠都不合格。
		func(p *PayrollMonth) { p.Posts[0].Sources[11].Period.From = "2028-02-02" },
		func(p *PayrollMonth) { p.Posts[0].Sources = append(p.Posts[0].Sources, p.Posts[0].Sources[0]) },
		func(p *PayrollMonth) { p.Posts[0].Sources[3].Value = "另一组" },
	}
}

// additionalPost 同一雇佣另有一个不重复计薪的工作段。
func additionalPost(p *PayrollMonth, kind string) {
	span := perroll.Window{From: "2028-02-14", Until: "2028-02-17"}
	v := monthPost(span, p.Posts[0].Terms)
	v.ID, v.Number, v.Kind = 102, "00002", kind
	v.FTE = "1.00"
	if kind == "SECONDMENT" {
		v.Parent = 101
	} else {
		v.Share = "独立额度"
		v.FTE = "0.25"
	}
	// 子段真实依据行号与父段不同。
	for i := range v.Sources {
		v.Sources[i].ID += 2000
	}
	p.Posts = append(p.Posts, v)
}

// TestPER0065Support 调薪只切待遇，支援和父段同一天使用同版且不另计。
func TestPER0065Support(t *testing.T) {
	p := monthWork()
	additionalPost(&p, "SECONDMENT")
	raiseInMonth(&p)
	got, e := p.Preview()
	if e != nil || len(got) != 4 {
		t.Fatal("父子按调薪各两片", e)
	}
	// 各对父子片共用同一待遇版本。
	for i := range 2 {
		a, b := got[i], got[i+2]
		if a.PayID != b.PayID || !a.CountPay || !a.CountFTE || b.CountPay || b.CountFTE || b.FTE != "1" {
			t.Fatal("支援重复计量或待遇错位")
		}
	}
	checkParentCut(t, p)
}

// checkParentCut 派出范围换版时子段也要切，并固定派出依据。
func checkParentCut(t *testing.T, p PayrollMonth) {
	t.Helper()
	splitAxis(&p.Posts[0].Sources, 11, "2028-02-16", "范围乙")
	got, e := p.Preview()
	if e != nil || len(got) != 6 || got[5].Period.From != "2028-02-16" {
		t.Fatal("父段范围未切", e)
	}
}

// TestPER0065Separate 兼岗核准份额另计，不能重复分发同一雇佣的金额。
func TestPER0065Separate(t *testing.T) {
	p := monthWork()
	additionalPost(&p, "PART_TIME")
	got, e := p.Preview()
	if e != nil || len(got) != 2 || !got[1].CountFTE || got[1].CountPay || got[1].FTE != "0.25" {
		t.Fatal("兼岗重复发薪", e)
	}
	p.Posts[1].Share = p.Posts[0].Share
	assertNoSlices(t, p, 0)
}

// TestPER0065Parent 引用错误、原岗截断、错组、错数量和未核权均拒绝采用。
func TestPER0065Parent(t *testing.T) {
	for i, change := range []func(*PayrollMonth){
		func(p *PayrollMonth) { p.Posts[1].Parent = 0 },
		func(p *PayrollMonth) { p.Posts[1].Parent = 404 },
		func(p *PayrollMonth) { p.Posts[1].FTE = "0.5" },
		func(p *PayrollMonth) { p.Posts[1].Share = "其他份额" },
		func(p *PayrollMonth) { p.Posts[0].Period.Until = "2028-02-16" },
		func(p *PayrollMonth) { p.Posts[0].Sources[11].Period.Until = "2028-02-15" },
		func(p *PayrollMonth) { p.Posts[1].Kind = "UNKNOWN" },
	} {
		p := monthWork()
		// 每个反例独立构造。
		additionalPost(&p, "SECONDMENT")
		change(&p)
		assertNoSlices(t, p, i)
	}
}

// TestPER0065PartGroup 兼岗按自己核准的工资组取份额，工作金额只在主岗计发。
func TestPER0065PartGroup(t *testing.T) {
	p := monthWork()
	additionalPost(&p, "PART_TIME")
	p.Posts[1].Terms.Group = "兼岗组"
	p.Posts[1].Sources[3].Value = "兼岗组"
	got, e := p.Preview()
	if e != nil || len(got) != 2 || got[1].CountPay {
		t.Fatal("兼岗需独立核组", e)
	}
	// 同一工作中的主岗在当月不得中断或同时有两段。
	p.Posts[0].Period.From = "2028-02-02"
	assertNoSlices(t, p, 0)
}

// TestPER0065SwitchBook 主核算责任由相接的两版覆盖，换至另一账套后本账套无签发权。
func TestPER0065SwitchBook(t *testing.T) {
	p := monthWork()
	v := p.Posts[0].Books[0]
	v.Period.From = "2028-02-10"
	p.Posts[0].Books[0].Period.Until = v.Period.From
	p.Posts[0].Books = append(p.Posts[0].Books, v)
	got, e := p.Preview()
	if e != nil || len(got) != 2 {
		t.Fatal("主核算版本未切", e)
	}
	p.Posts[0].Books[2].ID = 5
	assertNoSlices(t, p, 0)
}

// TestPER0065PartSupport 兼岗跨店派出，支援跟随派出岗工资组及份额，不再承担工作金额。
func TestPER0065PartSupport(t *testing.T) {
	p := monthWork()
	additionalPost(&p, "PART_TIME")
	parent := &p.Posts[1]
	parent.Terms.Group, parent.Sources[3].Value = "兼岗组", "兼岗组"
	child := monthPost(parent.Period, parent.Terms)
	child.ID, child.Number, child.Kind, child.Parent = 103, "00003", "SECONDMENT", parent.ID
	child.Share, child.FTE = parent.Share, parent.FTE
	for i := range child.Sources {
		child.Sources[i].ID += 3000
	}
	p.Posts = append(p.Posts, child)
	// 父子期间内调薪各自切片，整份工作仍只有一个金额来源。
	raiseInMonth(&p)
	checkPartSupport(t, p)
	p.Posts[2].Terms.Group = "另一组"
	p.Posts[2].Sources[3].Value = "另一组"
	assertNoSlices(t, p, 0)
}

// checkPartSupport 子片只取派出组并保持与同日主岗相同的待遇版本。
func checkPartSupport(t *testing.T, p PayrollMonth) {
	t.Helper()
	got, err := p.Preview()
	if err != nil || len(got) != 6 {
		t.Fatal("兼岗派出后支援片缺失", err)
	}
	for i := range 2 {
		base, side, support := got[i], got[i+2], got[i+4]
		if !base.CountPay || side.CountPay || !side.CountFTE || support.CountFTE || support.CountPay {
			t.Fatal("支援重复计薪或份额")
		}
		// 调薪前后均应引用派出兼岗的已核组。
		if support.Terms.Group != "兼岗组" || support.Terms != side.Terms || support.PayID != base.PayID || support.Parent != 102 {
			t.Fatal("支援未采用派出岗组合")
		}
	}
}
