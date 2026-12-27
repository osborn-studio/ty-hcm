// 历史送审只读原受理，退审则定位直接后继。旧版本不能重新进入实际写入逻辑。
package directory

import (
	"fmt"
	"strconv"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	r "go-wind-admin/app/admin/service/internal/data/ent/hcmrevision"
)

// previousDocket 旧指派手动开稿前的接收或退回也属于原修订。
func (t *approvalTicket) previousDocket(q *api.PersonnelApprovalAction) bool {
	return q.RevisionNo != fmt.Sprint(t.row.RevisionNo) && (q.Action == "SUBMIT" || t.singleDecision(q.Action) ||
		t.owners != nil && (poolRecovery(q.Action) || q.Action == "RETURN" || q.Action == "WITHDRAW" || q.Action == "EXCEPTION_RETURN"))
}

// replayDocket 仍核原规则、委托、账号绑定和原审批授权，禁止借退回请求读新稿内容。
func (t *approvalTicket) replayDocket(q *api.PersonnelApprovalAction) (*api.PersonnelApprovalReceipt, error) {
	rows, err := t.previousRevisions(q)
	if err != nil {
		return nil, err
	}
	old, err := t.pastDocket(rows[0])
	if err != nil {
		return nil, err
	}
	// 回执所属修订以原受理的结果引用为准，不能用新稿的受理号。
	cmd, err := old.priorDocket(q)
	if err != nil {
		return nil, err
	}
	// 手动重开是另一笔命令，旧决定不得套用自动开稿的后继回执。
	if q.Action == "SUBMIT" || old.pool != nil && poolRecovery(q.Action) || old.singleDecision(q.Action) {
		return old.approvalReceipt(q, cmd, true)
	}
	if err = old.priorAuthority(q); err != nil {
		return nil, err
	}
	return old.successorReceipt(rows[1]), nil
}

// previousRevisions 在本账本单内定位请求修订和唯一的直接后继。
func (t *approvalTicket) previousRevisions(q *api.PersonnelApprovalAction) ([]*ent.HcmRevision, error) {
	n, err := strconv.ParseInt(q.RevisionNo, 10, 32)
	if err != nil || n < 1 || n >= int64(t.row.RevisionNo) || fmt.Sprint(n) != q.RevisionNo {
		return nil, ErrConflict
	}
	rows, err := t.Tx.HcmRevision.Query().Where(r.TenantID(t.row.TenantID), r.BookID(t.row.BookID), r.CaseID(t.record.ID),
		r.FormKey(t.row.FormKey), r.FormVersion(t.row.FormVersion), r.RevisionNoIn(int32(n), int32(n)+1)).Order(ent.Asc(r.FieldRevisionNo)).All(t.ctx)
	if err != nil {
		return nil, err
	}
	// 连续编号不足以证明两笔修订关联。
	if len(rows) != 2 || rows[1].PreviousID == nil || *rows[1].PreviousID != rows[0].ID {
		return nil, ErrConflict
	}
	return rows, nil
}

// pastDocket 只在内存重建原修订的审批上下文，绝不更新当前办理指针。
func (t *approvalTicket) pastDocket(row *ent.HcmRevision) (*approvalTicket, error) {
	if row.ApprovalState != "RETURNED" && row.ApprovalState != "WITHDRAWN" {
		return nil, ErrConflict
	}
	old := &approvalTicket{ticket: &ticket{workSession: t.workSession, record: t.record, row: row}, rulesPER: t.rulesPER, aliases: t.aliases}
	if t.owners != nil {
		d, owners := *t.owners.docket, *t.owners
		d.RevisionID = row.ID
		owners.docket, old.owners = &d, &owners
	}
	if !old.decode() || old.entryStore(old.body.Object) != old.body.Store {
		return nil, ErrConflict
	}
	// 按原任务而非当前稿件查当时池行。
	if err := t.attach([]int64{row.ID}, map[int64]*ticket{row.ID: old.ticket}); err != nil {
		return nil, err
	}
	if len(old.tasks) == 0 {
		return nil, ErrConflict
	}
	return old, old.selectPastRule()
}

// selectPastRule 旧指派与采用审批池的修订按原路径核对。
func (t *approvalTicket) selectPastRule() error {
	if t.tasks[0].PoolMode {
		if t.owners == nil {
			return ErrConflict
		}
		if err := t.loadPastPool(t.owners.docket); err != nil {
			return err
		}
	}
	return t.selectRule()
}

// loadPastPool 现场原件与授权按原受理重新验证。无权读取不能借历史回查补回。
func (t *approvalTicket) loadPastPool(d *ent.HcmPerDocket) error {
	all := []*approvalTicket{t}
	t.pool = &personnelTaskPool{docket: d, stored: map[int64][]*ent.HcmPerTaskPool{}}
	if err := t.poolHistory([]*ent.HcmPerDocket{d}, map[int64]*approvalTicket{d.CaseID: t}); err != nil {
		return err
	}
	if err := t.poolMaterials(all); err != nil {
		return err
	}
	return t.attachPoolRows(all)
}

// priorDocket 只接受原修订上已完成的同一命令，绝不对旧修订发起新办理。
func (t *approvalTicket) priorDocket(q *api.PersonnelApprovalAction) (*ent.HcmCommand, error) {
	req, err := t.approvalCommand(q)
	if err != nil {
		return nil, err
	}
	cmd, err := t.prior(req)
	if err != nil {
		return nil, err
	}
	if cmd == nil || cmd.ResultRef != fmt.Sprint(t.row.ID) || cmd.Outcome != "COMPLETED" {
		return nil, ErrConflict
	}
	return cmd, nil
}

// submissionAuthority 原提交人须仍是经办人并保有该单的提交权限。
func (t *approvalTicket) submissionAuthority(q *api.PersonnelApprovalAction, c *ent.HcmCommand) error {
	if _, err := t.decisionState(q, c); err != nil {
		return err
	}
	if !t.currentOwner() || !t.canAct("SUBMIT") {
		return ErrForbidden
	}
	return nil
}

// priorAuthority 只取原操作所需的完整授权。
func (t *approvalTicket) priorAuthority(q *api.PersonnelApprovalAction) error {
	switch q.Action {
	case "WITHDRAW":
		if t.Value.Submitter != workActor(t.me) || !t.currentOwner() || !t.permit(t.me, "withdraw", "approve", "PENDING") {
			return ErrForbidden
		}
	case "EXCEPTION_RETURN":
		last := t.tasks[len(t.tasks)-1]
		if !t.independentHandler(workActor(t.me)) || !t.permit(t.me, "exception_return", last.NodeCode, "BLOCKED") {
			return ErrForbidden
		}
	// 原审批人仍须持有可用的直接或受托来源。
	case "RETURN":
		_, err := t.replayed(q)
		return err
	default:
		return ErrConflict
	}
	return nil
}

// successorReceipt 只输出第一次自动开稿时的固定版本和原单资料，不取后来的字段或新受理号。
func (t *approvalTicket) successorReceipt(next *ent.HcmRevision) *api.PersonnelApprovalReceipt {
	// 按原节点复用首办的字段投影，接收人不能看到原职及调动两侧的明细。
	out := t.receipt()
	out.RevisionId, out.RevisionNo = fmt.Sprint(next.ID), fmt.Sprint(next.RevisionNo)
	// 自动开稿时没有受理号和待办代次，不带入旧件或重送后的进度。
	out.Version, out.State, out.Generation, out.AcceptNo = "1", "DRAFT", 0, ""
	return out
}
