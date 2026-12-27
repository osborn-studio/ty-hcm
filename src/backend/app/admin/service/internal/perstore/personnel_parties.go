// 原单与关联改期共用同一条回避链，角色来自绑定历史和实际办理记录。
package perstore

import (
	"context"

	"go-wind-admin/app/admin/service/internal/data/ent"
	g "go-wind-admin/app/admin/service/internal/data/ent/hcmdelegation"
	e "go-wind-admin/app/admin/service/internal/data/ent/hcmexecution"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	i "go-wind-admin/app/admin/service/internal/data/ent/hcmperinvolvement"
	b "go-wind-admin/app/admin/service/internal/data/ent/hcmpersonbinding"
	r "go-wind-admin/app/admin/service/internal/data/ent/hcmrevision"
	k "go-wind-admin/app/admin/service/internal/data/ent/hcmtask"
	"go-wind-admin/app/admin/service/internal/flow"
)

// Parties 保留历任经办、实际审批和被代理方，回避时再映射自然人别名。
type Parties struct {
	Handlers   []string            // 申请人、经办及改动提出人。
	Approvers  []string            // 包括受托人与委托人。
	Inspectors []string            // 亲验者只用于要求回避的处置。
	Unresolved bool                // 关联单有在审、未明或已批待执行事项。
	Revisions  []*ent.HcmRevision  // 同一业务根的全部修订。
	Tasks      []*ent.HcmTask      // 包括旧代和已处理的任务。
	Executions []*ent.HcmExecution // 原批准和改期分别记账。
}

// LoadParties 调用方持原单锁，按同一账套读取该根下的全部业务对象。
func LoadParties(ctx context.Context, tx *ent.Tx, row *ent.HcmPerDocket) (Parties, error) {
	var p Parties
	var cases []int64
	err := tx.HcmPerDocket.Query().Where(d.TenantID(row.TenantID), d.BookID(row.BookID), d.RootCaseID(row.RootCaseID)).Order(ent.Asc(d.FieldID)).Select(d.FieldCaseID).Scan(ctx, &cases)
	if err != nil {
		return p, err
	}
	p.Revisions, err = tx.HcmRevision.Query().Where(r.TenantID(row.TenantID), r.BookID(row.BookID), r.CaseIDIn(cases...)).Order(ent.Asc(r.FieldID)).All(ctx)
	if err != nil {
		return p, err
	}
	// 每种来源只批量查一次。
	if err = p.readDecisions(ctx, tx, row); err != nil {
		return p, err
	}
	return p, p.readRoles(ctx, tx, row)
}

// readRoles 先还原历次实际参与人，再核对冻结的审批绑定。
func (p *Parties) readRoles(ctx context.Context, tx *ent.Tx, row *ent.HcmPerDocket) error {
	rows, err := tx.HcmPerInvolvement.Query().Where(i.TenantID(row.TenantID), i.BookID(row.BookID), i.RootCaseID(row.RootCaseID)).Order(ent.Asc(i.FieldID)).All(ctx)
	if err != nil {
		return err
	}
	for _, role := range rows {
		p.addRole(role)
	}
	return p.readBindings(ctx, tx, row)
}

// readDecisions 关联审批和执行未结束时只能等待原流程。
func (p *Parties) readDecisions(ctx context.Context, tx *ent.Tx, row *ent.HcmPerDocket) error {
	var ids []int64
	for _, v := range p.Revisions {
		ids = append(ids, v.ID)
		if v.ApprovalState == "PENDING" || v.ApprovalState == "BLOCKED" {
			p.Unresolved = true
		}
	}
	var err error
	p.Tasks, err = tx.HcmTask.Query().Where(k.TenantID(row.TenantID), k.RevisionIDIn(ids...)).Order(ent.Asc(k.FieldID)).All(ctx)
	if err != nil {
		return err
	}
	p.Executions, err = tx.HcmExecution.Query().Where(e.TenantID(row.TenantID), e.RevisionIDIn(ids...)).Order(ent.Asc(e.FieldID)).All(ctx)
	for _, v := range p.Executions {
		// 已落实的关联改期不阻止核实原单。
		if v.RevisionID != row.RevisionID && v.State != "APPLIED" && v.State != "TERMINATED" {
			p.Unresolved = true
		}
	}
	return err
}

