// 成本与主核算覆盖校验使用合成任职及核准依据，不包含客户数据。
package per_test

import (
	"errors"
	"testing"

	"go-wind-admin/app/admin/service/internal/orgfacts"
	"go-wind-admin/app/admin/service/internal/per"
)

// coverageAssignment 返回一段已确定企业、组织、账套和币种的任职。
func coverageAssignment() orgfacts.Assignment {
	return orgfacts.Assignment{TenantID: 1, OrgID: 11, BookID: 17, Currency: "CNY",
		Period: orgfacts.Period{From: "2028-02-01", Until: "2028-03-01"}}
}

// coverageCost 返回与默认任职同范围、同币种且比例为全额的已批成本。
func coverageCost() orgfacts.Cost {
	return orgfacts.Cost{TenantID: 1, OrgID: 11, Source: "source", Object: "object", Center: "center", Currency: "CNY", Ratio: "1",
		Period: orgfacts.Period{From: "2028-02-01", Until: "2028-03-01"}, Revision: 1, Evidence: "approved"}
}

// coveragePrimary 返回默认任职账套的一条全期已批主核算责任。
func coveragePrimary() per.PrimaryBook {
	return per.PrimaryBook{BookID: 17, Period: orgfacts.Period{From: "2028-02-01", Until: "2028-03-01"},
		Revision: 1, Evidence: "approved"}
}

// TestPERCoverageCostRejectsEmpty 空分摊不能被视为已经完整覆盖。
func TestPERCoverageCostRejectsEmpty(t *testing.T) {
	err := per.CheckCostCoverage(coverageAssignment(), "source", "object", nil)
	if !errors.Is(err, orgfacts.ErrMissing) {
		t.Fatalf("空成本应返回依据缺失，实际为 %v", err)
	}
}

// TestPERCoverageCostMatchesDimensions 只有全部维度与当前实际引用一致才能采用。
func TestPERCoverageCostMatchesDimensions(t *testing.T) {
	a, row := coverageAssignment(), coverageCost()
	if err := per.CheckCostCoverage(a, "source", "object", []orgfacts.Cost{row}); err != nil {
		t.Fatalf("同维度完整分摊应通过：%v", err)
	}
	// 每次独立改变一个维度。
	for name, change := range costDimensionChanges() {
		t.Run(name, func(t *testing.T) {
			r := row
			change(&r)
			if err := per.CheckCostCoverage(a, "source", "object", []orgfacts.Cost{r}); err == nil {
				t.Fatal("错配维度不得参与分摊")
			}
		})
	}
}

// costDimensionChanges 返回五个业务维度各自的独立错配方式。
func costDimensionChanges() map[string]func(*orgfacts.Cost) {
	return map[string]func(*orgfacts.Cost){
		"企业": func(r *orgfacts.Cost) { r.TenantID++ },
		"组织": func(r *orgfacts.Cost) { r.OrgID++ },
		"来源": func(r *orgfacts.Cost) { r.Source = "other" },
		"对象": func(r *orgfacts.Cost) { r.Object = "other" },
		"币种": func(r *orgfacts.Cost) { r.Currency = "USD" },
	}
}

// TestPERCoverageCostValidatesExactAllocation 比例和凭据沿用组织事实的精确校验。
func TestPERCoverageCostValidatesExactAllocation(t *testing.T) {
	for _, ratio := range []string{"0.99999999", "0.50000000", "0.123456789", "1e0"} {
		row := coverageCost()
		row.Ratio = ratio
		if err := per.CheckCostCoverage(coverageAssignment(), "source", "object", []orgfacts.Cost{row}); err == nil {
			t.Fatalf("错误接受比例 %q", ratio)
		}
	}
	row := coverageCost()
	// 正确比例仍需有效凭据。
	row.Evidence = ""
	if err := per.CheckCostCoverage(coverageAssignment(), "source", "object", []orgfacts.Cost{row}); err == nil {
		t.Fatal("缺少核准凭据不得通过")
	}
}

