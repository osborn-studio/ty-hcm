// 受理后用真实责任核准记录和本单选择组成可回查的调动依据，不另建审批来源。
package perstore

import (
	"encoding/json"
	"go-wind-admin/app/admin/service/internal/data/ent"
)

// TransferBasis 保留采用的责任版标识，用本次调动原件的规范化摘要保存实际岗位及免占引用。
func (f *DutyFacts) TransferBasis(proof TermProof) (*ent.HcmPerPolicy, error) {
	raw, err := json.Marshal(proof)
	if err != nil {
		return nil, err
	}
	spec, err := normalizedSpec(raw)
	if err != nil {
		return nil, err
	}
	// 复制业务证据，不能更改政策本身。
	row := *f.Duty
	row.Spec, row.Digest = spec, digest(spec)
	return &row, nil
}
