// 工资核算依据核对接口仅供先行测试绑定，业务规则由后续实现补全。
package perstore

import "go-wind-admin/app/admin/service/internal/data/ent"

// CheckPayrollBasis 核对当前输出片的完整任职批准依据。
func CheckPayrollBasis(job *ent.HcmPerEmployment, seg *ent.HcmPerSegment, rows []*ent.HcmPerBasis) error {
	return nil
}
