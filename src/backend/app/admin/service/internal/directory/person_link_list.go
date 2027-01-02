// 待核清单和核对通过使用同一组判断，页面看到的不能通过原因就是接口会返回的原因。
package directory

import (
	"context"
	"errors"
	"strconv"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/accountdirectory"
	"go-wind-admin/app/admin/service/internal/accounts"
	"go-wind-admin/app/admin/service/internal/adminscope"
	"go-wind-admin/app/admin/service/internal/continuity"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmcommand"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmdirectgrant"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpersonbinding"
	"go-wind-admin/app/admin/service/internal/grantbasis"
	"go-wind-admin/app/admin/service/internal/roles"
)

// linkFacts 一页申请共用的现状，批量读取一次，逐份判断时不再查库。
type linkFacts struct {
	*linkSession                         // 核对人
	rows         map[uint32]accounts.Row // 账号、提交人和处理人
	people       linkPeople              // 核对人看得到的员工
	owners       map[string][]linkOwner  // 员工现在对上的账号
	before       map[int64]string        // 换人前的关联对应的人员标识
	direct       map[uint32]int64        // 各账号单独授予、通过时会收回的权限数
	windows      []continuity.Window     // 管理员时段
}

// List 待核的按提交先后，已处理的新的在前。总数为本账套该类全部申请。
func (p PersonLinks) List(ctx context.Context, q *api.PersonLinkQuery) (*api.PersonLinks, error) {
	var out *api.PersonLinks
	err := p.run(ctx, roles.AccountOperation{}, func(x *linkSession) error {
		offset, limit, err := linkPage(q.GetPage(), q.GetPageSize())
		if view := q.GetView(); err != nil || view != "" && view != "OPEN" && view != "DONE" {
			return LinkInvalid
		}
		out, err = x.page(x.queue(q.GetView()), offset, limit)
		return err
	})
	return out, err
}

// page 总数和当前页用同一组条件。
func (x *linkSession) page(q *ent.HcmCommandQuery, offset, limit int) (*api.PersonLinks, error) {
	total, err := q.Clone().Count(x.ctx)
	if err != nil {
		return nil, err
	}
	rows, err := q.Offset(offset).Limit(limit).All(x.ctx)
	if err != nil {
		return nil, err
	}
	// 超出末页时只有总数。
	items, err := x.describe(rows)
	return &api.PersonLinks{Items: items, Total: int64(total)}, err
}

// queue 办结与否就是待核和已处理的分界。
func (x *linkSession) queue(view string) *ent.HcmCommandQuery {
	q := offers(x.Tx.Client(), x.Actor.TenantID).Where(hcmcommand.BookID(x.Actor.BookID))
	if view == "DONE" {
		return q.Where(hcmcommand.Outcome("COMPLETED")).Order(ent.Desc(hcmcommand.FieldID))
	}
	return q.Where(hcmcommand.Outcome("ACCEPTED")).Order(ent.Asc(hcmcommand.FieldID))
}

// describe 一页申请的全部显示内容。
func (x *linkSession) describe(rows []*ent.HcmCommand) ([]*api.PersonLink, error) {
	if len(rows) == 0 {
		return nil, nil
	}
	list, err := x.applications(rows)
	if err != nil {
		return nil, err
	}
	// 现状整页只读一次，逐份显示时不再查库。
	f, err := x.facts(list)
	if err != nil {
		return nil, err
	}
	out := make([]*api.PersonLink, 0, len(list))
	for _, a := range list {
		out = append(out, f.view(a))
	}
	return out, nil
}

// facts 取回账号、员工、关联和管理员时段。没有花名册范围时员工为空，仍可看申请。
func (x *linkSession) facts(list []linkApply) (*linkFacts, error) {
	f := &linkFacts{linkSession: x}
	var err error
	if f.people, err = x.people(); err != nil {
		return nil, err
	}
	if err = f.accounts(list); err != nil {
		return nil, err
	}
	// 名称和关联只为清单里出现的员工查。
	staff := f.people.mentioned(list)
	if f.owners, err = x.owners(staff); err != nil {
		return nil, err
	}
	if err = x.label(staff); err != nil {
		return nil, err
	}
	f.windows, err = adminscope.Timeline(x.ctx, x.Tx.Client(), x.Actor.TenantID, x.Now)
	return f, err
}

