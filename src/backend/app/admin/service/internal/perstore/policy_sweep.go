// 暂存清理作业的登记内容只有一个开关。清理时刻和保存天数不在这里设置。
package perstore

import "go-wind-admin/app/admin/service/internal/roles"

// sweepPolicy 登记和停用共用一种内容，两次都要两人核对。
type sweepPolicy struct {
	policyArea
	Enabled *bool `json:"enabled"` // 真为登记，假为停用，不填不收
}

// parseSweep 必须写明开关。漏填不能当成停用，多写别的字段也不收。
func (s policySpec) parseSweep(raw []byte) (policySpec, error) {
	s.sweep = &sweepPolicy{}
	if decode(raw, s.sweep) != nil || s.sweep.Enabled == nil {
		return policySpec{}, roles.ErrInvalid
	}
	return s, nil
}
