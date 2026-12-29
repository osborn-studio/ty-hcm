// 交接页面一次核对字段版、归并关系和可见事项，再按本人动作裁剪。
package directory

import (
	"fmt"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/perstore"
	"slices"
	"strings"
)

// followupPage 同一原单的成员、权限和交接说明。
type followupPage struct {
	followupWork
	all, write bool
	candidates []*api.FollowupCandidate
	custom     map[string]*api.ExitChecklistItem
	checklist  []*api.ExitChecklistItem
}

// prepare 无整单权限的责任人仅可见本人的事项，不拆封其他交接资料。
func (p *followupPage) prepare(rows []*ent.HcmPerFollowup) error {
	d, x := p.d, p.x
	fields, err := perstore.LoadFieldVersions(x.ctx, x.Tx.Client(), d.TenantID, []string{d.CompanyKey})
	if err != nil {
		return err
	}
	f, ok := fields.Resolve(d.CompanyKey, d.OrgID)
	if !ok {
		return nil
	}
	p.write = permitsFollowupAction(x, p.t, followupRequest(x, p.t, d, true), f)
	if p.write {
		p.choices(f)
	}
	// 只在确有可见自填项时读原交接清单。
	if !p.all || d.Kind != "EXIT" || p.t.body.Term == nil {
		return nil
	}
	// 送审时已确认的事项不生成待办，仍属于已批准的原清单。
	if (d.Stage == "APPROVED" || d.Stage == "COMPLETED" || len(rows) > 0) && slices.ContainsFunc(p.t.body.Term.Items, func(v perstore.ExitItem) bool { return v.Kind == "CUSTOM" }) {
		return p.details()
	}
	return nil
}

// details 指定原工作，从同一修订核对稳定来源，姓名工资等其他内容不出现在响应。
func (p *followupPage) details() error {
	c := comparison{approvalTicket: p.t, doc: p.d}
	if p.d.EmploymentID == nil {
		return ErrConflict
	}
	job, err := p.x.Tx.HcmPerEmployment.Get(p.x.ctx, *p.d.EmploymentID)
	if err != nil || job.TenantID != p.d.TenantID || job.EmployerKey != p.d.CompanyKey {
		return ErrConflict
	}
	c.job = job
	form, err := c.exitForm()
	if err != nil {
		return err
	}
	// 原稿顺序由发起时的自定义事项维护，系统核对项不消耗序号。
	p.indexCustom(form)
	return nil
}

// indexCustom 系统来源不参与 HR 原稿的序号。
func (p *followupPage) indexCustom(form *api.PersonnelExitIssue) {
	p.custom = map[string]*api.ExitChecklistItem{}
	c := comparison{approvalTicket: p.t, doc: p.d}
	n := 0
	for _, v := range p.t.body.Term.Items {
		if v.Kind == "CUSTOM" && n < len(form.Handovers) {
			h := form.Handovers[n]
			item := &api.ExitChecklistItem{Title: h.Title, Note: h.Note, OwnerName: c.memberLabel(p.t.handoverMember(h.Owner)), Completed: h.GetCompleted()}
			p.custom[v.Item] = item
			p.checklist = append(p.checklist, item)
			n++
		}
	}
}

// choices 和改派命令共用门店许可、字段和自然人回避。
func (p *followupPage) choices(f perstore.FieldVersion) {
	for _, m := range p.x.team.Members {
		if m.Name == "" || m.BindingID <= 0 {
			continue
		}
		next := *p.x
		next.me = m
		if !permitsFollowupAction(&next, p.t, followupRequest(&next, p.t, p.d, true), f) {
			continue
		}
		if _, err := p.checkedCandidate(next); err == nil {
			p.candidates = append(p.candidates, &api.FollowupCandidate{MemberId: fmt.Sprint(m.MembershipID), Name: m.Name})
		}
	}
	slices.SortFunc(p.candidates, func(a, b *api.FollowupCandidate) int { return strings.Compare(a.MemberId, b.MemberId) })
}

// line 同版旧责任人换绑时不再展示新绑定人的姓名。
func (p *followupPage) line(row *ent.HcmPerFollowup, owner data.FollowupOwner, d *ent.HcmPerDelivery) *api.PersonnelFollowupItem {
	state := ""
	if d != nil {
		state = d.State
	}
	// 责任人换绑时仍保留原事项，不把新绑定人员当作原责任人。
	item := followupItemReply(row, state)
	if owner.Member > 0 {
		item.OwnerMemberId = fmt.Sprint(owner.Member)
		if m := p.x.team.Members[uint32(owner.Member)]; m != nil && m.BindingID == owner.Binding && m.Person == owner.Key {
			item.OwnerName = textPtr(m.Name)
		}
	}
	p.linkChecklist(row, item)
	if row.SupersededAt == nil && p.write {
		p.row, p.owner = row, owner
		p.buttons(item, d)
	}
	return item
}

// linkChecklist 原交接项只关联最新的跟进件，历史更正仍可读到对应原文。
func (p *followupPage) linkChecklist(row *ent.HcmPerFollowup, item *api.PersonnelFollowupItem) {
	// 自定义说明按原行定位，后续更正不会拿到别的事项的备注。
	if v := p.custom[row.OriginLineKey]; v != nil && row.Kind == "CUSTOM" {
		item.Title = textPtr(v.Title)
		item.Note = textPtr(v.Note)
		if row.SupersededAt == nil {
			v.FollowupId = textPtr(item.Id)
		}
	}
}

// buttons 候选与责任人自身的办结、追加和说明独立判断。
func (p *followupPage) buttons(item *api.PersonnelFollowupItem, d *ent.HcmPerDelivery) {
	for _, m := range p.candidates {
		if item.OwnerMemberId != m.MemberId {
			item.Candidates = append(item.Candidates, m)
		}
	}
	if len(item.Candidates) > 0 {
		item.Actions = append(item.Actions, "REASSIGN")
	}
	if !followupActorMatches(p.x, p.owner, p.aliases) {
		return
	}
	item.Actions = append(item.Actions, "NOTE")
	// 仅检查是否允许提供新凭据，预览引用不写入任何事实。
	if p.mayClose("page-close-" + item.Id) {
		item.Actions = append(item.Actions, "CLOSE")
	}
	in := followupInput{edition: item.Edition, version: item.Version}
	if p.correctGuard(in, &api.PersonnelFollowupCorrect{CorrectionKey: "page-check", ProofRef: "page-correct"}) == nil {
		item.Actions = append(item.Actions, "CORRECT")
	}
	p.deliveryButtons(item, d)
}

// deliveryButtons 只有已有真实投递尝试且无进行中租约才允许转人工核对。
func (p *followupPage) deliveryButtons(item *api.PersonnelFollowupItem, d *ent.HcmPerDelivery) {
	if item.Routing == "MANUAL" || d == nil {
		return
	}
	if d.State == "MANUAL" && d.LeaseUntil == nil {
		item.Actions = append(item.Actions, "MANUAL_RESULT")
		return
	}
	if d.Attempt > 0 && d.State != "SUCCESS" && d.State != "MANUAL" && (d.LeaseUntil == nil || !p.x.Now.Before(*d.LeaseUntil)) {
		item.Actions = append(item.Actions, "MANUAL_CHECK")
	}
}