// accounts 提交人和处理人的姓名也取自当前目录，已经离开的账号显示为空。
func (f *linkFacts) accounts(list []linkApply) error {
	users, bindings := []uint32{}, []int64{}
	for _, a := range list {
		users = append(users, a.detail.User, a.first.UserID)
		if a.done != nil {
			users = append(users, f.reviewer(a))
		}
		if a.detail.Binding > 0 {
			bindings = append(bindings, a.detail.Binding)
		}
	}
	// 看不到或已删除的账号不在结果里。
	scope := accountdirectory.Scope{TenantID: f.Actor.TenantID, BookID: f.Actor.BookID, At: f.Now, Shared: f.Actor.RequireShared}
	var err error
	if f.rows, err = accountdirectory.Pick(f.ctx, f.Tx.Client(), scope, users); err != nil {
		return err
	}
	if f.direct, err = f.grants(list); err != nil {
		return err
	}
	return f.previous(bindings)
}

// grants 单独授予的权限也会在通过时收回。条件与实际收回相同，含其他账套和预约的。
func (x *linkSession) grants(list []linkApply) (map[uint32]int64, error) {
	users := make([]int64, 0, len(list))
	for _, a := range list {
		users = append(users, int64(a.detail.User))
	}
	rows, err := x.Tx.HcmDirectGrant.Query().Where(hcmdirectgrant.TenantID(int64(x.Actor.TenantID)), hcmdirectgrant.UserIDIn(users...),
		hcmdirectgrant.ValidUntilGT(x.Now), hcmdirectgrant.Or(hcmdirectgrant.RevokedAtIsNil(), hcmdirectgrant.RevokedAtGT(x.Now))).
		Select(hcmdirectgrant.FieldUserID).All(x.ctx)
	// 一次取回整页，按账号累计。
	out := make(map[uint32]int64, len(list))
	for _, g := range rows {
		out[uint32(g.UserID)]++
	}
	return out, err
}

// previous 原来对应的人按提交时的关联找，不受之后变化影响。
func (f *linkFacts) previous(ids []int64) error {
	rows, err := f.Tx.HcmPersonBinding.Query().Where(hcmpersonbinding.IDIn(ids...)).All(f.ctx)
	f.before = make(map[int64]string, len(rows))
	for _, b := range rows {
		f.before[b.ID] = b.PersonKey
	}
	return err
}

// reviewer 处理人账号，格式不符时为零。
func (x *linkSession) reviewer(a linkApply) uint32 {
	who, err := x.review.Offerer(a.done)
	if err != nil {
		return 0
	}
	return who.UserID
}

// view 一份申请的显示内容。版本号覆盖核对人看到的每一项，任何一项变了都要重新看过。
func (f *linkFacts) view(a linkApply) *api.PersonLink {
	d, account := a.detail, f.rows[a.detail.User]
	v := &api.PersonLink{Id: a.cmd.ID, State: a.state(), Action: d.Action, Source: d.Source, UserId: d.User, Username: account.Username, Realname: account.Realname,
		SubmitterId: a.first.UserID, Submitter: f.rows[a.first.UserID].Realname, SubmittedAt: linkMoment(a.cmd.CreatedAt), Reason: d.Reason}
	if s := f.people.find(d); s != nil {
		v.Employee = &api.PersonLinkEmployee{Name: s.shown(), StaffNo: s.staffNo, Store: s.store, Position: s.position}
		v.NameDiffers = s.name != nil && *s.name != account.Realname
	}
	// 换人前的姓名同样只在本人范围内显示。
	if key := f.before[d.Binding]; key != "" {
		v.PreviousName = f.people.named(f.group(key))
	}
	if a.done != nil {
		f.closed(a, v)
		return v
	}
	v.Assignments, v.Delegations = account.Assignments+f.direct[d.User], account.Delegations
	v.Revision = orgDigest("person-link", v)
	return f.actions(a, v)
}

