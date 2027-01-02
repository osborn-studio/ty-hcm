// 接手名单按本次处置身份核实全部经办人，不暴露冲突人或冲突店。
package directory

import (
	"cmp"
	"fmt"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/scopeproof"
	"google.golang.org/protobuf/proto"
	"slices"
)

// takeoverPage 核对当前原单和代次，禁止借换审批人权限查询接手资料。
func (t *approvalTicket) takeoverPage(q *api.PersonnelReassignmentQuery) (*api.PersonnelReassignmentReply, error) {
	if !t.transferable() || !t.permit(t.me, "takeover", "takeover", t.Value.State) {
		return nil, ErrForbidden
	}
	d := t.owners.docket
	if !t.matchesDocket(d) || d.RootCaseID != d.CaseID || fmt.Sprint(t.Value.Number) != q.RevisionNo || fmt.Sprint(t.Value.Version) != q.ExpectedVersion || q.Generation != t.Value.Generation {
		return nil, ErrConflict
	}
	// 历次经办与本人都不能用处置入口读取名单。
	if t.owners.excluded(t.me.Person, t.aliases) || t.partyRoot(d.SubjectKey) == t.partyRoot(t.me.Person) {
		return nil, ErrForbidden
	}
	return t.takeoverChoices(q)
}

// transferable 可接手的单据和接手命令一致，入职、异动、离职都能先看名单再接手。
func (t *approvalTicket) transferable() bool {
	if t.owners == nil || t.owners.docket == nil {
		return false
	}
	return t.row.FormKey == "entry" || slices.Contains([]string{"MOVE", "EXIT"}, t.owners.docket.Kind)
}

// takeoverChoices 正式办理前按同一批历史重建候选资格。
func (t *approvalTicket) takeoverChoices(q *api.PersonnelReassignmentQuery) (*api.PersonnelReassignmentReply, error) {
	d := t.owners.docket
	op := &perstore.Takeover{Officer: workActor(t.me), Docket: d, Revision: t.row, Aliases: t.aliases, At: t.Now}
	if err := t.transferHistory(op); err != nil {
		return nil, err
	}
	if t.row.FormKey == "entry" {
		if _, err := t.scopedNames(op); err != nil {
			return nil, err
		}
	} else if err := t.readNameCandidates(op); err != nil {
		return nil, err
	}
	// 跨店查重必须先补齐原范围，再判断接手资格。
	if err := t.prepareTakeover(op); err != nil {
		return nil, err
	}
	if op.Cause == "" {
		return t.candidateSlice(q, nil)
	}
	return t.takeoverRows(q, op)
}

// takeoverRows 资料矩阵、实际门店及查重范围整批装载一次。
func (t *approvalTicket) takeoverRows(q *api.PersonnelReassignmentQuery, op *perstore.Takeover) (*api.PersonnelReassignmentReply, error) {
	d := op.Docket
	companies, err := t.docketCompanies(d)
	if err != nil {
		return nil, err
	}
	versions, err := perstore.LoadFieldVersions(t.ctx, t.Tx.Client(), d.TenantID, companies)
	if err != nil {
		return nil, err
	}
	fields, err := handoverVersions(d, versions, companies)
	if err != nil {
		return t.candidateSlice(q, nil)
	}
	// 仅展示接手后的办理门店，隐藏同名候选的范围。
	names, err := data.LoadPersonnelNames(t.ctx, t.Tx.Client(), data.NameBatch{Tenant: t.Actor.TenantID, Book: d.BookID, Day: t.Now, Rows: []data.NameKeys{{Store: t.body.Store}}})
	if err != nil {
		return nil, err
	}
	out := t.eligibleHandlers(*op, fields[0], names[0].Store)
	return t.candidateSlice(q, out)
}

// eligibleHandlers 只在内存按成员号稳定排序并过滤实际合格者。
func (t *approvalTicket) eligibleHandlers(op perstore.Takeover, f perstore.FieldVersion, store string) []*api.ReassignmentCandidate {
	var rows []*api.ReassignmentCandidate
	for _, m := range t.team.Members {
		if !t.transferCandidate(op, m, f) {
			continue
		}
		rows = append(rows, &api.ReassignmentCandidate{MemberId: proto.Uint32(m.MembershipID), Name: m.Name, Store: proto.String(t.body.Store), StoreName: proto.String(store)})
	}
	slices.SortFunc(rows, func(a, b *api.ReassignmentCandidate) int { return cmp.Compare(a.GetMemberId(), b.GetMemberId()) })
	return rows
}

// transferCandidate 共用实际指派的授权、别名回避、阶段和到岗限制。
func (t *approvalTicket) transferCandidate(op perstore.Takeover, m *scopeproof.Colleague, f perstore.FieldVersion) bool {
	if !t.permit(m, "entry", "submit", "DRAFT") || !t.coversCandidates(m, op.Stores) {
		return false
	}
	if op.Docket.FillMode == "PROXY" && op.Docket.Stage != "ARRIVAL" && !t.proxyHandover(op.Docket, m, f) {
		return false
	}
	op.Next = workActor(m)
	return op.Prepare() == nil
}
