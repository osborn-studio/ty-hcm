// 任职依据按完整任职时间线复核：所有变化日先切片，逐段沿用 orgfacts 的既有校验，开放末段不虚构终点。
package per

import (
	"fmt"

	"go-wind-admin/app/admin/service/internal/orgfacts"
)

// CheckReferenceCoverage 按完整任职时间线逐段复核岗位、名额占用和工资组依据。
func CheckReferenceCoverage(a orgfacts.Assignment, refs []orgfacts.Reference) error {
	parts, err := refCovParts(a, refs)
	if err != nil {
		return err
	}
	for _, part := range parts {
		// 每个切片内依据恒定，任一段不通过即拒绝整段任职。
		if err = refCovPart(a, refs, part); err != nil {
			return err
		}
	}
	return nil
}

// refCovParts 仅同企业、组织和段号的资料参与全期切分。
func refCovParts(a orgfacts.Assignment, refs []orgfacts.Reference) ([]orgfacts.Period, error) {
	var bounds []orgfacts.Period
	for _, r := range refs {
		if refCovApplies(a, r) {
			bounds = append(bounds, r.Period)
		}
	}
	return timelineParts(a.Period, bounds)
}

// refCovPart 复核一个切片：有限切片直接交给既有校验，开放末段先认无截止依据再用首个自然日核对条件。
func refCovPart(a orgfacts.Assignment, refs []orgfacts.Reference, part orgfacts.Period) error {
	if part.Until != "" {
		return orgfacts.CheckReferences(segmentScope(a, part), a, refs)
	}
	// 开放末段每类引用都只能由一条无截止依据覆盖，按月末或虚构终点都不算数。
	if err := refCovOpenTail(a, refs, part); err != nil {
		return err
	}
	// 条件在整个开放末段恒定，首个自然日足以核到岗位、占用、发薪方和币种。
	probe, err := finiteProbe(part)
	if err != nil {
		return err
	}
	return orgfacts.CheckReferences(segmentScope(a, probe), a, refs)
}

// refCovOpenTail 开放末段的每类引用都只能有一条无截止依据与之相交。
func refCovOpenTail(a orgfacts.Assignment, refs []orgfacts.Reference, tail orgfacts.Period) error {
	for _, kind := range []string{"POSITION", "QUOTA", "PAY_GROUP"} {
		open, total := refCovTailUse(a, refs, kind, tail)
		// 有截止的依据覆盖不了开放末段。
		if open == 0 {
			return fmt.Errorf("%w：开放末段 %s 缺少无截止依据", orgfacts.ErrMissing, kind)
		}
		// 多条依据相交时无法确定唯一适用的一条。
		if total > 1 {
			return fmt.Errorf("%w：开放末段 %s 有多条依据相交", orgfacts.ErrConflict, kind)
		}
	}
	return nil
}

// refCovTailUse 统计与开放末段相交的同类依据条数，以及其中无截止的条数。
func refCovTailUse(a orgfacts.Assignment, refs []orgfacts.Reference, kind string, tail orgfacts.Period) (open, total int) {
	for _, r := range refs {
		// 只数本任职段适用且与末段相交的同类记录。
		if refCovApplies(a, r) && r.Kind == kind && intersectsWindow(tail, r.Period) {
			total++
			if r.Period.Until == "" {
				open++
			}
		}
	}
	return open, total
}

// refCovApplies 判断依据是否属于本企业、本组织和本任职段，口径与 orgfacts 一致。
func refCovApplies(a orgfacts.Assignment, r orgfacts.Reference) bool {
	return r.TenantID == a.TenantID && r.OrgID == a.OrgID && r.Segment == a.Segment
}
