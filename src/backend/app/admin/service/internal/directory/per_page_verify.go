// 核验详情复用列表的获权动作和正式送审前检查。
package directory

import (
	"fmt"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	review "go-wind-admin/app/admin/service/internal/data/ent/hcmperreview"
	task "go-wind-admin/app/admin/service/internal/data/ent/hcmtask"
	"google.golang.org/protobuf/proto"
	"slices"
)

// ReviewControls 此方法只在实际核验人通过整页授权后调用。
func (x *VerifyWork) ReviewControls(w Workflow, page EntryReviewPage, out *api.EntryVerificationView) error {
	t := x.t
	t.approvalLocator(out)
	if err := x.previousReviews(out); err != nil {
		return err
	}
	if err := x.returnOpinion(out); err != nil {
		return err
	}
	// 只在本店合法经办范围内装配动作和送审信息。
	p := t.pageScope(w)
	if p == nil {
		return nil
	}
	return x.fillControls(p, page, out)
}

// fillControls 页面只允许提交没有阻断项的当前修订。
func (x *VerifyWork) fillControls(p *pageTicket, page EntryReviewPage, out *api.EntryVerificationView) error {
	p.initRow()
	if err := p.loadControls(out); err != nil {
		return err
	}
	if err := x.reviewChecks(p, page, out); err != nil {
		return err
	}
	if len(out.Blockers) > 0 {
		out.Actions = slices.DeleteFunc(out.Actions, func(v string) bool { return v == "SUBMIT" })
	}
	return nil
}

// loadControls 当前页面与本单列表共用核验完成、送审资格和状态判断。
func (p *pageTicket) loadControls(out *api.EntryVerificationView) error {
	rows := []*pageTicket{p}
	if err := p.t.pageVerified(rows); err != nil {
		return err
	}
	if err := p.t.pageFacts(rows); err != nil {
		return err
	}
	if p.progress() {
		out.Actions = p.row.Actions
	}
	return nil
}

// previousReviews 已通过的项目保留真实核验人，补交项按核验代次回查退回说明。
func (x *VerifyWork) previousReviews(out *api.EntryVerificationView) error {
	t, d := x.t, x.Doc
	var keys []string
	for _, item := range out.Items {
		// 有效期从证件原件派生，资料目录没有单独的有效期字段。
		field := item.Item
		if field == "identity.expiry" {
			field = "identity.photo"
		}
		if x.pageField("VERIFY", field) {
			keys = append(keys, item.Item)
		}
	}
	if len(keys) == 0 {
		return nil
	}
	// 已失效的旧退回行仍可作为退回记录，不能代替新一代核验结论。
	rows, err := t.Tx.HcmPerReview.Query().Where(review.TenantID(d.TenantID), review.BookID(d.BookID), review.RevisionID(d.RevisionID), review.Kind("FIELD"), review.ObjectKeyIn(keys...)).
		Order(ent.Desc(review.FieldGeneration)).All(t.ctx)
	if err != nil {
		return err
	}
	return x.applyHistory(rows, out)
}

// applyHistory 仅使用核准的退回说明解封入口，不还原旧资料或旧原件。
func (x *VerifyWork) applyHistory(rows []*ent.HcmPerReview, out *api.EntryVerificationView) error {
	t := x.t
	history := map[string]data.FormReturn{}
	for _, r := range rows {
		if r.ReasonRef != nil && valueOf(r.Verdict) == "RETURNED" && history[r.ObjectKey].Reason == 0 {
			history[r.ObjectKey] = data.FormReturn{Reason: *r.ReasonRef}
		}
	}
	// 已清除的原因不恢复。
	e := data.SelfEntry{Row: x.Doc, Form: data.EntryForm{Content: data.FormContent{Returns: history}}}
	store := t.capacityStore()
	store.Session = x.Account
	notes, err := e.ReviewReasons(t.ctx, t.Tx, store, x.Actor.BindingID)
	if err != nil {
		return err
	}
	return x.attachReviews(rows, notes, out)
}

