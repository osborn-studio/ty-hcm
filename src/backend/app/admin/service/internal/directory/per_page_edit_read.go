// 原经办只凭当前草稿定位读取自己的申请和本次获权工作。
package directory

import (
	"errors"
	"fmt"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
)

// comparePage 审批仍只认原步骤，草稿必须给出当前修订并通过编辑校验。
func (t *approvalTicket) comparePage(in *api.PersonnelCompareQuery) (*api.PersonnelCompareReply, error) {
	if in.RevisionId == "" {
		return t.compareCurrent(in)
	}
	if !compareVersion(in.RevisionId) {
		return nil, ErrInvalid
	}
	if t.Value.State != "DRAFT" {
		return t.moveProgress(in)
	}
	q := &api.PageRevisionRequest{CaseId: in.CaseId, RevisionId: in.RevisionId, RevisionNo: in.RevisionNo, ExpectedVersion: in.ExpectedVersion}
	if err := (&pageRevision{approvalTicket: t, q: q}).currentPage(); err != nil {
		return nil, err
	}
	// 退回重提不能恢复旧修订。
	if fmt.Sprint(t.Value.Version) != q.ExpectedVersion {
		return nil, ErrConflict
	}
	day := (&ProfileSession{x: t.workSession}).BusinessDay()
	c := &comparison{approvalTicket: t, doc: t.owners.docket, handling: true, detail: &api.PersonnelComparison{Kind: t.body.Term.Axis}}
	c.out = &api.PersonnelCompareReply{Draft: q, Day: &day, Comparison: c.detail}
	return c.editPage()
}

// editPage 原单内容与当日工作分别验权，未分配花名册时不能附带整行。
func (c *comparison) editPage() (*api.PersonnelCompareReply, error) {
	if err := c.loadFields(); err != nil {
		return nil, err
	}
	if err := c.editContent(); err != nil {
		return nil, err
	}
	if err := c.editEmployee(); err != nil && !errors.Is(err, roles.ErrForbidden) {
		return nil, err
	}
	return c.out, nil
}

// editContent 离职说明和交接仅从原登记解封，异动复用逐岗期间和编制对照。
func (c *comparison) editContent() error {
	if c.doc.Kind == "EXIT" {
		return c.exitDraft()
	}
	if err := c.moveConflicts(); err != nil {
		return err
	}
	return c.moveDraft()
}

// exitDraft 交接与离职原因按当前修订回填。
func (c *comparison) exitDraft() error {
	form, err := c.exitForm()
	if err != nil {
		return err
	}
	form.EmploymentNo, form.ExpectedVersion, form.ObjectId = c.body.Term.Job, c.body.Version, c.body.Object
	form.LastDay, form.Reason = c.body.Term.Last, c.body.Term.Value
	c.out.Draft.Content = &api.PageRevisionRequest_Exit{Exit: form}
	return nil
}

// moveDraft 调薪只交付原单定位，前后金额必须走独立查阅和留痕。
func (c *comparison) moveDraft() error {
	if err := c.workChange(); err != nil {
		return err
	}
	if c.detail.Reason == nil {
		v, err := c.compareReason(c.doc)
		if err != nil {
			return err
		}
		c.detail.Reason = &v
	}
	return c.editMove()
}

// editEmployee 不接受传入的人员或工作号，名册仍按当前登录人和账套日核权。
func (c *comparison) editEmployee() error {
	x := &rosterSession{workSession: c.workSession, rows: map[string]*rosterLine{}, stores: map[string]bool{}}
	q := per.DailyQuery{Tab: "ACTIVE", Day: c.out.GetDay()}
	r, err := x.readDay(SelfAccess{User: c.subject}, q, c.profileStore)
	if err != nil {
		return err
	}
	list, snapshot, err := r.basis.currentList(q)
	if err != nil {
		return err
	}
	// 全部命中行内仅允许本单工作，不按同名、同人另一公司选取。
	r.active = list.Active
	for _, w := range list.Active {
		if w.Job == c.body.Term.Job && w.Kind == "PRIMARY" && r.jobs[w.Segment] != nil && r.jobs[w.Segment].ID == valueOf(c.doc.EmploymentID) {
			return c.editRow(r, w, snapshot)
		}
	}
	return nil
}

// editRow 只取当前工作，不把办理无关的档案、照片、银行卡和备注带入草稿。
func (c *comparison) editRow(r *dailyRead, w per.DailyWork, snapshot string) error {
	item := dailyDisplay(RosterView{}, w, snapshot)
	item.Fields = w.Display()
	r.editing = true
	if err := r.expandDetail(item, w); err != nil {
		return err
	}
	if err := r.labelPage([]*api.DailyRosterLine{item}); err != nil {
		return err
	}
	c.out.Employee = item
	return nil
}
