// 离职、改期、取消、更正与替代沿用原截止和同一份交接来源。
package directory

import (
	"encoding/json"
	"errors"
	"fmt"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	cmd "go-wind-admin/app/admin/service/internal/data/ent/hcmcommand"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	"go-wind-admin/app/admin/service/internal/per"
	"time"
)

// exitDetails 观察日始终以原安排为准，审批过程不改有效末日。
func (c *comparison) exitDetails() error {
	c.detail.Kind, c.day = c.doc.Kind, c.body.Term.Last
	if l := c.body.ExitLink; l != nil {
		c.day = l.Source.LastDay
		if err := c.exitChecks(l); err != nil {
			return err
		}
	}
	if err := c.readWork(); err != nil {
		return err
	}
	// 原因与交接分别裁剪，撤销后也保留已办事项。
	if err := c.exitContent(); err != nil {
		return err
	}
	if err := c.exitPosts(); err != nil {
		return err
	}
	return c.finishPosts()
}

// exitChecks 重新核对原工作与现行截止，恢复资格和经办核查复用批准前检查。
func (c *comparison) exitChecks(l *exitLink) error {
	c.detail.OriginalCaseId = compareText(fmt.Sprint(l.Original))
	err := c.reviewExitLink("APPROVE")
	if errors.Is(err, ErrExitRecheck) {
		c.detail.Checks = map[string]string{"recheck": "须经办补核"}
		return nil
	}
	if err != nil {
		return err
	}
	// 仅给出采用结论，现卡版本号和范围摘要不出服务。
	c.showRecovery(c.exitReview)
	return nil
}

// showRecovery 不展示卡引用和任何原件内容。
func (c *comparison) showRecovery(v *exitReview) {
	if v.recovery != nil && v.recovery.Card != 0 && c.allows("verified") && c.allows("verification") {
		c.detail.CardCheck = compareText("已核验")
	}
	if v.restore != nil && c.allows("status") {
		c.detail.Restore = &v.restore.Active
	}
}

// exitContent 关联变更有自己独立的申请理由，原单仍保留离职原因。
func (c *comparison) exitContent() error {
	if err := c.exitReason(); err != nil {
		return err
	}
	if !c.allows("handover") && !c.allows("exitExplanation") {
		return nil
	}
	// 自填交接和说明只从原单受控用途解封。
	form, err := c.exitForm()
	if err != nil {
		return err
	}
	if c.allows("exitExplanation") {
		c.detail.Explanation = compareText(form.Explanation)
	}
	if c.allows("handover") {
		return c.handoverRows(form.Handovers)
	}
	return nil
}

// linkReason 仅从原单动作与当前关联受理定位密封原因。
func (c *comparison) linkReason(l *exitLink) error {
	var err error
	c.submission, err = c.Tx.HcmCommand.Query().Where(cmd.TenantID(c.row.TenantID), cmd.BookID(c.row.BookID), cmd.ActionCode("PER_"+l.Action), cmd.ObjectKey(caseRef(l.Original)), cmd.ResultRef(fmt.Sprint(c.row.CaseID))).OnlyID(c.ctx)
	if err != nil || !c.allows("exitReason") {
		return err
	}

	var form struct {
		Ref int64 `json:"reasonRef"` // 申请理由引用
	}
	if json.Unmarshal(c.doc.Form, &form) != nil || form.Ref <= 0 {
		return ErrConflict
	}
	// 每次解封重新核实申请冻结摘要。
	note, err := c.readNote(form.Ref, c.submission)
	if err != nil {
		return err
	}
	if orgDigest(note) != l.Reason {
		return ErrConflict
	}
	c.detail.Reason = &note
	return nil
}

// exitForm 只沿原工作与同根登记追溯，替代或恢复不增设用途。
func (c *comparison) exitForm() (*api.PersonnelExitIssue, error) {
	out := &api.PersonnelExitIssue{}
	if c.body.IssuedExit == "" {
		return out, nil
	}
	from := c.doc
	if from.RootCaseID != from.CaseID {
		row, err := c.Tx.HcmPerDocket.Query().Where(d.TenantID(from.TenantID), d.BookID(from.BookID), d.CaseID(from.RootCaseID), d.EmploymentID(c.job.ID), d.Kind("EXIT")).Only(c.ctx)
		if err != nil {
			return nil, err
		}
		from = row
	}
	// 只解析服务端密封的说明与交接字段。
	note, err := c.compareReason(from)
	if err != nil {
		return nil, err
	}
	if json.Unmarshal([]byte(note), out) != nil {
		return nil, ErrConflict
	}
	return out, nil
}

// handoverRows 按事项原始顺序展示，未核清的系统项目保留原状态。
func (c *comparison) handoverRows(items []*api.ExitHandover) error {
	v := exitReview{entryExecution: &entryExecution{approvalTicket: c.approvalTicket}, job: c.job}
	uses, err := v.exitUses()
	if err != nil {
		return err
	}
	return c.projectHandovers(items, uses)
}

