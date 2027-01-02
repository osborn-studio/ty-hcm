// 行内动作与详情使用同一原单和当期授权，执行仍由原命令复核。
package directory

import (
	"context"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/per"
	"strconv"
)

// canEditJob 只允许仍在办理的本单持有人修改完整安排。
func (t *approvalTicket) canEditJob(d *ent.HcmPerDocket) bool {
	if t.pool == nil || t.body.Issued == nil || !t.currentOwner() || t.row.ApprovalState != "DRAFT" || d.RootCaseID != d.CaseID {
		return false
	}
	if d.Stage != "FILL" && d.Stage != "VERIFY" && d.Stage != "RETURNED" {
		return false
	}
	return t.permit(t.me, "entry", "submit", "DRAFT") && writableArrangement(t.pool.fields.Matrix) == nil
}

// entryExtraActions 重开不依赖原经办人在职。
func (p *pageTicket) entryExtraActions() {
	t, d := p.t, p.doc
	if p.facts.Stage != "CANCELLED" || t.pool == nil || t.body.Issued == nil || d.CaseID != d.RootCaseID || d.EmploymentID != nil || d.EffectiveOn == nil {
		return
	}
	if t.permit(t.me, "entry", "submit", "DRAFT") && p.read("name") && t.pool.fields.Matrix.Allows("arrange", "salary", true) {
		p.access.Allowed = append(p.access.Allowed, "REFILL")
	}
}

// canWitness 到岗核对必须另有整套资料核对权。
func (p *pageTicket) canWitness() bool {
	t, d := p.t, p.doc
	if d.Kind != "ENTRY" || d.Stage != "ARRIVAL" || !p.facts.ByHR || p.facts.Unknown || p.linked || t.pool == nil {
		return false
	}
	switch p.facts.Response {
	case "CONFIRMED", "WITNESSED", "DISPUTED":
		return false
	}
	x := VerifyWork{t: t, Doc: d, Fields: t.pool.fields}
	_, ok := x.WitnessRight()
	return ok && t.handlerPermit(t.me, "inPerson", d.Stage)
}

// EntryRowDetail 仅按单据所属门店和实时授权打开行详情。
func (w Workflow) EntryRowDetail(ctx context.Context, id int64, edit bool) (EntryReviewPage, error) {
	var page EntryReviewPage
	err := w.entryRow(ctx, id, func(p *pageTicket) (err error) {
		page, err = p.rowDetails(edit)
		return err
	})
	return page, err
}

// EntryRowReveal 在办理详情上点「查看」，沿用同一定位和授权，只给这一项并留一条记录。
func (w Workflow) EntryRowReveal(ctx context.Context, id int64, item string) (EntryReviewPage, error) {
	var page EntryReviewPage
	err := w.entryRow(ctx, id, func(p *pageTicket) (err error) {
		page, err = p.rowReveal(item)
		return err
	})
	return page, err
}

// entryRow 锁定原单后按当前登录人的列表权限重新定位，提交失败时调用方不得返回内容。
func (w Workflow) entryRow(ctx context.Context, id int64, run func(*pageTicket) error) error {
	return w.runPERScope(ctx, &data.PERApprovalScope{Case: id}, true, func(x *workSession) error {
		rows, err := x.approvalTickets(id)
		if err != nil {
			return err
		}
		if len(rows) != 1 || rows[0].owners == nil || rows[0].owners.docket.Kind != "ENTRY" {
			return ErrForbidden
		}
		// 按当前登录人的列表权限重新定位，不能只凭单号取值。
		p := rows[0].pageScope(w)
		if p == nil || !p.t.matchesDocket(p.doc) {
			return ErrForbidden
		}
		return run(p)
	})
}

// rowPage 详情和「查看」使用同一份原单定位。
func (p *pageTicket) rowPage() EntryReviewPage {
	d := p.doc
	state := VerifyState{Case: d.CaseID, Revision: d.RevisionID, Version: d.Version, Epoch: d.FillEpoch, Stage: d.Stage, Mode: d.FillMode}
	return EntryReviewPage{State: state, DetailsOnly: true}
}

// rowReveal 已取消的原单只能看证件号和卡号，仍在办理的只能看工资，其他人一律不能借用。
func (p *pageTicket) rowReveal(item string) (EntryReviewPage, error) {
	t := p.t
	if p.duty != "handle" || !t.currentOwner() || t.archivedOwner(p.doc) == (item == "salary") {
		return EntryReviewPage{}, ErrForbidden
	}
	if item != "salary" {
		return t.archiveReveal(p.rowPage(), item)
	}
	x, err := t.verifyRead()
	if err != nil {
		return EntryReviewPage{}, err
	}
	return x.revealSalary(t.capacityStore(), p.rowPage())
}

// rowDetails 进度查看不自动获得工资、代录或核验权限。
func (p *pageTicket) rowDetails(edit bool) (EntryReviewPage, error) {
	out := p.rowPage()
	if edit {
		return p.jobDetails(out)
	}
	page, err := p.briefDetails(out)
	if err != nil {
		return page, err
	}
	page.Controls = &api.EntryVerificationView{}
	p.t.approvalLocator(page.Controls)
	p.initRow()
	return page, p.loadControls(page.Controls)
}

// jobDetails 仅返回授权安排和写入定位。
func (p *pageTicket) jobDetails(out EntryReviewPage) (EntryReviewPage, error) {
	t, d := p.t, p.doc

	if !t.canEditJob(d) {
		return EntryReviewPage{}, ErrForbidden
	}
	a := reviewPageAccess{t, d, t.pool.fields, "arrange"}
	err := a.arrangement(&out.Page, t.capacityStore())
	return out, err
}

// briefDetails 普通经办沿用原有详情及退回原因授权。
func (p *pageTicket) briefDetails(out EntryReviewPage) (EntryReviewPage, error) {
	t, d := p.t, p.doc
	if p.duty == "handle" && t.archivedOwner(d) {
		return t.archiveDetails(out)
	}
	// 普通经办沿用原有详情及退回原因授权。
	if t.currentOwner() && p.duty == "handle" {
		if x, err := t.verifyRead(); err == nil {
			return x.entryDetails(t.capacityStore(), out)
		} else if err != ErrForbidden {
			return EntryReviewPage{}, err
		}
	}
	p.initRow()
	if !p.progress() {
		return EntryReviewPage{}, ErrForbidden
	}
	out.Page = EntryPage{Progress: p.row.Progress, Waiting: p.row.Waiting, Handler: p.row.GetOwner(), Mode: d.FillMode}
	return out, nil
}

// editableTerms 试用状态和占编选择沿用原发单结构。
func editableTerms(v per.IssueTerms, out map[string]string) {
	out["seat"] = v.Capacity
	out["noProbation"] = strconv.FormatBool(v.NoTrial)
}