// addRole 原参与者可能与记录人不同，委托双方必须同时回避。
func (p *Parties) addRole(row *ent.HcmPerInvolvement) {
	keys := []string{row.RolePersonKey}
	if row.RolePrincipalKey != nil {
		keys = append(keys, *row.RolePrincipalKey)
	}
	switch row.RoleCode {
	case "APPROVE", "APPROVER", "APPROVED":
		p.Approvers = append(p.Approvers, keys...)
	case "INSPECT", "INSPECTOR":
		p.Inspectors = append(p.Inspectors, keys...)
	case "REVIEW", "CHECK_NAME", "RECEIVE", "RETURN", "EXCEPTION_RETURN", "WITHDRAW", "SUSPEND", "REASSIGN":
		return
	default:
		p.Handlers = append(p.Handlers, keys...)
	}
}

// readBindings 历史绑定即使已经终止仍参与回避，缺失记录不得猜测。
func (p *Parties) readBindings(ctx context.Context, tx *ent.Tx, row *ent.HcmPerDocket) error {
	owners := []int64{row.OwnerBindingID}
	for _, v := range p.Revisions {
		owners = append(owners, v.OwnerBindingID)
		if v.SubmitterBindingID != nil {
			owners = append(owners, *v.SubmitterBindingID)
		}
	}
	approved, err := p.approvedBindings(ctx, tx, row.TenantID)
	if err != nil {
		return err
	}
	return p.addBindings(ctx, tx, owners, approved)
}

// addBindings 缺任一绑定即停止处理。
func (p *Parties) addBindings(ctx context.Context, tx *ent.Tx, owners, approved []int64) error {
	rows, err := tx.HcmPersonBinding.Query().Where(b.IDIn(append(owners, approved...)...)).All(ctx)
	if err != nil {
		return err
	}
	people := map[int64]string{}
	for _, v := range rows {
		people[v.ID] = v.PersonKey
	}
	// 按原角色还原经办和批准人，未能还原的身份不能放行。
	for _, id := range owners {
		p.Handlers = append(p.Handlers, people[id])
	}
	for _, id := range approved {
		p.Approvers = append(p.Approvers, people[id])
	}
	if !keys(p.Handlers...) || !keys(p.Approvers...) {
		return flow.ErrConflict
	}
	return nil
}

// approvedBindings 回查原委托，不从当前有效的委托关系推断历史。
func (p *Parties) approvedBindings(ctx context.Context, tx *ent.Tx, tenant int64) ([]int64, error) {
	var ids, refs []int64
	for _, t := range p.Tasks {
		if t.State != "APPROVED" || t.NodeCode == "receive" {
			continue
		}
		// 已批准的任务必须有真实签署人和办理时刻。
		if t.AssigneeBindingID == nil || t.HandledBy == nil || t.HandledAt == nil {
			return nil, flow.ErrConflict
		}
		ids = append(ids, *t.AssigneeBindingID)
		if t.DelegationID != nil {
			refs = append(refs, *t.DelegationID)
		}
	}
	// 委托过的批准还需计入被代理人。
	delegates, err := historicalDelegates(ctx, tx, tenant, refs)
	return append(ids, delegates...), err
}

// historicalDelegates 按原委托主键一次取齐双方绑定。
func historicalDelegates(ctx context.Context, tx *ent.Tx, tenant int64, refs []int64) ([]int64, error) {
	var ids []int64
	rows, err := tx.HcmDelegation.Query().Where(g.TenantID(tenant), g.IDIn(refs...)).All(ctx)
	if err != nil {
		return nil, err
	}
	// 逐份记录委托双方，防止委托人本人参与独立处置。
	found := map[int64]bool{}
	for _, v := range rows {
		found[v.ID] = true
		ids = append(ids, v.PrincipalBindingID, v.DelegateBindingID)
	}
	// 少一份历史委托即无法确认回避关系。
	for _, id := range refs {
		if !found[id] {
			return nil, flow.ErrConflict
		}
	}
	return ids, nil
}

// onlyReplacement 仅替代终审可忽略当前在审关联单，其他未明或已批未办必须保留。
func (p Parties) onlyReplacement(original, pending int64) bool {
	if pending <= 0 || pending == original {
		return false
	}
	found := false
	for _, v := range p.Revisions {
		if v.ApprovalState == "PENDING" && v.ID == pending && v.FormKey == "exit" {
			found = true
			continue
		}
		if v.ApprovalState == "PENDING" || v.ApprovalState == "BLOCKED" {
			return false
		}
	}
	// 本次关联单在审批通过前不应已有执行。
	for _, v := range p.Executions {
		if v.RevisionID == pending || v.RevisionID != original && v.State != "APPLIED" && v.State != "TERMINATED" {
			return false
		}
	}
	return found
}
