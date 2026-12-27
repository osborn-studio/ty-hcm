// 免占劳务主职仅跳过席位覆盖核验，仍逐项复验原任职依据。
package directory

import (
	"go-wind-admin/app/admin/service/internal/perstore"
)

// reviewExemptExit 正式建稿与送审、批准共用确认时的核验，冻结相同原件。
func (x *transferChange) reviewExemptExit() error {
	var w perstore.ExitWork
	if err := w.Load(x.ctx, x.Tx, x.job); err != nil {
		return err
	}
	if x.segment.Kind != "PRIMARY" || len(w.Exemption) != 1 {
		return ErrConflict
	}
	x.exitProof = w.Exemption
	for _, b := range w.Basis {
		if b.SegmentID == x.segment.ID && b.ReplacedBy == nil {
			x.basis = append(x.basis, b)
		}
	}
	return x.basisReady()
}
