// 编辑项与代录保存共用现值、核准资料矩阵和可填写集合。
package service

import (
	"context"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/per"
	"slices"
)

// proxyPage 只有实际代录经办通过校验后才短暂解封原因。
func (p *entryVerifyPort) proxyPage(ctx context.Context, tx *ent.Tx, out *api.EntryVerificationView) error {
	w := p.work
	p.store.Session = w.Account
	form, err := data.EntryFormForDocket(ctx, tx, w.Doc, w.Now)
	if err != nil {
		return err
	}
	plan, err := p.currentPlan(ctx, tx, form)
	if err != nil {
		return err
	}
	// 可编辑项和代录说明分别取权。
	f := EntryFacts{Form: form, Plan: plan}
	p.proxyEditable(f, out)
	if err := p.proxyExplanation(ctx, tx, form, out); err != nil {
		return err
	}
	return p.proxyHints(ctx, tx, out)
}

// proxyExplanation 仅在代录原因获权时解封该项。
func (p *entryVerifyPort) proxyExplanation(ctx context.Context, tx *ent.Tx, form data.EntryForm, out *api.EntryVerificationView) error {
	if p.work.Fields.Matrix.Allows("proxyFill", "proxyReason", false) {
		reason, err := p.reason(ctx, tx, form)
		if err != nil {
			return err
		}
		out.ProxyReason = reason.Kind
		if reason.Detail != "" {
			out.ProxyDetail = &reason.Detail
		}
	}
	return nil
}

// proxyEditable 退回和核验改错时按原动作恢复可编辑集合。
func (p *entryVerifyPort) proxyEditable(f EntryFacts, out *api.EntryVerificationView) {
	if f.Form.Stage == "VERIFY" || f.Form.Stage == "RETURNED" {
		f.Form.Stage, f.Plan.Stage = "FILL", "FILL"
		f.Form.Allowed = per.EntryReviewFields(true, true)
	}
	for _, k := range p.permitted(f.Form.Allowed) {
		if k == "bank.holder" || !f.writable(k) {
			continue
		}
		out.Editable = append(out.Editable, k)
	}
	// 选交件也要通过对应栏位的编辑权检查。
	for _, cat := range []string{"ID_FRONT", "ID_BACK", "ID_BOTH", "ID_INFO", "BANK_CARD", "ENTRY_FORM", "OTHER"} {
		if slices.Contains(out.Editable, per.OriginalField(cat)) {
			out.Categories = append(out.Categories, cat)
		}
	}
}

// proxyHints 以原件和关联资料的可见范围筛选提示。
func (p *entryVerifyPort) proxyHints(ctx context.Context, tx *ent.Tx, out *api.EntryVerificationView) error {
	ids := map[string]bool{}
	for _, file := range out.Originals {
		ids[per.OriginalField(file.Category)] = true
	}
	for key := range out.Values {
		ids[key] = true
	}
	// 姓名和卡照必须均已获权，另核持卡人字段读取权，不开放持卡人编辑。
	ids["bank.holder"] = ids["name"] && p.work.Fields.Matrix.Allows("proxyFill", "bank.holder", false)
	hints, err := entryHints(ctx, tx, p.work.Doc, ids)
	out.Hints = hints
	return err
}

// entryHints 本人和代录页只投影四种可读结论。
func entryHints(ctx context.Context, tx *ent.Tx, d *ent.HcmPerDocket, visible map[string]bool) (map[string]string, error) {
	out := map[string]string{}
	var jobs []per.PhotoRequest
	for key, field := range hintFields {
		photo := "identity.photo"
		if key == "bank.name" || key == "bank.number" || key == "bank.holder" {
			photo = "bank.photo"
		}
		if !visible[photo] || (!visible[key] && key != "identity.expiry") {
			continue
		}
		// 未生成当前比对任务时仍明确提示不可用。
		out[key] = "不可用"
		if j, err := data.CurrentReadingPhoto(d, field, d.EffectiveOn.Format("2006-01-02")); err == nil {
			jobs = append(jobs, j)
		}
	}
	return displayHints(ctx, tx, jobs, out)
}

// displayHints 只取当前版本结论。
func displayHints(ctx context.Context, tx *ent.Tx, jobs []per.PhotoRequest, out map[string]string) (map[string]string, error) {
	results, err := data.EntryPhotoResults(ctx, tx, jobs)
	if err != nil {
		return nil, err
	}
	for key := range out {
		out[key] = hintLabel(results[hintFields[key]])
	}
	return out, nil
}

// hintFields 键与原核验项目保持一致。
var hintFields = map[string]per.PhotoField{"name": per.IDName, "identity.kind": per.IDType, "identity.number": per.IDNumber, "identity.expiry": per.IDExpiry, "bank.name": per.CardBank, "bank.number": per.CardNumber, "bank.holder": per.CardHolder}

// hintLabel 不向本人和代录页透露识别原文或诊断细节。
func hintLabel(v per.PhotoResult) string {
	switch v {
	case per.Same, per.CurrentID:
		return "一致"
	case per.Different, per.ExpiredID:
		return "不一致"
	case per.Unprinted:
		return string(per.Unprinted)
	case per.Obscured:
		return "看不清"
	}
	return "不可用"
}