// TestPERCoverageCostCombinesExactShares 精确份额可以合计为一，重复中心仍须拒绝。
func TestPERCoverageCostCombinesExactShares(t *testing.T) {
	left, right := coverageCost(), coverageCost()
	left.Center, left.Ratio = "A", "0.33333333"
	right.Center, right.Ratio = "B", "0.66666667"
	if err := per.CheckCostCoverage(coverageAssignment(), "source", "object", []orgfacts.Cost{left, right}); err != nil {
		t.Fatalf("精确合计为一应通过：%v", err)
	}
	right.Center = left.Center
	if err := per.CheckCostCoverage(coverageAssignment(), "source", "object", []orgfacts.Cost{left, right}); err == nil {
		t.Fatal("相同成本中心不得重复分摊")
	}
}

// TestPERCoverageCostCoversEveryFiniteSlice 半开区间相接可通过，缺少一天即拒绝。
func TestPERCoverageCostCoversEveryFiniteSlice(t *testing.T) {
	first, second := coverageCost(), coverageCost()
	first.Period.Until = "2028-02-16"
	second.Period.From = first.Period.Until
	rows := []orgfacts.Cost{first, second}
	if err := per.CheckCostCoverage(coverageAssignment(), "source", "object", rows); err != nil {
		t.Fatalf("相接且完整的期间应通过：%v", err)
	}
	// 验证中间缺一天。
	second.Period.From = "2028-02-17"
	if err := per.CheckCostCoverage(coverageAssignment(), "source", "object", []orgfacts.Cost{first, second}); err == nil {
		t.Fatal("任职期内缺少一天不得通过")
	}
}

// TestPERCoverageCostRequiresOpenTail 开放任职必须由真正开放的分摊尾段覆盖并精确合计。
func TestPERCoverageCostRequiresOpenTail(t *testing.T) {
	a, row := coverageAssignment(), coverageCost()
	a.Period.Until, row.Period.Until = "", ""
	if err := per.CheckCostCoverage(a, "source", "object", []orgfacts.Cost{row}); err != nil {
		t.Fatalf("真实开放尾段应通过：%v", err)
	}
	row.Period.Until = "2028-03-01"
	if err := per.CheckCostCoverage(a, "source", "object", []orgfacts.Cost{row}); err == nil {
		t.Fatal("仅月内完整不能覆盖开放尾段")
	}
	// 开放段也必须精确分完。
	row.Period.Until, row.Ratio = "", "0.50000000"
	if err := per.CheckCostCoverage(a, "source", "object", []orgfacts.Cost{row}); err == nil {
		t.Fatal("开放尾段比例不足不得通过")
	}
}

// TestPERCoverageCostOpenTailAfterFiniteSlice 有限段与开放尾段相接时必须逐段通过。
func TestPERCoverageCostOpenTailAfterFiniteSlice(t *testing.T) {
	a := coverageAssignment()
	a.Period.Until = ""
	first, last := coverageCost(), coverageCost()
	first.Period.Until, last.Period.From, last.Period.Until = "2028-02-16", "2028-02-16", ""
	if err := per.CheckCostCoverage(a, "source", "object", []orgfacts.Cost{first, last}); err != nil {
		t.Fatalf("有限段与真实开放尾段相接应通过：%v", err)
	}
}

// TestPERCoverageCostRejectsInvalidInput 实际引用集合中的非法期间不能被过滤后忽略。
func TestPERCoverageCostRejectsInvalidInput(t *testing.T) {
	valid, invalid := coverageCost(), coverageCost()
	invalid.Period = orgfacts.Period{From: "2027-02-30", Until: "2027-03-01"}
	if err := per.CheckCostCoverage(coverageAssignment(), "source", "object", []orgfacts.Cost{valid, invalid}); err == nil {
		t.Fatal("非法成本期间不得通过")
	}
}

// TestPERCoveragePrimaryRejectsEmpty 没有任何责任行时不能推定主核算存在。
func TestPERCoveragePrimaryRejectsEmpty(t *testing.T) {
	err := per.CheckPrimaryBook(coverageAssignment(), nil)
	if !errors.Is(err, orgfacts.ErrMissing) {
		t.Fatalf("空主核算应返回依据缺失，实际为 %v", err)
	}
}

