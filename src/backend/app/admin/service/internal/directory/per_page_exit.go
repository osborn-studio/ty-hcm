// 离职关联单复用审批候选及执行的批量装载，不按原单逐一读取。
package directory

import (
	"fmt"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"slices"
	"strings"
	"time"
)

// pageKinds 原安排与改动在同一读快照内装配。
func pageKinds(kind string) []string {
	if kind != "EXIT" {
		return []string{kind}
	}
	return []string{"EXIT", "RESCHEDULE_EXIT", "CANCEL_EXIT", "RESTORE_EXIT", "EXIT_REPLACE"}
}

// attachExitLinks 以同一账套同一工作为限，已换代的原单仍允许查看沿革。
func attachExitLinks(rows []*pageTicket, all []*approvalTicket) {
	if len(rows) == 0 || rows[0].doc.Kind != "EXIT" {
		return
	}
	byRoot := map[int64][]*approvalTicket{}
	for _, t := range all {
		if t.owners == nil || t.owners.docket == nil {
			continue
		}
		d := t.owners.docket
		byRoot[d.RootCaseID] = append(byRoot[d.RootCaseID], t)
	}
	// 同一根下改动与原单各自核准，不能因能看本单而扩大到另一门店。
	for _, p := range rows {
		for _, t := range byRoot[p.doc.RootCaseID] {
			d := t.owners.docket
			if p.doc.ID != d.ID && p.doc.CompanyKey == d.CompanyKey && p.doc.OrgID == d.OrgID && valueOf(p.doc.EmploymentID) == valueOf(d.EmploymentID) {
				p.exitLinks = append(p.exitLinks, t)
			}
		}
	}
}

// exitFilterScopes 先按实际可见公司和门店去重，分页不会丢失筛选项。
func exitFilterScopes(rows []*pageTicket) []*api.ExitScope {
	var options []*api.ExitScope
	seen := map[[2]string]bool{}
	for _, p := range rows {
		if v := p.exitScope; v != nil {
			key := [2]string{v.Company, v.Store}
			if !seen[key] {
				seen[key] = true
				options = append(options, v)
			}
		}
	}
	return options
}

// exitProgress 保留原日和本次改动两套定位，只有当前改动阻止确认。
func (p *pageTicket) exitProgress() {
	r, t := p.row, p.t
	day, err := t.businessToday()
	if err != nil {
		return
	}
	r.BusinessDay = &day
	if t.execution != nil && t.execution.State == "BLOCKED" {
		r.BlockedReason = textPtr(valueOf(t.execution.IssueCode))
	}
	// 交接采用原登记和同一资料矩阵，未确认时不虚构跟进件。
	p.linkedProgress()
	if p.closedExit() {
		r.Actions = []string{"VIEW"}
		r.Situation = p.closedExitNotice()
	}
	if p.followupEntry() {
		r.Actions = append(r.Actions, "FOLLOWUP")
	}
	if p.replaceExit && !p.linked && !p.facts.Unknown {
		r.Actions = append(r.Actions, "EXIT_REPLACE")
	}
}

// linkedProgress 关联审批不覆盖当前有效日。
func (p *pageTicket) linkedProgress() {
	r := p.row
	for _, a := range p.exitLinks {
		l := a.exitRelated()
		r.Linked = append(r.Linked, l)
		if l.Active && l.Kind != "EXIT" {
			p.linked = true
			r.Situation = "关联申请办理中，暂不能确认离职"
			// 列表不能代替终审核查材料版本。跨日或材料变化时，提示实际经办重新核对。
			if slices.Contains(l.Actions, "RECHECK_EXIT") {
				r.Situation = "关联申请办理中，跨日或资料变化请补核，暂不能确认离职"
			}
		}
	}
	slices.SortFunc(r.Linked, func(a, b *api.ExitRelated) int { return strings.Compare(a.CaseId, b.CaseId) })
}

// exitRelated 使用原审批动作的实时判断，不向其他经办人提供撤回。
func (t *approvalTicket) exitRelated() *api.ExitRelated {
	i, d := t.pageWork(), t.owners.docket
	out := &api.ExitRelated{Kind: d.Kind, CaseId: fmt.Sprint(d.CaseID), RevisionId: fmt.Sprint(d.RevisionID), RevisionNo: fmt.Sprint(i.Revision),
		Version: fmt.Sprint(i.Version), Generation: fmt.Sprint(i.Generation), State: i.State, Execution: i.Execution, ExecutionVersion: fmt.Sprint(i.ExecutionVersion)}
	if t.body.ExitLink != nil {
		out.LastDay = textPtr(t.body.ExitLink.Last)
	}
	out.Active = slices.Contains([]string{"PENDING", "BLOCKED", "APPROVED"}, d.Stage)
	// 历史及已批准单不能继续发出撤回。
	if out.Active && (i.State == "PENDING" || i.State == "BLOCKED") && t.canAct("WITHDRAW") {
		out.Actions = []string{"WITHDRAW"}
	}
	// 补核仅供原申请的经办人，终审仍在锁内重查当日依据。
	if out.Active && i.State == "PENDING" && t.recheckHandler() {
		out.Actions = append(out.Actions, "RECHECK_EXIT")
	}
	return out
}

// followupEntry 批准后可按权核原清单，实际跟进件仅在离职确认后产生。
func (p *pageTicket) followupEntry() bool {
	t := p.t
	if t.pool == nil || (p.row.Tab != "已离职" && p.row.Tab != "待离职" && !p.closedExit()) {
		return false
	}
	q := followupRequest(t.workSession, t, p.doc, false)
	return permitsFollowupAction(t.workSession, t, q, t.pool.fields)
}

// usePageCut 只补历史会更新原截止日，实际恢复在职会关闭原指针。
func (p *pageTicket) usePageCut(c *ent.HcmPerExitCurrent) {
	p.cut = c
	p.row.EffectiveOn = c.LastDay.Format(time.DateOnly)
	if p.closedExit() {
		p.facts.Stage = "CANCELLED"
		return
	}
	// 更正资格的授权日期与提交入口一致。
	if p.currentExit() {
		p.t.useExitDate(c)
	}
}

// currentExit 当前确认才允许继续更正及计算清除期限。
func (p *pageTicket) currentExit() bool {
	return p.cut != nil && p.cut.State == "CONFIRMED" && p.cut.ClosedAt == nil
}

// closedExit 撤销或恢复在职后原确认保留历史，交接权限继续单独判断。
func (p *pageTicket) closedExit() bool {
	return p.cut != nil && p.cut.State == "CONFIRMED" && p.cut.ClosedAt != nil
}

// closedExitNotice 历次更正可能共享根单，只采纳关闭本修订、本代截止的生效指令。
func (p *pageTicket) closedExitNotice() string {
	for _, t := range p.exitLinks {
		l := t.body.ExitLink
		if l == nil || l.Action != "RESTORE_EXIT" || l.Original != p.doc.CaseID || l.Source.RevisionID != p.cut.RevisionID || l.Source.CutoffEpoch != p.cut.CutoffEpoch {
			continue
		}
		// 申请和退回都不改变已经生效的离职结果。
		if t.execution == nil || t.execution.State != "APPLIED" {
			continue
		}
		if l.Revoke {
			return "离职已撤销，已恢复在职"
		}
		return "离职日期已延后到" + l.Last + "，请到新的待离职单办理"
	}
	return "原离职已失效"
}
