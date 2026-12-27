// 组织结构变动核实原店及接收店的未办结单据，未建档和无执行指令也不能漏掉。
package directory

import (
	"context"
	"strings"

	"go-wind-admin/app/admin/service/internal/data/ent"
	c "go-wind-admin/app/admin/service/internal/data/ent/hcmcase"
	e "go-wind-admin/app/admin/service/internal/data/ent/hcmexecution"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	r "go-wind-admin/app/admin/service/internal/data/ent/hcmrevision"
)

// docketRevisionMatches 组织依赖与审批都必须追到同一企业、账套、原单的当前修订。
func docketRevisionMatches(d *ent.HcmPerDocket, c *ent.HcmCase, r *ent.HcmRevision) bool {
	if c == nil || c.BusinessCode != "PER" || c.TenantID != d.TenantID || c.BookID != d.BookID || c.ID != d.CaseID {
		return false
	}
	// 同一原单的历史修订不能代表当前在办。
	return r != nil && r.TenantID == d.TenantID && r.BookID == d.BookID && r.ID == d.RevisionID && r.CaseID == c.ID && r.RevisionNo == c.CurrentNo
}

// docketFinished 旧版、未知状态和缺失引用均拦截。
func docketFinished(d *ent.HcmPerDocket, c *ent.HcmCase, r *ent.HcmRevision, e *ent.HcmExecution) bool {
	if !docketRevisionMatches(d, c, r) {
		return false
	}
	// 退回、撤回还需核对后继稿件，不能借前版状态放行。
	if e == nil {
		return r.ApprovalState == "VOID"
	}
	if r.ApprovalState != "APPROVED" || e.TenantID != d.TenantID || e.BookID != d.BookID || e.RevisionID != r.ID {
		return false
	}
	return docketReceipt(e)
}

// docketReceipt 生效须有业务回执及事实引用，终止须有封止依据。
func docketReceipt(e *ent.HcmExecution) bool {
	if e.FinishedAt == nil || e.FinishedAt.IsZero() {
		return false
	}
	present := func(s *string) bool { return s != nil && strings.TrimSpace(*s) != "" }
	switch e.State {
	case "APPLIED":
		return present(e.ReceiptKey) && present(e.ResultRef)
	case "TERMINATED":
		return present(e.EvidenceRef) && e.ReceiptKey == nil && e.ResultRef == nil
	}
	return false
}

// docketRefs 保留企业锁内批量发现的原单和修订。政策核准与双侧资料变更还要核对业务载荷。
type docketRefs struct {
	personnelImpact                             // 本次受影响的组织范围
	withSides       bool                        // 资料变更需核对接收侧的真实雇主
	cases           []int64                     // 同企业原单
	revisions       []int64                     // 登记行指向的修订
	roots           map[int64]*ent.HcmCase      // 已核原单和当前版号
	versions        map[int64]*ent.HcmRevision  // 对应的原始修订
	actions         map[int64]*ent.HcmExecution // 每个修订的唯一指令
}

// docketsClear 企业保护锁下先找键，主店、接收店及所有账套都要查，不按人员、日期或处理阶段提前过滤。
func (x personnelImpact) docketsClear(ctx context.Context) bool {
	rows, err := x.tx.HcmPerDocket.Query().Where(d.TenantID(x.tenant), d.Or(d.OrgIDIn(x.units...), d.OtherOrgIDIn(x.units...))).
		Order(ent.Asc(d.FieldID)).Select(d.FieldID, d.FieldBookID, d.FieldTenantID, d.FieldCaseID, d.FieldRevisionID,
		d.FieldOrgID, d.FieldOtherOrgID, d.FieldKind, d.FieldCompanyKey, d.FieldEffectiveOn).All(ctx)
	// 查询失败时不能把空结果当作没有依赖。
	if err != nil || len(rows) == 0 {
		return err == nil
	}
	// 先收集整批原单和修订标识，不在查键时零散取锁。
	refs := docketRefs{personnelImpact: x, roots: map[int64]*ent.HcmCase{}, versions: map[int64]*ent.HcmRevision{}, actions: map[int64]*ent.HcmExecution{}}
	for _, row := range rows {
		refs.cases = append(refs.cases, row.CaseID)
		refs.revisions = append(refs.revisions, row.RevisionID)
	}
	// 固定先原单与修订再执行，缺任一批次时停止办理。
	if refs.lockCases(ctx) != nil || refs.lockActions(ctx) != nil {
		return false
	}
	// 仅公司政策允许排除已证明无交集的当前办理，结构调整仍逐单核实办结依据。
	for _, row := range rows {
		if !refs.clearForChange(row) {
			return false
		}
	}
	return true
}

// lockCases 原单、修订按主键升序分别锁定，避免逐单查询。
func (x docketRefs) lockCases(ctx context.Context) error {
	roots, err := x.tx.HcmCase.Query().Where(c.TenantID(x.tenant), c.IDIn(x.cases...), c.BusinessCode("PER")).
		Order(ent.Asc(c.FieldID)).ForShare().Select(c.FieldID, c.FieldTenantID, c.FieldBookID, c.FieldCurrentNo, c.FieldBusinessCode, c.FieldCompanyKey).All(ctx)
	if err != nil {
		return err
	}
	// 按原单主键保留当前修订指针，后续与办理登记逐项比对。
	for _, root := range roots {
		x.roots[root.ID] = root
	}
	return x.lockRevisions(ctx)
}

// lockRevisions 持有原单锁后一次性锁定所有被引用的修订。结构检查无须加载原文。
func (x docketRefs) lockRevisions(ctx context.Context) error {
	fields := []string{r.FieldID, r.FieldTenantID, r.FieldBookID, r.FieldCaseID, r.FieldRevisionNo, r.FieldApprovalState}
	if x.policy != nil || x.withSides {
		fields = append(fields, r.FieldFormKey, r.FieldPayload, r.FieldBusinessDate)
	}
	rows, err := x.tx.HcmRevision.Query().Where(r.TenantID(x.tenant), r.IDIn(x.revisions...)).Order(ent.Asc(r.FieldID)).ForShare().
		Select(fields...).All(ctx)
	if err != nil {
		return err
	}
	// 不能仅用同一原单的其他修订替代被引用版本。
	for _, row := range rows {
		x.versions[row.ID] = row
	}
	return nil
}

// lockActions 不用后返回的执行结果覆盖同一修订的不一致凭据。
func (x docketRefs) lockActions(ctx context.Context) error {
	rows, err := x.tx.HcmExecution.Query().Where(e.TenantID(x.tenant), e.RevisionIDIn(x.revisions...)).Order(ent.Asc(e.FieldID)).ForShare().
		Select(e.FieldID, e.FieldTenantID, e.FieldBookID, e.FieldRevisionID, e.FieldState, e.FieldFinishedAt, e.FieldReceiptKey, e.FieldResultRef, e.FieldEvidenceRef).All(ctx)
	if err != nil {
		return err
	}
	for _, row := range rows {
		if x.actions[row.RevisionID] != nil {
			return ErrConflict
		}
		x.actions[row.RevisionID] = row
	}
	return nil
}
