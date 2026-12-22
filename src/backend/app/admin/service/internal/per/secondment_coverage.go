// 派出雇佣已独立核验，接收侧只核验非主职的有限依据。
package per

import "go-wind-admin/app/admin/service/internal/orgfacts"

// CheckAdditional 接收段不能改变既存主职的连续性。
func (p CoveragePlan) CheckAdditional(s SegmentBasis) error {
	a := s.Assignment
	if (a.Kind != "SECONDMENT" && a.Kind != "PART_TIME") || !validWindow(a.Period) || a.Period.Until == "" {
		return orgfacts.ErrInvalid
	}
	return p.checkBasis(s)
}
