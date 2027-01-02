// 实际查验改期批准后单独提交原执行尝试，仍由原有执行链投递并留独立回执。
package directory

import (
	"context"
	"fmt"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/flow"
)

// dateVisit 从锁内实到事实和已登录查验者提取，页面不能指定。
type dateVisit struct {
	Fact       int64      // 实到事实
	Inspection int64      // 本次亲验
	Signer     flow.Actor // 提交人即原签署人
	ActorKey   string     // 原请求身份
}

// dateContinuation 只在本次批准已落实后产生，不向重放和旧申请发放。
type dateContinuation struct {
	visit    dateVisit // 冻结的亲验
	root     int64     // 原入职
	revision int64     // 改期修订
	amend    int64     // 改期执行
}

// canReadDate 按当前权限重验原单提交或到岗改期权。
func (t *approvalTicket) canReadDate() bool {
	return t.me != nil && (t.currentOwner() && t.permit(t.me, "entry", "submit", "DRAFT") || t.rescheduleArrivalPermit())
}

// continueDate 独立的原执行沿用已提交的改期，不回滚或重发改期指令。
func (w Workflow) continueDate(ctx context.Context, a *dateContinuation) error {
	var delivery *entryDelivery
	err := w.runPERAction(ctx, a.root, true, func(x *workSession) error {
		delivery = nil
		t, err := x.executionTicket(a.root)
		if err != nil {
			return err
		}
		t.auto = a
		delivery, err = t.dispatchDate()
		return err
	})
	// 未知结果保留待核尝试，不能因新投递失败重跑批准。
	if err == nil && delivery != nil {
		w.deliverEntry(ctx, delivery, nil)
	}
	return err
}

// dateOperator 重查签署人的实际成员、绑定及实时派发授权，不借用审批人的权限。
func (t *entryExecution) dateOperator() error {
	a := t.auto
	if a == nil {
		return nil
	}
	instr := t.registered.Instruction
	if instr.AmendID == nil || *instr.AmendID != a.amend {
		return ErrConflict
	}
	m := t.team.Members[a.visit.Signer.MemberID]
	if m == nil || workActor(m) != a.visit.Signer || !t.arrivalPermitFor(m) {
		return ErrForbidden
	}
	t.registered.Actor = a.visit.Signer
	return nil
}

// dateRequest 同一次改期只有一个请求号，操作人记原查验人，批准后续办和后台接着办都认它。
func (x *workSession) dateRequest(a *dateContinuation) flow.Request {
	req := x.request("DISPATCH", dateRequestKey(a.amend), caseRef(a.root), a.visit)
	req.ActorKey, req.ActionCode = a.visit.ActorKey, "PER_DISPATCH"
	return req
}

// dateRequestKey 按改期执行编号生成，重试不换号。
func dateRequestKey(amend int64) string { return fmt.Sprintf("date-auto-%d", amend) }

// dispatchDate 复用已登记原单派发前的完整核对、尝试登记和处理方。
func (t *entryExecution) dispatchDate() (*entryDelivery, error) {
	a := t.auto
	req := t.dateRequest(a)
	if old, err := t.prior(req); err != nil || old != nil {
		return nil, err
	}
	if err := t.loadRegistered("DISPATCH"); err != nil {
		return nil, err
	}
	q := &api.PersonnelApprovalAction{Action: "DISPATCH"}
	next, err := t.registeredStep(q, false)
	if err != nil {
		return nil, err
	}
	// 只有本次新登记尝试可进入投递，重放不得取得投递权。
	if _, err = t.writeRegistered(q, req, next); err != nil {
		return nil, err
	}
	t.delivery.auto = a
	return t.delivery, nil
}
