// 已提交异动只允许回看当前对照，不再回传可编辑的原稿和名册。
package directory

import (
	"fmt"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
)

// moveVisible 专项处置人没有经办授权时，只能看真正需要其核查的行。
func (p *pageTicket) moveVisible() bool {
	return !p.moveOnly || p.cancelConfirm() || p.lockedMove && p.canCheckMove("BLOCK")
}

// moveProgress 受理版本与实际经办或执行权限缺一不可。
func (t *approvalTicket) moveProgress(q *api.PersonnelCompareQuery) (*api.PersonnelCompareReply, error) {
	if t.owners == nil || t.owners.docket.Kind != "MOVE" || t.body.Term == nil || t.Value.State == "VOID" || !t.matchesDocket(t.owners.docket) {
		return nil, ErrForbidden
	}
	p := t.pageScope(Workflow{})
	if p == nil || !p.home {
		return nil, ErrForbidden
	}
	if err := t.moveDecisions([]*pageTicket{p}); err != nil {
		return nil, err
	}
	// 跨店原文只有同时获权的经办人或具备本单执行资格的人可查。
	if !p.moveVisible() || !p.fullMoveView() {
		return nil, ErrForbidden
	}
	if fmt.Sprint(t.row.ID) != q.RevisionId || fmt.Sprint(t.Value.Number) != q.RevisionNo || fmt.Sprint(t.Value.Version) != q.ExpectedVersion {
		return nil, ErrConflict
	}
	c := &comparison{approvalTicket: t, doc: p.doc, handling: true, detail: &api.PersonnelComparison{}}
	c.out = &api.PersonnelCompareReply{Comparison: c.detail}
	return c.moveReview(p)
}

// fullMoveView 接收审批或单侧列表权限不包含原单完整字段。
func (p *pageTicket) fullMoveView() bool {
	return p.t.permit(p.t.me, "entry", "submit", "DRAFT") || p.canCheckMove("DISPATCH") || p.cancelConfirm() || p.lockedMove && p.canCheckMove("BLOCK")
}

// moveReview 独立复核人可以查阅本次取消依据，按原件查阅留痕。
func (c *comparison) moveReview(p *pageTicket) (*api.PersonnelCompareReply, error) {
	if err := c.loadFields(); err != nil {
		return nil, err
	}
	if err := c.workChange(); err != nil {
		return nil, err
	}
	if err := c.history(); err != nil {
		return nil, err
	}
	// 首签与执行版本都必须仍然有效。
	if p.cancelConfirm() && c.allows("opinion") {
		d := p.waitingCancel
		v, err := c.readNote(valueOf(d.ReasonRef), d.CommandID)
		if err != nil {
			return nil, err
		}
		c.detail.CancelReason = compareText(v)
	}
	return c.out, nil
}
