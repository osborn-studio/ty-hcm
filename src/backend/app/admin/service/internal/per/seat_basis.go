// 新写入使用独立的岗位名册和待遇核准版，沿用已有雇佣、组织和成本覆盖规则。
package per

import (
	"strings"

	"go-wind-admin/app/admin/service/internal/orgfacts"
)

// StaffingVersion 由锁内核准岗位或待遇及其归属映射还原，不接受界面自报。
type StaffingVersion struct {
	Tenant   uint32          // 企业
	Book     int64           // 核算账套
	Org      uint32          // 门店
	Employer string          // 实际雇主
	Worksite string          // 工作地点
	Segment  string          // 对应任职段
	Period   orgfacts.Period // 版本适用期
	Kind     string          // 岗位或待遇
	Position string          // 稳定岗位
	Quota    string          // 稳定额度
	Policy   int64           // 核准政策
	Version  int64           // 采用的具体版本
	Group    string          // 工资组
	Currency string          // 币种
	Unit     string          // 待遇单位
	AmountID int64           // 授权范围内的密封金额引用
}

// CheckStaffing 新单先验全期主岗、组织、分摊和日历，再逐段查新版依据。
func (p CoveragePlan) CheckStaffing(versions []StaffingVersion) error {
	if err := p.Check(); err != nil {
		return err
	}
	bySegment := make(map[string][]StaffingVersion)
	for _, v := range versions {
		bySegment[v.Segment] = append(bySegment[v.Segment], v)
	}
	// 同一段需要各自完整的岗位和待遇版本。
	for _, s := range p.Segments {
		if err := checkStaffingSegment(s.Assignment, bySegment[s.Assignment.Segment]); err != nil {
			return err
		}
	}
	return nil
}

// checkStaffingSegment 每类实际来源单独覆盖整期，不能用当前版本猜历史。
func checkStaffingSegment(a orgfacts.Assignment, versions []StaffingVersion) error {
	bounds := make([]orgfacts.Period, 0, len(versions))
	for _, v := range versions {
		if !v.matches(a) {
			return orgfacts.ErrConflict
		}
		bounds = append(bounds, v.Period)
	}
	// 按两种来源的全部边界拆片，每片独立核验。
	parts, err := timelineParts(a.Period, bounds)
	if err != nil {
		return err
	}
	for _, part := range parts {
		if err = checkStaffingPart(part, versions); err != nil {
			return err
		}
	}
	return nil
}

// matches 统一核对本段归属，不把平台账号的岗位当历史版本。
func (v StaffingVersion) matches(a orgfacts.Assignment) bool {
	if v.Tenant != a.TenantID || v.Book != a.BookID || v.Org != a.OrgID || v.Employer != a.Employer || v.Worksite != a.Worksite {
		return false
	}
	if v.Version <= 0 || v.Policy <= 0 {
		return false
	}
	// 岗位核稳定额度，待遇核工资组、币种与密封引用。
	switch v.Kind {
	case "POST":
		return v.Position == a.Position && v.Quota == a.Quota
	case "PAY":
		return v.Group == a.PayGroup && v.Currency == a.Currency && strings.TrimSpace(v.Unit) != "" && v.AmountID > 0
	default:
		return false
	}
}

// checkStaffingPart 开放切片只认开放版本，重复和缺失分别处理。
func checkStaffingPart(p orgfacts.Period, versions []StaffingVersion) error {
	seen := make(map[string]bool)
	for _, v := range versions {
		if !periodCovers(v.Period, p) {
			continue
		}
		// 每种来源在同一切片上只允许一个版本。
		if seen[v.Kind] {
			return orgfacts.ErrConflict
		}
		seen[v.Kind] = true
	}
	if !seen["POST"] || !seen["PAY"] {
		return orgfacts.ErrMissing
	}
	return nil
}
