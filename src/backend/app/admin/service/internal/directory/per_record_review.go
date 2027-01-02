// 两名实际办理人分别对照锁内清单，经办与终审不能共享确认。
package directory

import (
	"context"
	"fmt"
	"slices"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/per"
)

// InspectRecordPair 仅当前经办或待办实办人能读取双方去向。
func (w Workflow) InspectRecordPair(ctx context.Context, in *api.RecordPairTarget) (*api.RecordPairInventory, error) {
	id, err := per.RecordID(in.GetCaseId())
	if err != nil || fmt.Sprint(id) != in.CaseId {
		return nil, ErrInvalid
	}
	var out *api.RecordPairInventory
	err = w.runPERAction(ctx, id, false, func(x *workSession) error {
		t, err := x.recordTicket(id)
		if err != nil {
			return err
		}
		// 确认实际修订和当次可见范围后才组成清单。
		if err = t.checkInspection(in.RevisionId); err != nil {
			return err
		}
		out, err = t.pair.inspectPair()
		return err
	})
	return out, err
}

// checkInspection 仅在动作权通过后读取双方材料。
func (t *approvalTicket) checkInspection(revision string) error {
	if fmt.Sprint(t.row.ID) != revision {
		return ErrConflict
	}
	if err := t.selectRule(); err != nil {
		return err
	}
	if !t.inspectAllowed() {
		return ErrForbidden
	}
	return t.verifyPairSource()
}

// inspectAllowed 未送审时核发起资格，进入审批后按当前池行复查。
func (t *approvalTicket) inspectAllowed() bool {
	if t.row.ApprovalState == "DRAFT" {
		return t.canAct("SUBMIT")
	}
	return t.row.ApprovalState == "PENDING" && t.canAct("APPROVE")
}

// recordTicket 没有新的双侧登记时不能借旧件回填。
func (x *workSession) recordTicket(id int64) (*approvalTicket, error) {
	rows, err := x.approvalTickets(id)
	if err != nil {
		return nil, err
	}
	if len(rows) != 1 || rows[0].body.Pair == nil || rows[0].pool == nil || x.me == nil {
		return nil, ErrForbidden
	}
	return rows[0], nil
}

// verifyPairSource 送审、核对和在审确认均重新检查冻结依据和当前资料。
func (t *approvalTicket) verifyPairSource() error {
	if t.pair == nil {
		if _, err := t.loadTerm(); err != nil {
			return err
		}
	}
	v := t.pair.termChange
	if v.digest != t.body.Digest || orgDigest(v.proof) != orgDigest(t.body.Term) {
		return ErrConflict
	}
	return t.pair.materials()
}

// inventory 保留逐条去向与公司现号，列表顺序固定，核实摘要不依赖客户端指定原主。
func (z *recordCheck) inventory() *api.RecordPairInventory {
	k := &z.check
	out := &api.RecordPairInventory{Kind: k.Kind, FromNumber: z.r.From, ToNumber: z.r.To, FromUse: k.From.Use, ToUse: k.To.Use}
	for _, row := range z.r.Impact {
		out.Items = append(out.Items, &api.RecordPairItem{Category: row.Kind, Reference: row.Key, Recipient: row.New, Original: compareText(row.Old)})
	}
	for _, o := range z.facts.Owners {
		if z.plan.CompanyOwners[o.CompanyKey] == o.ID {
			out.Companies = append(out.Companies, &api.RecordPairCompany{Company: o.CompanyKey, StaffNumber: o.StaffNo})
		}
	}
	z.archives(out)
	z.cardItems(out)
	out.Basis = orgDigest(z.row.ID, z.row.Version, z.body.Digest, out, k.Traces)
	return out
}

// ReviewRecordPair 只承接经办提交与独立批准；预览和确认通过同一事务边界。
func (w Workflow) ReviewRecordPair(ctx context.Context, in *api.RecordPairReview) (*api.PersonnelApprovalReceipt, error) {
	q := in.GetAction()
	id, err := per.RecordID(q.GetCaseId())
	if err != nil || fmt.Sprint(id) != q.CaseId || !slices.Contains([]string{"SUBMIT", "APPROVE"}, q.Action) {
		return nil, ErrInvalid
	}
	write := q.RequestId != ""
	if !validApproval(q, write) || q.ExecutionVersion != "" || q.TakeoverMemberId != 0 || in.From == nil || in.To == nil {
		return nil, ErrInvalid
	}
	var out *api.PersonnelApprovalReceipt
	// 只把当次输入交给当前修订，不写入审批原件。
	err = w.runPERAction(ctx, id, write, func(x *workSession) error {
		t, err := x.recordTicket(id)
		if err != nil {
			return err
		}
		t.pairReview = in
		out, err = t.respond(q, write, false)
		return err
	})
	return out, err
}

// reviewPair 限制通用动作提交，仍允许退回与撤回保留原单。
func (t *approvalTicket) reviewPair(action string, write bool) error {
	if t.body.Pair == nil || action != "SUBMIT" && action != "APPROVE" {
		return nil
	}
	in := t.pairReview
	if in == nil || t.pool == nil {
		return ErrInvalid
	}
	if err := t.verifyPairSource(); err != nil {
		return err
	}
	actual := t.pair.inventory()
	if actual.Basis != in.Basis || orgDigest(actual.Items) != orgDigest(in.Items) {
		return ErrConflict
	}
	// 双方核对须在写入前完成，确认凭据包括选定引用与核实结论，不包括本次号码。
	if err := t.pair.decide(in, write); err != nil {
		return err
	}
	t.proof = orgDigest(t.proof, in.Basis, t.pair.evidence(), in.FromReceipt, in.ToReceipt)
	return nil
}
