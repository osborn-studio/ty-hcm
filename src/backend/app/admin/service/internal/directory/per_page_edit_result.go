// 原请求查询不写命令，只向仍具备经办资格的原受理人返回办理定位。
package directory

import (
	"context"
	"fmt"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/per"
)

// editResult 申请受理按工作取锁，修订受理按原单取锁。
func (w Workflow) editResult(ctx context.Context, q *api.PersonnelCompareQuery) (*api.PersonnelCompareReply, error) {
	scope, err := editScope(q)
	if err != nil {
		return nil, err
	}
	var out *api.PersonnelApprovalReceipt
	err = w.runPERScope(ctx, scope, false, func(x *workSession) error {
		var e error
		out, e = x.editReceipt(q)
		return e
	})
	if err != nil {
		return nil, err
	}
	return &api.PersonnelCompareReply{Result: out}, nil
}

// editScope 不允许先用请求号探查工作号，再指定任意动作。
func editScope(q *api.PersonnelCompareQuery) (*data.PERApprovalScope, error) {
	if q.Blocked || !validKey(q.RequestId) || q.ExpectedVersion != "" {
		return nil, ErrInvalid
	}
	if q.ResultAction == "CREATE" && per.TermReference(q.EmploymentNo) && q.CaseId == "" && q.RevisionId == "" && q.RevisionNo == "" {
		return data.MoveScope(q.EmploymentNo), nil
	}
	if (q.ResultAction != "SAVE" && q.ResultAction != "VOID") || q.EmploymentNo != "" || !compareVersion(q.CaseId) || !compareVersion(q.RevisionId) || !compareVersion(q.RevisionNo) {
		return nil, ErrInvalid
	}
	id, _ := per.RecordID(q.CaseId)
	return &data.PERApprovalScope{Case: id}, nil
}

// editReceipt 绑定本人、选账、实际原动作和原对象，不接受他人或异账套回执。
func (x *workSession) editReceipt(q *api.PersonnelCompareQuery) (*api.PersonnelApprovalReceipt, error) {
	if x.me == nil {
		return nil, ErrForbidden
	}
	r := x.request("PAGE", q.RequestId, "case:"+q.CaseId, nil)
	r.ActorKey, r.ActionCode = x.personnelActor(x.me.BindingID), "PER_REVISION_"+q.ResultAction
	if q.ResultAction == "CREATE" {
		r.ActionCode, r.ObjectKey = "PER_MOVE_CREATE", "move:"+orgDigest(q.EmploymentNo)
	}
	return x.findEditReceipt(q, r)
}

// findEditReceipt 未命中的请求一律禁止，不能借错误码探知其他人的受理情况。
func (x *workSession) findEditReceipt(q *api.PersonnelCompareQuery, r flow.Request) (*api.PersonnelApprovalReceipt, error) {
	cmd, err := x.priorRow(r)
	if ent.IsNotFound(err) {
		return nil, ErrForbidden
	}
	if err != nil {
		return nil, err
	}
	// 只读查询绝不能转入建单、改稿或删除。
	if cmd == nil || cmd.Outcome != "COMPLETED" || cmd.ObjectKey != r.ObjectKey {
		return nil, ErrForbidden
	}
	if q.ResultAction == "CREATE" {
		return (&approvalTicket{ticket: &ticket{workSession: x}}).moveReceipt(cmd)
	}
	return x.revisionResult(q, cmd)
}

// revisionResult 已作废草稿不能再次读取内容，仍可查询本次动作的无敏感回执。
func (x *workSession) revisionResult(q *api.PersonnelCompareQuery, cmd *ent.HcmCommand) (*api.PersonnelApprovalReceipt, error) {
	id, _ := per.RecordID(q.CaseId)
	t, err := x.oneDateApproval(id)
	if err != nil {
		return nil, err
	}
	req := &api.PageRevisionRequest{CaseId: fmt.Sprint(id), RevisionId: q.RevisionId, RevisionNo: q.RevisionNo}
	v := pageRevision{approvalTicket: t, q: req}
	if err = v.currentPage(); err != nil {
		return nil, err
	}
	return v.replayRevision(cmd.ResultRef, q.ResultAction)
}
