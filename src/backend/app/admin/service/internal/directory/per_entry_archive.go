// 已取消入职单在保留期内只供当前获权经办回看，不提供核验和编辑动作。
package directory

import (
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	s "go-wind-admin/app/admin/service/internal/data/ent/hcmpersecret"
	"go-wind-admin/app/admin/service/internal/per"
	"time"
)

// archivedOwner 归属、办理范围和当前门店核验资格均须仍然有效。
func (t *approvalTicket) archivedOwner(d *ent.HcmPerDocket) bool {
	if t.me == nil || d.Kind != "ENTRY" || (d.Stage != "CANCELLED" && d.Stage != "TERMINATED") || t.body.Issued == nil {
		return false
	}
	return d.OwnerMember == int64(t.me.MembershipID) && d.OwnerBindingID == t.me.BindingID && t.currentOwner() &&
		t.permit(t.me, "entry", "submit", "DRAFT") && t.handlerPermit(t.me, "verify", "VERIFY")
}

// archiveField 受控回看仍须逐项核查当前字段矩阵、原件授权和门店。
func (x *VerifyWork) archiveField(key string) bool {
	return x.Fields.Matrix.Allows("handle", key, false) && x.Fields.Matrix.Allows("verify", key, false) &&
		x.t.verifyFieldPermit(x.t.me, key, verifyItemPurpose(key), "VERIFY")
}

// archiveDetails 只读原单本人已交的号码和卡，不借用其他工作的最新资料。
func (t *approvalTicket) archiveDetails(out EntryReviewPage) (EntryReviewPage, error) {
	x, err := t.reviewWork()
	if err != nil {
		return out, err
	}
	out.Page, err = EntryRecords(t.ctx, t.Tx, x.Doc, false)
	if err != nil || len(x.Doc.Form) == 0 {
		return out, err
	}
	// 归档资料沿用原账套时区和当前可读范围。
	out.Page.Zone = x.Zone
	form, err := data.EntryFormForDocket(t.ctx, t.Tx, x.Doc, t.Now)
	if err != nil {
		return out, err
	}
	if err = x.archiveValues(&out, form); err != nil {
		return out, err
	}
	err = x.archiveFiles(&out)
	return out, err
}

// archiveValues 清除结果优先于旧表单引用，正常查阅须成功留痕。
func (x *VerifyWork) archiveValues(out *EntryReviewPage, form data.EntryForm) error {
	t := x.t
	q := data.EntryUnsealQuery{Docket: x.Doc, Form: form, Fields: []string{"identity.kind", "identity.number", "bank.name", "bank.number"}}
	for _, k := range q.Fields {
		if v := form.Content.Fields[k]; v.Ref > 0 && v.Source != "SHARED" && x.archiveField(k) {
			q.Allowed = append(q.Allowed, k)
		}
	}
	var err error
	// 已清除的字段只留清除标记，不再尝试取值。
	out.Page.Cleared, err = q.ExcludeCleared(t.ctx, t.Tx)
	if err != nil {
		return err
	}
	store := t.capacityStore()
	store.Session = t.Actor
	out.Values, err = (data.EntryUnseal{Store: store}).ReviewValues(t.ctx, t.Tx, q, x.Actor.BindingID)
	return err
}

// archiveFiles 仅签发当前原单中仍然存续的证件及工资卡定位。打开和回执再次核验用途与期限。
func (x *VerifyWork) archiveFiles(out *EntryReviewPage) error {
	files := map[int64]per.Original{}
	var ids []int64
	for _, f := range data.ReviewFiles(x.Doc) {
		if (per.IdentityCategory(f.Category) || f.Category == "BANK_CARD") && x.archiveField(per.OriginalField(f.Category)) {
			files[f.Secret] = f
			ids = append(ids, f.Secret)
		}
	}
	// 没有可见的原件时不查询附件。
	if len(ids) == 0 {
		return nil
	}
	rows, err := x.t.Tx.HcmPerSecret.Query().Where(s.TenantID(x.Doc.TenantID), s.CaseID(x.Doc.CaseID), s.IDIn(ids...)).
		Select(s.FieldID, s.FieldEraseState, s.FieldPurgedAt).Order(s.ByID()).All(x.t.ctx)
	if err != nil {
		return err
	}
	out.attachArchive(files, rows)
	return nil
}

// attachArchive 已销毁和暂封的照片都不能下发旧件定位。
func (out *EntryReviewPage) attachArchive(files map[int64]per.Original, rows []*ent.HcmPerSecret) {
	if out.Page.Cleared == nil {
		out.Page.Cleared = map[string]string{}
	}
	for _, row := range rows {
		f := files[row.ID]
		if row.EraseState == "PURGED" && row.PurgedAt != nil {
			out.Page.Cleared[per.OriginalField(f.Category)] = row.PurgedAt.UTC().Format(time.DateOnly)
		} else if row.EraseState == "OPEN" && row.PurgedAt == nil {
			out.Files = append(out.Files, f)
		}
	}
}
