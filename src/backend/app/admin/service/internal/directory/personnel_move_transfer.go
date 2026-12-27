// 调动原件沿用第 5 批整单在办、号段和名额。这里仅重验两侧准入和批准有效性。
package directory

import (
	"errors"

	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
)

// registeredTransfer 旧审批仍按原受理路径核查，不为其补齐不存在的双侧登记。
func (t *approvalTicket) registeredTransfer() bool {
	p := t.body.Term
	return t.owners != nil && p != nil && p.Axis == "TRANSFER" && p.Target != nil
}

// transferAuthority 只冻结调出工作提供的授权，调入工作不能继承这些资格。
func (v *termChange) transferAuthority() error {
	p := v.proof
	if p.Company == p.Target.Company {
		return nil
	}
	if !per.IsKnownRelation(p.Target.Relation) {
		return roles.ErrConflict
	}
	if err := v.loadSources(); err != nil {
		return err
	}
	// 独立授权依据发生变化也要重新审批。
	if v.access != nil {
		v.digest = orgDigest(v.digest, v.access.links, v.access.revoke)
	}
	return nil
}

// reviewRegisteredTransfer 现时经办授权和两侧资料缺一不可。接收时不向接收人展示原店内容。
func (v *termChange) reviewRegisteredTransfer() error {
	if err := v.transferSalary(); err != nil {
		return err
	}
	if err := v.transferAuthority(); err != nil {
		return err
	}
	if !v.registeredTransfer() {
		return nil
	}
	d := v.owners.docket
	if d.Kind == "MOVE" {
		return v.reviewMoveTarget()
	}
	return v.reviewTransferOwner()
}

// reviewTransferOwner 旧登记即使没有工作行号也须检查现时经办。
func (v *termChange) reviewTransferOwner() error {
	d := v.owners.docket
	if !v.matchesDocket(d) || d.PersonID != nil && *d.PersonID != v.job.PersonID || d.EmploymentID != nil && *d.EmploymentID != v.job.ID {
		return roles.ErrConflict
	}
	// 工作经办须按原人和原绑定同时覆盖转出与接收。
	if !v.ownerAllowed() || workActor(v.team.Members[v.Value.Owner.MemberID]) != v.Value.Owner {
		return roles.ErrForbidden
	}
	if v.row.ApprovalState != "APPROVED" {
		return v.movePeriod()
	}
	return v.transferVersions()
}

// transferVersions 已批准后的版本改变进入原单受阻流程。
func (v *termChange) transferVersions() error {
	err := v.moveVersions()
	if errors.Is(err, ErrConflict) {
		return roles.ErrConflict
	}
	return err
}

// moveBookZone 从各自的核算映射取得时区，无主账时不借用当前登录时区。
func moveBookZone(links []per.BookLink, book int64) string {
	for _, link := range links {
		if link.Mapping.BookID == book && link.Mapping.Purpose == "PRIMARY" {
			return link.Zone
		}
	}
	return ""
}

// transferDue 两侧已经分别核实主账，只允许同账套在同一截止日同时切换。
func (t *entryExecution) transferDue() bool {
	v := t.term
	if v == nil || v.transfer == nil || v.transfer.next == nil {
		return false
	}
	next := v.transfer.next
	c := TransferClock{At: t.Now, Source: v.sourceZone, Target: next.bookZone}
	return v.q.Book == next.rows.Book && c.due(v.proof.Day)
}

// due 迟确认保留原批准日，任何一方尚未到日均不允许发起实际派发。
func (c TransferClock) due(day string) bool {
	earlier := c.earlierDay()
	_, err := per.BusinessPeriod(day, earlier)
	return earlier != "" && err == nil
}
