// 经办按原单查看退补意见，不继承核对人查看其他员工或证件的权限。
package directory

import (
	"context"
	"fmt"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	g "go-wind-admin/app/admin/service/internal/data/ent/hcmpergroup"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// nameSupplements 从当前账套的原单核准经办，委托来源不能借查询看到核对意见。
func (w Workflow) nameSupplements(ctx context.Context, q *api.NameTaskQuery) (*api.NameTaskPage, error) {
	id, err := w.nameTarget(ctx, q)
	if err != nil {
		return nil, err
	}
	var page *api.NameTaskPage
	// 定位不代表授权，当前经办和在办范围都要在实际原单锁内重查。
	err = w.runPERAction(ctx, id, false, func(x *workSession) error {
		rows, err := x.nameTickets(id)
		if err != nil {
			return err
		}
		if len(rows) != 1 {
			return ErrForbidden
		}
		page, err = rows[0].supplementPage()
		return err
	})
	return page, err
}

// nameTarget 名单回执只有组号，先按本账套回查原单，不接受同时指定两个定位。
func (w Workflow) nameTarget(ctx context.Context, q *api.NameTaskQuery) (int64, error) {
	if q.ReviewId != 0 || q.SupplementCaseId < 0 || q.SupplementGroupId < 0 || (q.SupplementCaseId == 0) == (q.SupplementGroupId == 0) {
		return 0, ErrInvalid
	}
	if q.SupplementCaseId > 0 {
		return q.SupplementCaseId, nil
	}
	return w.rosterNameTarget(ctx, q.SupplementGroupId)
}

// rosterNameTarget 按组号和登记账套索引名单，不对外返回未核权的原单号。
func (w Workflow) rosterNameTarget(ctx context.Context, groupID int64) (int64, error) {
	var id int64
	err := w.run(ctx, false, false, func(x *workSession) error {
		a := x.Actor
		group, err := x.Tx.HcmPerGroup.Query().Where(g.TenantID(int64(a.TenantID)), g.BookID(a.BookID), g.ID(groupID), g.State("ACCEPTED"), g.RevisionIDNotNil()).Only(ctx)
		if err != nil {
			return ErrForbidden
		}
		// 只定位当前经办的名单原单。
		doc, err := x.Tx.HcmPerDocket.Query().Where(d.TenantID(group.TenantID), d.BookID(group.BookID), d.RevisionID(*group.RevisionID), d.OwnerMember(int64(a.MembershipID)), d.Kind("REVIEW")).Only(ctx)
		if err != nil {
			return ErrForbidden
		}
		id = doc.CaseID
		return nil
	})
	return id, err
}

// supplementPage 读取与补证完全相同的经办权限，过滤掉其他意见及已失效代次。
func (t *approvalTicket) supplementPage() (*api.NameTaskPage, error) {
	v := t.Value
	q := &api.PersonnelApprovalAction{RevisionNo: fmt.Sprint(v.Number), ExpectedVersion: fmt.Sprint(v.Version), Generation: v.Generation}
	if !t.redispatchAllowed(q) {
		return nil, ErrForbidden
	}
	d := t.owners.docket
	in := nameRefreshInput{ticket: t, at: t.Now}
	rows, err := in.active(d)
	if err != nil {
		return nil, err
	}
	return t.projectSupplements(d, rows)
}

// projectSupplements 返回最小定位和反馈，不向经办开放候选身份或核看链接。
func (t *approvalTicket) projectSupplements(doc *ent.HcmPerDocket, rows []*ent.HcmPerReview) (*api.NameTaskPage, error) {
	page := &api.NameTaskPage{CaseId: fmt.Sprint(doc.CaseID), RevisionNo: fmt.Sprint(t.Value.Number), Version: fmt.Sprint(t.Value.Version), Generation: t.Value.Generation}
	refs := map[int64]int64{}
	for _, r := range rows {
		if !needsNameProof(r) {
			continue
		}
		if r.MatchEpoch == nil || *r.MatchEpoch != doc.MatchEpoch || r.CheckCommandID == nil || r.ReasonRef == nil {
			return nil, ErrConflict
		}
		refs[*r.ReasonRef] = *r.CheckCommandID
		page.Items = append(page.Items, &api.NameTask{ReviewId: r.ID, CaseId: doc.CaseID, RevisionId: doc.RevisionID, State: r.State, Verdict: *r.Verdict, Generation: r.Generation, Version: r.Version})
	}
	return page, t.nameFeedback(rows, page, refs)
}

// nameFeedback 一次批量核验并按原核对行顺序投影，不能混入别的审核说明。
func (t *approvalTicket) nameFeedback(rows []*ent.HcmPerReview, page *api.NameTaskPage, refs map[int64]int64) error {
	if len(page.Items) == 0 {
		return nil
	}
	notes, err := perstore.NameNotes(t.ctx, t.Tx, t.owners.docket, refs)
	if err != nil {
		return err
	}
	// 只按上述已筛选的退补行顺序填充，不按候选序号猜测。
	i := 0
	for _, row := range rows {
		if needsNameProof(row) {
			page.Items[i].SupplementReason = notes[*row.ReasonRef]
			i++
		}
	}
	return nil
}

// needsNameProof 待补证与同人均退回，只有明确退补可以补交核实依据。
func needsNameProof(r *ent.HcmPerReview) bool {
	return r.State == "RETURNED" && r.Verdict != nil && *r.Verdict == "SUPPLEMENT"
}
