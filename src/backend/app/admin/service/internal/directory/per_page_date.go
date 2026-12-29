// 改期的试用末日随审批子单冻结，只有当前已落实的改期才能用于入职。
package directory

import (
	"encoding/json"
	"fmt"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	cmd "go-wind-admin/app/admin/service/internal/data/ent/hcmcommand"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// dateReceipt 请求号为空时，仅回读本人在该单最近一次受理。
func (t *approvalTicket) dateReceipt(s data.RescheduleScope, key string) (*ent.HcmCommand, error) {
	actor := t.personnelActor(t.me.BindingID)
	if key != "" {
		return data.ReadRescheduleCommand(t.ctx, t.Tx.Client(), s, data.RescheduleQuery{Actor: actor, Request: key})
	}
	return t.Tx.HcmCommand.Query().Where(cmd.TenantID(s.Tenant), cmd.BookID(s.Book), cmd.ActorKey(actor), cmd.ObjectKey(caseRef(s.Case)), cmd.ActionCode("PER_RESCHEDULE"), cmd.Outcome("COMPLETED")).Order(ent.Desc(cmd.FieldID)).First(t.ctx)
}

// dateIntent 旧请求未填调整项时沿用原来的受理摘要。
func dateIntent(id int64, in *api.RescheduleSubmitRequest) string {
	key := orgDigest("RESCHEDULE", id, in.GetDay(), in.GetReason())
	if in.ProbationEnd != nil {
		return orgDigest(key, in.GetProbationEnd())
	}
	return key
}

// proposeTrial 不改变是否试用的批准结论，只允许调整已有试用期。
func (w *RescheduleWork) proposeTrial(last *string, day string) error {
	w.priorTrial = w.ProbationEnd
	if last == nil {
		return nil
	}
	if w.NoProbation || w.priorTrial == "" || *last == "" {
		return ErrInvalid
	}
	if _, err := per.BusinessPeriod(day, *last); err != nil {
		return ErrInvalid
	}
	w.ProbationEnd = *last
	return nil
}

// currentTrial 多次改期使用已落实的最新试用末日，拒绝悬空的来源。
func (t *approvalTicket) currentTrial(w *RescheduleWork) error {
	v := w.Root.Instr
	if v.AmendID == nil {
		return nil
	}
	// 复用入职执行核对改期子单及权威指令的条件。
	x := entryExecution{approvalTicket: t, registered: &perstore.ExecutionRecord{Docket: w.Root.Doc, Instruction: v}}
	if err := x.matchAmended(*v.AmendID); err != nil {
		return err
	}
	if t.body.DateTrial != "" {
		w.ProbationEnd = t.body.DateTrial
	}
	return nil
}

// applyTrial 仅在已核原单、审批状态与执行指令后取出拟定日期。
func (t *entryExecution) applyTrial(raw []byte) error {
	var body approvalPayload
	if json.Unmarshal(raw, &body) != nil {
		return ErrConflict
	}
	t.body.DateTrial = body.DateTrial
	return nil
}

// previewTerms 有效期只给对应证件，不把核验页其他原件带入预览。
func (w *RescheduleWork) previewTerms(out *api.ReschedulePreviewReply, day string) {
	out.NoProbation = &w.NoProbation
	if w.ProbationEnd != "" {
		out.ProbationEnd = &w.ProbationEnd
	}
	t, d := w.source, w.Root.Doc
	if out.Action != "CHECK_EXPIRY" || !t.verifyFieldPermit(t.me, "identity.photo", "original", "VERIFY") {
		return
	}
	photo, err := data.CurrentPhoto(d, per.IDExpiry, day, "MANUAL")
	if err != nil {
		return
	}
	// 查阅路由仍按当前原件、经办身份和版本重验。
	if _, err = t.entryVerifyRoute(photo.Asset, photo.Edition); err != nil {
		return
	}
	set, err := data.VerifyOriginal(d, photo.Asset, photo.Edition)
	if err != nil || len(set.Files) != 1 {
		return
	}
	out.Originals = []*api.EntryOriginalRef{{AssetId: fmt.Sprint(photo.Asset), Edition: fmt.Sprint(photo.Edition), Category: set.Files[0].Category, Sequence: 1}}
}
