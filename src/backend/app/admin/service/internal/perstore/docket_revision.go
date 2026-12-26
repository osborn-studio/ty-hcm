// 退回和撤回共享原单的版本、当时提交绑定及处理身份核验，开稿时不回填历史。
package perstore

import (
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/flow"
)

// DocketRevision 在锁内从实际原单与授权会话装载。Owner 由办理代次和经办参与记录还原。
type DocketRevision struct {
	Record   *ent.HcmCase      // 当前原单。
	Row      *ent.HcmRevision  // 当前审批修订。
	Docket   *ent.HcmPerDocket // 当前办理代次。
	Progress flow.Revision     // 原送审进度。
	Owner    flow.Actor        // 本次获权的经办人。
}

// Return 只输出应关闭的原修订，自动开稿仍在原审批事务内由实际办理记录推进。
func (q DocketRevision) Return(c flow.Decision) (flow.Revision, error) {
	d := q.Docket
	if d == nil || !draftStored(q.Row) || d.TenantID != q.Row.TenantID || d.BookID != q.Row.BookID || d.CaseID != q.Row.CaseID ||
		d.OwnerEpoch < 1 || d.OwnerBindingID != q.Owner.BindingID || d.OwnerMember != int64(q.Owner.MemberID) {
		return flow.Revision{}, flow.ErrConflict
	}
	r := *q.Row
	// 已经正式接手的草稿按送审时的绑定核对。仅调整内存判定值，原创建人永远保留。
	if d.OwnerEpoch > 1 && q.Owner == q.Progress.Owner && q.Progress.Submitter == q.Owner {
		r.OwnerMemberID, r.OwnerBindingID = d.OwnerMember, d.OwnerBindingID
	}
	g := revisionGuard{record: q.Record, row: &r, currentID: d.RevisionID, progress: q.Progress, owner: q.Owner}
	move, err := g.redraft(c)
	return move.closed, err
}
