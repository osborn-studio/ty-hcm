package directory

import (
	"context"
	"fmt"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"slices"
	"strings"
)

// Desk 先鉴权再筛选和分页。快照变化时要求从首页重新读取。
func (w Workflow) Desk(ctx context.Context, q *api.DeskQuery) (*api.WorkDesk, error) {
	out := &api.WorkDesk{}
	err := w.run(ctx, false, false, func(x *workSession) error {
		out.BookId, out.Zone, out.CanConfigure = fmt.Sprint(x.Actor.BookID), x.team.Book.TimeZone, x.config
		x.forms(out)
		all, err := x.visibleTickets()
		if err != nil {
			return err
		}
		// 同一次授权判断决定件数与明细。
		for _, t := range all {
			addWork(out, q.Tab, t.item())
		}
		out.Snapshot = orgDigest(x.Actor.UserID, x.Actor.BookID, x.Guard, q.Tab, out)
		return workPage(out, q)
	})
	return out, err
}

// visibleTickets 只留当前修订里本人看得到的组织申请，工作台和 AI 只读待办共用。
func (x *workSession) visibleTickets() ([]*ticket, error) {
	all, err := x.tickets(0)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(all, func(t *ticket) bool { return !t.current() || !t.visible() }), nil
}

// forms 附件仅向具备对应发起资格的人员提供候选名称。
func (x *workSession) forms(out *api.WorkDesk) {
	for _, s := range x.scopes() {
		t := x.blank(s)
		if !t.canStart(x.me) {
			continue
		}
		out.Forms = append(out.Forms, s)
		if s.Business == "CREATE" {
			out.Parents = append(out.Parents, s)
		}
		// 只附加当前业务对象的附件。
		for key, v := range x.files {
			if v.Business == s.Business && v.Object == s.Id {
				out.Evidence = append(out.Evidence, &api.WorkChoice{Id: key, Name: v.Title, OrgId: s.OrgId, Business: s.Business})
			}
		}
	}
	slices.SortFunc(out.Evidence, func(a, b *api.WorkChoice) int { return strings.Compare(a.Id, b.Id) })
}

// addWork 所有数量基于可见记录，不泄露其他人的单据。
func addWork(out *api.WorkDesk, tab string, v *api.WorkItem) {
	blocked := v.State == "BLOCKED" || v.Issue != "" || v.Execution == "BLOCKED" || v.Execution == "CHECKING"
	addWorkStatus(out, tab, v, blocked)
}

// addWorkStatus 列表与件数使用同一条受阻可见性判断。
func addWorkStatus(out *api.WorkDesk, tab string, v *api.WorkItem, blocked bool) {
	if v.Mine {
		out.Mine++
	}
	if v.Handled {
		out.Handled++
	}
	if v.Pending {
		out.Pending++
	}
	// 受阻标签与本人任务可以交叠。
	if blocked {
		out.Blocked++
	}
	if matchesDeskTab(tab, v, blocked) {
		out.Items = append(out.Items, v)
	}
}

// workPage 拦截迟到的分页请求。
func workPage(out *api.WorkDesk, q *api.DeskQuery) error {
	if !slices.Contains([]string{"", "all", "mine", "pending", "handled", "blocked"}, q.Tab) || q.Page < 0 || q.PageSize < 0 || q.PageSize > 100 {
		return ErrInvalid
	}
	if (q.Page > 1 || q.Snapshot != "") && q.Snapshot != out.Snapshot {
		return ErrConflict
	}
	size := int64(q.PageSize)
	if size == 0 {
		size = 20
	}
	out.Total = int64(len(out.Items))
	first := min(int64(max(q.Page-1, 0))*size, out.Total)
	out.Items = out.Items[first:min(first+size, out.Total)]
	return nil
}

// Detail 历史修订逐项重新鉴权，旧链接不能绕过回收。
func (w Workflow) Detail(ctx context.Context, q *api.WorkQuery) (*api.WorkDetail, error) {
	out := &api.WorkDetail{}
	err := w.run(ctx, false, false, func(x *workSession) error {
		t, all, err := x.find(q.CaseId, q.Revision)
		if err != nil {
			return err
		}
		if !t.visible() {
			return ErrForbidden
		}
		t.showDetail(out, all)
		return nil
	})
	return out, err
}

// showDetail 投影当前获权的原单和可追溯的历史版本。
func (t *ticket) showDetail(out *api.WorkDetail, all []*ticket) {
	out.Item, out.Form, out.CanAudit = t.item(), t.Form, t.canAudit()
	_, ok := t.material()
	out.CanDownload = ok && t.allow(t.me, "download")
	for _, v := range all {
		if v.visible() {
			out.History = append(out.History, v.item())
		}
	}
	if t.live() {
		out.Reviewers = []string{t.describe(t.Value.Assignee)}
	}
	if e := t.execution; e != nil {
		out.Instruction, out.Receipt = e.InstructionKey, valueOf(e.ReceiptKey)
	}
}

// matchesDeskTab 门店选择范围与本人实际可见的页签一致。
func matchesDeskTab(tab string, v *api.WorkItem, blocked bool) bool {
	return tab == "" || tab == "all" || tab == "mine" && v.Mine || tab == "pending" && v.Pending || tab == "handled" && v.Handled || tab == "blocked" && blocked
}

// deskStores 仅汇总已获准展示的门店，接收确认限定四项，不反推出其他门店。
func (p *pageTicket) deskStores(out *api.WorkDesk, tab string) {
	if p.duty == "receive" || !matchesDeskTab(tab, p.item, canResolveDesk(p.item)) {
		return
	}
	if out.Stores == nil {
		out.Stores = map[string]string{}
	}
	if p.home && p.row.GetStoreName() != "" {
		out.Stores[fmt.Sprint(p.doc.OrgID)] = p.row.GetStoreName()
	}
	if p.other && p.doc.OtherOrgID != nil && p.row.GetOtherStoreName() != "" {
		out.Stores[fmt.Sprint(*p.doc.OtherOrgID)] = p.row.GetOtherStoreName()
	}
}
