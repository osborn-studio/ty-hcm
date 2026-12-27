// 工资前后对照单独核验并留痕，普通工作台和执行回执不含金额。
package directory

import (
	"context"
	"fmt"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/per"
)

// MovePay 在同一选账事务内重新验证工作和本次待办，审计失败不返回内容。
func (w Workflow) MovePay(ctx context.Context, in *api.PersonnelMovePayQuery) (*api.PersonnelMovePayReply, error) {
	id, err := per.RecordID(in.GetCaseId())
	if err != nil || !validKey(in.GetRequestId()) {
		return nil, ErrInvalid
	}
	var out *api.PersonnelMovePayReply
	err = w.runPERAction(ctx, id, true, func(x *workSession) error {
		items, e := x.approvalTickets(id)
		if e != nil {
			return e
		}
		if len(items) != 1 || !items[0].canReadPay() {
			return ErrForbidden
		}
		// 回查也须经本次权限和原始金额比对。
		out, e = items[0].readPay(in)
		return e
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// canReadPay 只给原经办和当前池中有实际资格的批准人查看。
func (t *approvalTicket) canReadPay() bool {
	if !t.changesAmount() || t.pool == nil || t.entryStore(t.body.Object) != t.body.Store {
		return false
	}
	if t.Value.State != "DRAFT" && t.Value.State != "PENDING" {
		return false
	}
	if t.selectRule() != nil {
		return false
	}
	if t.currentOwner() && t.canAct("SUBMIT") {
		return true
	}
	return t.Value.State == "PENDING" && t.canAct("APPROVE") && t.fixed.rule.Nodes[t.Value.Step-1].Code == "approve"
}

// readPay 原单重验后才有权限读取前后值。
func (t *approvalTicket) readPay(in *api.PersonnelMovePayQuery) (*api.PersonnelMovePayReply, error) {
	v, err := t.loadTerm()
	if err != nil {
		return nil, err
	}
	if t.Value.State == "PENDING" {
		if err = v.moveVersions(); err != nil {
			return nil, err
		}
	}
	if err = v.auditSalary(in); err != nil {
		return nil, err
	}
	// 解密得到的临时值只进入受控回执。
	before, after, err := v.salary.Pair.Amounts(t.ctx, t.Tx, v.job)
	if err != nil {
		return nil, err
	}
	old, next := v.salary.Old, v.salary.combination()
	return &api.PersonnelMovePayReply{Before: before, After: after, Unit: old.UnitKey, Currency: old.Currency, PayGroup: old.PayGroup,
		AfterUnit: next.UnitKey, AfterCurrency: next.Currency, AfterPayGroup: next.PayGroup}, nil
}

// auditSalary 绑定原单及当前修订，事件只包含查看范围与密文摘要。
func (v *termChange) auditSalary(in *api.PersonnelMovePayQuery) error {
	obj := caseRef(v.record.ID)
	q := v.request("PAY_VIEW", in.RequestId, obj, in)
	q.ActionCode, q.ActorKey = "PER_PAY_VIEW", v.personnelActor(v.me.BindingID)
	q.Digest = orgDigest(q.Digest, v.row.ID, v.digest)
	old, err := v.prior(q)
	if err != nil || old != nil {
		return err
	}
	// 查看事件与业务动作分离，不能由普通审批日志替代。
	cmd, err := v.workSession.record(q, fmt.Sprint(v.row.ID), "COMPLETED")
	if err != nil {
		return err
	}
	_, err = v.log(cmd, obj, workLog{Revision: v.Value.Number, Receipt: "PAY_VIEW"})
	return err
}