// attachReviews 绑定本项本代实际核验人，不能以现经办人冒充。
func (x *VerifyWork) attachReviews(rows []*ent.HcmPerReview, notes map[string]string, out *api.EntryVerificationView) error {
	var bindings []int64
	for _, r := range rows {
		bindings = append(bindings, r.BindingID)
	}
	if len(bindings) == 0 {
		return nil
	}
	names, err := pageHandlers(x.t.ctx, x.t.Tx, uint32(x.Doc.TenantID), bindings)
	if err != nil {
		return err
	}
	// 未通过或旧代的记录不占用本版核验人栏位。
	for _, item := range out.Items {
		if text := notes[item.Item]; text != "" {
			item.PreviousReason = &text
		}
		x.attachReviewer(item, rows, names)
	}
	return nil
}

// attachReviewer 只选当前代的真实核验人。
func (x *VerifyWork) attachReviewer(item *api.EntryVerifyItemView, rows []*ent.HcmPerReview, names map[int64]string) {
	for _, r := range rows {
		if item.Item == r.ObjectKey && item.Generation == r.Generation && r.State != "INVALID" && data.CurrentEntryReviewer(x.Doc, r) {
			item.Reviewer = proto.String(handlerLabel(names, r.BindingID))
			break
		}
	}
}

// returnOpinion 仅呈现本修订直属的审批退回意见。
func (x *VerifyWork) returnOpinion(out *api.EntryVerificationView) error {
	t, d := x.t, x.Doc
	if t.row.PreviousID == nil || !x.Fields.Matrix.Allows("handle", "opinion", false) {
		return nil
	}
	row, err := t.Tx.HcmTask.Query().Where(task.TenantID(d.TenantID), task.BookID(d.BookID), task.RevisionID(*t.row.PreviousID), task.State("RETURNED")).Order(ent.Desc(task.FieldID)).First(t.ctx)
	if ent.IsNotFound(err) {
		return nil
	}
	if err != nil {
		return err
	}
	out.ApprovalReason = row.Reason
	return nil
}

// submittedTime 使用最近一次本人声明或代录交件事实。
func submittedTime(records []*api.EntryPageRecord) *string {
	for _, r := range slices.Backward(records) {
		if r.Action == "提交资料" || r.Action == "提交代录" {
			return &r.At
		}
	}
	return nil
}

// reviewChecks 送审检查只给业务结论，不返回预计号码。
func (x *VerifyWork) reviewChecks(p *pageTicket, page EntryReviewPage, out *api.EntryVerificationView) error {
	out.SubmittedAt = submittedTime(out.Records)
	if x.Doc.EffectiveOn == nil || x.t.body.Issued == nil {
		return nil
	}
	// 使用同一受理日期和预览工号检查，不建立占用。
	if err := x.reviewNumber(out); err != nil {
		return err
	}
	if err := x.reviewSeats(out); err != nil {
		return err
	}
	if err := x.reviewNames(page.State, out); err != nil {
		return err
	}
	return p.reviewSubmission(out)
}

// reviewNumber 只读检查不占工号。
func (x *VerifyWork) reviewNumber(out *api.EntryVerificationView) error {
	t := *x.t
	t.day = *x.Doc.EffectiveOn
	t.docketBasis = &docketSnapshot{}
	if err := t.numberFinding(); err != nil {
		return err
	}
	out.NumberStatus = t.previewNumber()
	if !slices.Contains([]string{"可申请新工号", "沿用原工号"}, out.GetNumberStatus()) {
		out.Blockers = append(out.Blockers, "NUMBER")
	}
	return nil
}

// approvalLocator 与审批预览逐项校验的工作流修订保持一致。
func (t *approvalTicket) approvalLocator(out *api.EntryVerificationView) {
	out.RevisionNo = proto.String(fmt.Sprint(t.Value.Number))
	out.ExpectedVersion = proto.String(fmt.Sprint(t.Value.Version))
	out.Generation = proto.Int32(t.Value.Generation)
}