// TestPERCoveragePrimaryRequiresAssignedBook 汇总行不供主核算，非汇总必须属于任职账套。
func TestPERCoveragePrimaryRequiresAssignedBook(t *testing.T) {
	row, group := coveragePrimary(), coveragePrimary()
	group.BookID, group.GroupOnly = 99, true
	if err := per.CheckPrimaryBook(coverageAssignment(), []per.PrimaryBook{row, group}); err != nil {
		t.Fatalf("主账套与汇总责任并存应通过：%v", err)
	}
	if err := per.CheckPrimaryBook(coverageAssignment(), []per.PrimaryBook{group}); err == nil {
		t.Fatal("集团汇总不能代替主核算")
	}
	// 其他账套不能代替任职指定账套。
	row.BookID++
	if err := per.CheckPrimaryBook(coverageAssignment(), []per.PrimaryBook{row}); err == nil {
		t.Fatal("非汇总责任必须属于任职主账套")
	}
}

// TestPERCoveragePrimaryExactlyOneEverySlice 每个切片必须恰好一条主核算责任。
func TestPERCoveragePrimaryExactlyOneEverySlice(t *testing.T) {
	first, second := coveragePrimary(), coveragePrimary()
	first.Period.Until, second.Period.From = "2028-02-16", "2028-02-16"
	if err := per.CheckPrimaryBook(coverageAssignment(), []per.PrimaryBook{first, second}); err != nil {
		t.Fatalf("相接且唯一的责任期间应通过：%v", err)
	}
	// 验证中间缺一天。
	second.Period.From = "2028-02-17"
	if err := per.CheckPrimaryBook(coverageAssignment(), []per.PrimaryBook{first, second}); err == nil {
		t.Fatal("主核算缺少一天不得通过")
	}
	first.Period.Until, // 验证中间缺一天。
		second.Period.From = "2028-02-17", "2028-02-16"
	if err := per.CheckPrimaryBook(coverageAssignment(), []per.PrimaryBook{first, second}); err == nil {
		t.Fatal("相同账套责任重叠不得通过")
	}
}

// TestPERCoveragePrimaryRejectsForeignOverlap 不同账套的非汇总责任重叠同样冲突。
func TestPERCoveragePrimaryRejectsForeignOverlap(t *testing.T) {
	first, second := coveragePrimary(), coveragePrimary()
	second.BookID = 99
	if err := per.CheckPrimaryBook(coverageAssignment(), []per.PrimaryBook{first, second}); err == nil {
		t.Fatal("不同账套责任重叠不得通过")
	}
}

// TestPERCoveragePrimaryValidatesEvidence 主核算责任必须有核准版本和依据。
func TestPERCoveragePrimaryValidatesEvidence(t *testing.T) {
	changes := []func(*per.PrimaryBook){
		func(row *per.PrimaryBook) { row.Revision = 0 },
		func(row *per.PrimaryBook) { row.Evidence = "" },
	}
	for _, change := range changes {
		row := coveragePrimary()
		change(&row)
		if err := per.CheckPrimaryBook(coverageAssignment(), []per.PrimaryBook{row}); err == nil {
			t.Fatal("未核准的主核算责任不得通过")
		}
	}
}

// TestPERCoveragePrimaryRequiresOpenTail 开放任职的末尾必须有开放主核算责任。
func TestPERCoveragePrimaryRequiresOpenTail(t *testing.T) {
	a, row := coverageAssignment(), coveragePrimary()
	a.Period.Until, row.Period.Until = "", ""
	if err := per.CheckPrimaryBook(a, []per.PrimaryBook{row}); err != nil {
		t.Fatalf("开放主核算尾段应通过：%v", err)
	}
	row.Period.Until = "2028-03-01"
	if err := per.CheckPrimaryBook(a, []per.PrimaryBook{row}); err == nil {
		t.Fatal("有限责任不能覆盖开放任职尾段")
	}
}

// TestPERCoveragePrimaryOpenTailAfterFiniteSlice 有限责任与开放主核算尾段可以相接。
func TestPERCoveragePrimaryOpenTailAfterFiniteSlice(t *testing.T) {
	a := coverageAssignment()
	a.Period.Until = ""
	first, last := coveragePrimary(), coveragePrimary()
	first.Period.Until, last.Period.From, last.Period.Until = "2028-02-16", "2028-02-16", ""
	if err := per.CheckPrimaryBook(a, []per.PrimaryBook{first, last}); err != nil {
		t.Fatalf("有限段与开放主核算尾段相接应通过：%v", err)
	}
}
