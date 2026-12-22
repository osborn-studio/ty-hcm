// 成本与主核算覆盖只接受当前任职实际引用的已核准事实。
package per

import (
	"strings"
	"unicode/utf8"

	"go-wind-admin/app/admin/service/internal/orgfacts"
)

// CheckCostCoverage 校验当前对象的成本分摊覆盖完整任职期。
func CheckCostCoverage(a orgfacts.Assignment, source, object string, rows []orgfacts.Cost) error {
	if len(rows) == 0 {
		return orgfacts.ErrMissing
	}
	if !validCoverageAssignment(a) {
		return orgfacts.ErrInvalid
	}
	parts, err := costCoverageParts(a, source, object, rows)
	if err != nil {
		return err
	}
	// 每个实际生效切片都独立核对覆盖和精确合计。
	for _, part := range parts {
		if err = checkCostPart(a, part, rows); err != nil {
			return err
		}
	}
	return nil
}

// costCoverageParts 每行必须保持业务维度一致并且具有真实的有效期。
func costCoverageParts(a orgfacts.Assignment, source, object string, rows []orgfacts.Cost) ([]orgfacts.Period, error) {
	periods := make([]orgfacts.Period, 0, len(rows))
	for _, row := range rows {
		if row.TenantID != a.TenantID || row.OrgID != a.OrgID || row.Source != source || row.Object != object || row.Currency != a.Currency {
			return nil, orgfacts.ErrConflict
		}
		periods = append(periods, row.Period)
	}
	return timelineParts(a.Period, periods)
}

// checkCostPart 先核完整覆盖，再以有限范围复用组织事实精确校验。
func checkCostPart(a orgfacts.Assignment, part orgfacts.Period, rows []orgfacts.Cost) error {
	active := coveringCosts(part, rows)
	if len(active) == 0 {
		return orgfacts.ErrMissing
	}
	// 开放切片只在穷尽所有变化日后采用首个自然日复核。
	probe, err := finiteProbe(part)
	if err != nil {
		return err
	}
	return orgfacts.ValidateCosts(segmentScope(a, probe), active)
}

// coveringCosts 仅保留覆盖完整切片的行，开放切片只接受真实开放行。
func coveringCosts(part orgfacts.Period, rows []orgfacts.Cost) []orgfacts.Cost {
	var active []orgfacts.Cost
	for _, row := range rows {
		if periodCovers(row.Period, part) {
			active = append(active, row)
		}
	}
	return active
}

// periodCovers 判断来源期间是否覆盖完整切片，开放切片只接受开放来源。
func periodCovers(outer, part orgfacts.Period) bool {
	coversEnd := outer.Until == "" || part.Until != "" && outer.Until >= part.Until
	return outer.From <= part.From && coversEnd
}

// PrimaryBook 表示主工程展开后适用于当前任职的一条核算责任。
type PrimaryBook struct {
	BookID    int64           // 核算账套
	GroupOnly bool            // 是否仅供集团汇总
	Period    orgfacts.Period // 责任期间
	Revision  int64           // 核准版本
	Evidence  string          // 核准依据
}

// CheckPrimaryBook 校验当前任职每天恰好具有一个主核算账套。
func CheckPrimaryBook(a orgfacts.Assignment, rows []PrimaryBook) error {
	// 没有任何适用责任行时不能推定主核算存在。
	if len(rows) == 0 {
		return orgfacts.ErrMissing
	}
	if !validCoverageAssignment(a) {
		return orgfacts.ErrInvalid
	}
	primary, err := accountingPrimaryBooks(a, rows)
	if err != nil {
		return err
	}
	return checkPrimaryCoverage(a.Period, primary)
}

// accountingPrimaryBooks 排除汇总责任并强制非汇总行属于任职账套。
func accountingPrimaryBooks(a orgfacts.Assignment, rows []PrimaryBook) ([]PrimaryBook, error) {
	var primary []PrimaryBook
	for _, row := range rows {
		if err := validatePrimaryBook(row); err != nil {
			return nil, err
		}
		if row.GroupOnly {
			continue
		}
		if row.BookID != a.BookID {
			return nil, orgfacts.ErrConflict
		}
		primary = append(primary, row)
	}
	// 只有汇总行时仍缺少主核算。
	if len(primary) == 0 {
		return nil, orgfacts.ErrMissing
	}
	return primary, nil
}

// checkPrimaryCoverage 在每个实际边界切片核对主核算责任数量。
func checkPrimaryCoverage(period orgfacts.Period, rows []PrimaryBook) error {
	periods := make([]orgfacts.Period, 0, len(rows))
	for _, row := range rows {
		periods = append(periods, row.Period)
	}
	parts, err := timelineParts(period, periods)
	if err != nil {
		return err
	}
	// 逐段区分责任缺失和多账套重叠。
	for _, part := range parts {
		count := primaryCoverCount(part, rows)
		if count == 0 {
			return orgfacts.ErrMissing
		}
		if count > 1 {
			return orgfacts.ErrConflict
		}
	}
	return nil
}

// validatePrimaryBook 核验责任行的账套、期间及核准材料。
func validatePrimaryBook(row PrimaryBook) error {
	if row.BookID <= 0 || !validWindow(row.Period) {
		return orgfacts.ErrInvalid
	}
	if row.Revision <= 0 || !validCoverageEvidence(row.Evidence) {
		return orgfacts.ErrMissing
	}
	return nil
}

// validCoverageAssignment 核验覆盖计算所需的最小任职身份和期间。
func validCoverageAssignment(a orgfacts.Assignment) bool {
	return a.TenantID > 0 && a.OrgID > 0 && a.BookID > 0 && validWindow(a.Period)
}

// validCoverageEvidence 核准依据不隐式裁剪，也不接受空字符或超长文本。
func validCoverageEvidence(value string) bool {
	return value != "" && strings.TrimSpace(value) == value && utf8.ValidString(value) &&
		!strings.ContainsRune(value, 0) && utf8.RuneCountInString(value) <= 500
}

// primaryCoverCount 统计完整覆盖当前切片的非汇总责任行。
func primaryCoverCount(part orgfacts.Period, rows []PrimaryBook) int {
	count := 0
	for _, row := range rows {
		if periodCovers(row.Period, part) {
			count++
		}
	}
	return count
}