// closed 已处理的申请显示处理人、时间、原因和当时收回的数量，不再提供任何动作。
func (f *linkFacts) closed(a linkApply, v *api.PersonLink) {
	r := a.result
	v.ReviewerId, v.ReviewedAt, v.ReviewReason = f.reviewer(a), linkMoment(a.done.CreatedAt), r.Reason
	v.Reviewer = f.rows[v.ReviewerId].Realname
	v.Assignments, v.Delegations = r.Assignments, r.Delegations
}

// actions 本人此刻能做什么。提示只供页面显示，真正办理时都会重新核对。
func (f *linkFacts) actions(a linkApply, v *api.PersonLink) *api.PersonLink {
	v.Blocked = string(f.refusal(a))
	v.CanApprove = v.Blocked == ""
	v.CanReturn = !f.sameSubmitter(a)
	v.CanWithdraw = a.first.UserID == f.Actor.UserID
	return v
}

// refusal 不能通过的第一个原因，可以通过时为空。先看是不是同一个人，再看资格，最后看账号和员工的变化。
func (f *linkFacts) refusal(a linkApply) LinkReason {
	d, staff := a.detail, f.people.find(a.detail)
	switch {
	case f.sameSubmitter(a), d.User == f.Actor.UserID, staff != nil && f.same(staff.key, f.review.Key()):
		return LinkSame
	case f.submitterGone(a):
		return LinkSubmitter
	case f.people.denied && d.Source == linkRoster:
		return LinkRoster
	}
	return f.changed(d, staff)
}

// changed 提交之后账号或员工发生的变化。账号停用过、改过授权或换过人，版本都会变。
func (f *linkFacts) changed(d linkDetail, staff *linkStaff) LinkReason {
	if row := f.rows[d.User]; row.Status != "NORMAL" || row.Epoch != d.Version || row.BindingID != d.Binding {
		return LinkAccount
	}
	// 离职、换店、失去范围和看不到姓名统一提示，不透露具体是哪一种。
	if staff == nil || staff.name == nil {
		return LinkPerson
	}
	if len(f.owners[f.group(staff.key)[0]]) > 0 {
		return LinkTaken
	}
	if errors.Is(accounts.KeepsAdmin(f.windows, f.Actor, d.User, f.Now), accounts.ErrLastAdmin) {
		return LinkLastAdmin
	}
	return ""
}

// sameSubmitter 核对人是不是提交人：同一账号、同一人的另一个账号、合并前后的档案都算，核对人身份不明也按是处理。
func (x *linkSession) sameSubmitter(a linkApply) bool {
	mine := x.review.Key()
	if a.first.UserID == x.Actor.UserID || mine == "" || x.same(mine, x.review.ManagerKey(a.first.UserID)) {
		return true
	}
	// 提交人现在可能已经不在授权目录里，仍按提交时留下的摘要认人。
	for _, key := range x.group(mine) {
		if grantbasis.Digest(key) == a.cmd.ResultRef {
			return true
		}
	}
	return false
}

// submitterGone 供清单提示。正式通过时还会用新授权待核的同一条规则再核一次。
func (f *linkFacts) submitterGone(a linkApply) bool {
	first, row := a.first, f.rows[a.first.UserID]
	if row.Status != "NORMAL" || row.Epoch != first.Epoch || row.MembershipID != first.MembershipID ||
		grantbasis.Digest(f.review.ManagerKey(first.UserID)) != a.cmd.ResultRef {
		return true
	}
	// 管理时段以核验时刻为起点，尚未生效的不算。
	book := strconv.FormatInt(f.Actor.BookID, 10)
	for _, w := range f.windows {
		if w.Scope == book && w.TenantID == f.Actor.TenantID && w.UserID == first.UserID && w.Start.Equal(f.Now) {
			return false
		}
	}
	return true
}
