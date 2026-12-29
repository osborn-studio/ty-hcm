// 受阻的姓名更正沿用原稿整组复核，重派授权、预览、命令和重放与入职共用。
package directory

import "go-wind-admin/app/admin/service/internal/data/ent"

// retryGroup 资料更正需保留全部当前行且不能含强命中，空组允许记入新的无同名依据。
func (in nameRefreshInput) retryGroup(d *ent.HcmPerDocket, rows []*ent.HcmPerReview) (nameRefreshState, error) {
	if in.ticket.row.FormKey != "profile" {
		return in.rebuild(d, rows)
	}
	st, err := in.profileNameGroup(d)
	if err != nil {
		return st, err
	}
	if len(rows) == 0 || len(st.rows) != len(rows) {
		return st, ErrConflict
	}
	// 整组须均处于受阻状态，不允许覆盖待核或已有意见的行。
	for _, r := range st.rows {
		if r.State != "BLOCKED" && !(r.State == "RETURNED" && r.ReasonRef != nil && r.Verdict == nil && r.CheckCommandID == nil && r.ProofID == nil) {
			return st, ErrConflict
		}
	}
	return st, nil
}