// projectHandovers 按稳定序号匹配自填交接，其他项沿用系统状态。
func (c *comparison) projectHandovers(items []*api.ExitHandover, uses []exitItemUse) error {
	for i, item := range c.body.Term.Items {
		row := &api.PersonnelCompareHandover{Kind: item.Kind, State: item.State, Owner: c.memberLabel(uses[i].Owner)}
		if item.Kind == "CUSTOM" {
			if len(items) == 0 {
				return ErrConflict
			}
			row.Title, row.Note = &items[0].Title, &items[0].Note
			items = items[1:]
		}
		// 单项已经承接的按最新有效交接记录显示。
		if len(uses[i].Existing) == 1 {
			r := uses[i].Existing[0]
			row.State, row.Owner = r.State, c.memberLabel(r.Owner)
		}
		c.detail.Handovers = append(c.detail.Handovers, row)
	}
	return nil
}

// memberLabel 缺名不回显成员编号。
func (c *comparison) memberLabel(id int64) string {
	if m := c.team.Members[uint32(id)]; m != nil && int64(m.MembershipID) == id && m.Name != "" {
		return m.Name
	}
	return data.MissingName
}

// exitPosts 已确认后的更正只补原主岗，待确认的改动才重算兼岗和支援。
func (c *comparison) exitPosts() error {
	last := c.exitDeadline()
	if c.doc.Kind == "RESTORE_EXIT" {
		return c.restorePost(last)
	}
	for _, s := range c.segments {
		if s != c.primary && !c.exitAffected(s, last) {
			continue
		}
		if err := c.exitPost(s, last); err != nil {
			return err
		}
	}
	return nil
}

// exitAffected 改期提前可能缩短在原截止前已自然结束的兼岗或支援。
func (c *comparison) exitAffected(s *ent.HcmPerSegment, last string) bool {
	span := rosterSpan(s.ValidFrom, s.ValidUntil)
	return s.Kind != "PRIMARY" && (atDay(c.day, span) || last != "" && atDay(last, span))
}

// exitPost 按自然止日与申请日的交集显示，取消时回到自然止日。
func (c *comparison) exitPost(s *ent.HcmPerSegment, last string) error {
	post := c.oldPost(s)
	old := lastDayOf(post.need.Period.Until)
	// 关联单以原有效安排为准。
	if c.body.ExitLink != nil && (old == "" || c.day < old) {
		old = c.day
	}
	next := lastDayOf(post.need.Period.Until)
	if last != "" {
		span, err := (per.ExitSchedule{Tenant: c.Actor.TenantID, Employment: c.job.EmploymentNo, State: "PENDING", LastDay: last, Zone: c.team.Book.TimeZone}).EffectivePeriod(formalAssignment(s, c.job, c.doc.SubjectKey))
		if err != nil {
			return err
		}
		next = lastDayOf(span.Until)
		if span.Until != post.need.Period.Until {
			post.change = "RELEASE"
		}
	}
	// 支援及免占岗位没有独立名额可退。
	if s.SeatExempt || s.Kind == "SECONDMENT" {
		post.change = "NONE"
	}
	return c.appendPost(post, old, next)
}

// restorePost 直接读取正式更正算法算出的右侧补回期间。
func (c *comparison) restorePost(last string) error {
	post := c.oldPost(c.primary)
	post.need.Period.From = nextDay(c.day)
	post.need.Period.Until = ""
	if x := c.exitReview.restore; x != nil {
		if x.Until != nil {
			post.need.Period.Until = x.Until.Format(time.DateOnly)
		}
		post.change = "ADD"
		if c.primary.SeatExempt {
			post.change = "NONE"
		} else {
			post.need = x.Seats.Job.Need
		}
	} else {
		// 经办重核之前不宣称已能补占。
		post.change = "RECHECK"
	}
	return c.appendPost(post, c.day, last)
}

// exitReason 只在允许读取原因时回溯原说明。
func (c *comparison) exitReason() error {
	if !c.allows("exitReason") {
		if c.body.ExitLink != nil && c.allows("opinion") {
			return c.linkReason(c.body.ExitLink)
		}
		return nil
	}
	c.detail.Reason = compareText(c.body.Term.Value)
	if l := c.body.ExitLink; l != nil {
		c.detail.Before["reason"] = c.body.Term.Value
		return c.linkReason(l)
	}
	return nil
}

// exitDeadline 区分原日、拟定日和取消。
func (c *comparison) exitDeadline() string {
	last := c.day
	if l := c.body.ExitLink; l != nil {
		last = l.Last
		if c.allows("date") {
			c.detail.Before["lastDay"] = c.day
		}
	}
	if last != "" && c.allows("date") {
		c.detail.After["lastDay"] = last
	}
	// 替代沿用原批准的截止与失权核实事实。
	if r := c.body.Replacement; r != nil {
		c.detail.OriginalCaseId = compareText(fmt.Sprint(r.Case))
		c.detail.Checks = map[string]string{"replacement": "已核实"}
	}
	return last
}
