package directory

import (
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpersonbinding"
)

// markEnded 严格使用本企业本账套执行原件引用的已核准绑定。暂失授权、账户停用或证据不全均不能视为离职。
func (x *workSession) markEnded(all []*ticket) error {
	ids := blockedBindings(all)
	if len(ids) == 0 {
		return nil
	}
	rows, err := x.Tx.HcmPersonBinding.Query().Where(hcmpersonbinding.IDIn(ids...), hcmpersonbinding.EndedAtLTE(x.Now), hcmpersonbinding.EvidenceRefNEQ("")).All(x.ctx)
	if err != nil {
		return err
	}
	ended := map[int64]string{}
	for _, r := range rows {
		ended[r.ID] = r.PersonKey
	}
	for _, t := range all {
		t.ended = ended[t.Value.Owner.BindingID] == t.Value.Owner.PersonKey
	}
	return nil
}

// successor 只有已终止的组织申请允许另一位完整获权人员接手。接手后新建草稿且重新指派。
func (t *ticket) successor() bool {
	return t.current() && (t.ReturnedByException || t.execution != nil && t.execution.State == "TERMINATED") && t.canStart(t.me) && t.allow(t.me, "submit")
}

// blockedBindings 仅核对待处置的冻结身份。
func blockedBindings(all []*ticket) []int64 {
	var ids []int64
	for _, t := range all {
		if t.execution != nil && t.execution.State == "BLOCKED" && t.execution.InitiatorBindingID == t.Value.Owner.BindingID {
			ids = append(ids, t.Value.Owner.BindingID)
		}
	}
	return ids
}
