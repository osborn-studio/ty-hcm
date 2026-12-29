// 卡住单据的只读名单与实际重派使用同一批锁内计算的审批来源。
package directory

import (
	"context"
	"fmt"
	"slices"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/per"
)

// ReassignmentCandidates 与原审批动作共用企业锁、选账和当前修订。
func (w Workflow) ReassignmentCandidates(ctx context.Context, q *api.PersonnelReassignmentQuery) (*api.PersonnelReassignmentReply, error) {
	id, err := per.RecordID(q.GetCaseId())
	if err != nil || fmt.Sprint(id) != q.CaseId || !validCandidateQuery(q) {
		return nil, ErrInvalid
	}
	var out *api.PersonnelReassignmentReply
	// 每次包括翻页均重查单据和当前待办，不签发命令证明。
	err = w.runPERAction(ctx, id, false, func(x *workSession) error {
		var e error
		out, e = x.currentCandidates(w, id, q)
		return e
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// currentCandidates 独立核对单按自己的原始用途核权，不能进入普通审批。
func (x *workSession) currentCandidates(w Workflow, id int64, q *api.PersonnelReassignmentQuery) (*api.PersonnelReassignmentReply, error) {
	if reviewKind(q.Action) {
		return x.reviewPage(w, id, q)
	}
	t, err := x.oneDateApproval(id)
	if err != nil {
		return nil, err
	}
	return t.reassignmentPage(q)
}

// validCandidateQuery 不允许负数、超长页和无界快照。
func validCandidateQuery(q *api.PersonnelReassignmentQuery) bool {
	return compareVersion(q.RevisionNo) && compareVersion(q.ExpectedVersion) && (((q.Action == "" || reviewKind(q.Action)) && q.Generation > 0) || (q.Action == "TAKEOVER" && q.Generation >= 0)) &&
		q.Page >= 0 && q.PageSize >= 0 && q.PageSize <= 100 && len(q.Snapshot) <= 128
}

// reassignmentPage 先验证独立处置权，旧代次不得查新一代候选。
func (t *approvalTicket) reassignmentPage(q *api.PersonnelReassignmentQuery) (*api.PersonnelReassignmentReply, error) {
	if q.Action == "TAKEOVER" {
		return t.takeoverPage(q)
	}
	if t.me == nil || t.pool == nil || t.entryStore(t.body.Object) != t.body.Store || t.row.FlowRuleID == nil {
		return nil, ErrForbidden
	}
	// 选择冻结规则时已按双方授权、回避和原件要求重建原池及新代名单。
	if err := t.selectRule(); err != nil {
		return nil, err
	}
	// 无人可换时，仅终止审批的处置人能看到空集。
	if !t.canAct("REASSIGN") && !t.canAct("EXCEPTION_RETURN") {
		return nil, ErrForbidden
	}
	v := t.Value
	// 已经重新分派或修订变化则失效。
	if q.Generation != v.Generation || q.RevisionNo != fmt.Sprint(v.Number) || q.ExpectedVersion != fmt.Sprint(v.Version) {
		return nil, ErrConflict
	}
	// 没有合格人时保留空页和快照，不读取其他步骤的人选。
	if !t.pool.fresh {
		return t.candidateSlice(q, nil)
	}
	return t.candidateSlice(q, t.reassignmentRows())
}

// reassignmentRows 与 openPool 一样只用当前步骤的来源，同一自然人不按账号或授权重复计数。
func (t *approvalTicket) reassignmentRows() []*api.ReassignmentCandidate {
	var rows []*api.ReassignmentCandidate
	seen := map[string]*api.ReassignmentCandidate{}
	// 重派来源已按实际成员号、授权键稳定排序，未通过原件资格者不能审批入职。
	for _, s := range t.pool.routes[t.Value.Step-1] {
		if !t.approvalSourceReady(&s) {
			continue
		}
		// 同一员工多条授权只展示一次。
		a := s.Candidate.Assignee
		row := seen[a.PersonKey]
		if row == nil {
			row = &api.ReassignmentCandidate{Name: t.team.Members[a.MemberID].Name, CanApprove: true}
			rows = append(rows, row)
			seen[a.PersonKey] = row
		}
		// 仅取本单授权来源覆盖的门店，不展开其他业务或门店。
		if scope := t.assignmentScope(s); scope != "" && !slices.Contains(row.Scopes, scope) {
			row.Scopes = append(row.Scopes, scope)
		}
	}
	return rows
}

// assignmentScope 原件号和委托明细只在服务端定位当前实际人的授权范围。
func (t *approvalTicket) assignmentScope(s poolAssignment) string {
	m := t.team.Members[s.Candidate.Assignee.MemberID]
	// 当前步骤的实际范围由审批池按原店或接收店确定。
	for _, r := range m.Rows {
		if r.ObjectID != t.pool.current.ScopeKey {
			continue
		}
		if s.Pair == nil && poolSourceKey(r) == s.Key || s.Pair != nil && grantReference(r) == s.Pair[0] {
			return r.ObjectName
		}
	}
	return ""
}

// candidateSlice 授权去重后再计数，快照绑定本次处置人、原单版本和完整可见集。
func (t *approvalTicket) candidateSlice(q *api.PersonnelReassignmentQuery, rows []*api.ReassignmentCandidate) (*api.PersonnelReassignmentReply, error) {
	size := q.PageSize
	if size == 0 {
		size = 20
	}
	page := max(q.Page, 1)
	snapshot := orgDigest(t.Actor.UserID, t.Actor.BookID, t.Guard, q.CaseId, q.RevisionNo, q.ExpectedVersion, q.Generation, q.Action, size, rows)
	// 资格变化后拒绝把两份名单拼成一份。
	if (page > 1 || q.Snapshot != "") && q.Snapshot != snapshot {
		return nil, ErrConflict
	}
	total := int64(len(rows))
	start := min(int64(page-1)*int64(size), total)
	return &api.PersonnelReassignmentReply{Items: rows[start:min(start+int64(size), total)], Total: fmt.Sprint(total), Page: page, PageSize: size, Snapshot: snapshot}, nil
}
