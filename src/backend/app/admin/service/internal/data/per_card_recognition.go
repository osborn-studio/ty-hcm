// 换卡单沿用 0022 的识别任务、锁和回写，本文件只补换卡来源的判断与日期适配。
package data

import (
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	"go-wind-admin/app/admin/service/internal/data/ent/predicate"
)

// recognitionDocketQuery 一页内同时读取仍在办理的入职稿和已归单待核的换卡稿。
func recognitionDocketQuery(afterID int64) predicate.HcmPerDocket {
	return d.And(d.Or(
		d.And(d.Kind("ENTRY"), d.StageIn("FILL", "SUPPLEMENT", "VERIFY", "RETURNED"), d.EffectiveOnNotNil()),
		d.And(d.Kind("CARD"), d.Stage("CARD")),
	), d.IDGT(afterID))
}

// recognitionActive 只有同一企业账套、原单且仍是草稿的对应表单才派生识别任务。
func recognitionActive(doc *ent.HcmPerDocket, rev *ent.HcmRevision) bool {
	if doc == nil || rev == nil || rev.TenantID != doc.TenantID || rev.BookID != doc.BookID || rev.CaseID != doc.CaseID ||
		rev.ApprovalState != "DRAFT" {
		return false
	}
	switch doc.Kind {
	case "ENTRY":
		return rev.FormKey == "entry"
	case "CARD":
		return rev.FormKey == "card" && doc.Stage == "CARD"
	}
	return false
}

// recognitionFormKey 返回办理稿类型对应的修订表单键，未知类别拒绝。
func recognitionFormKey(doc *ent.HcmPerDocket) string {
	if doc == nil {
		return ""
	}
	switch doc.Kind {
	case "ENTRY":
		return "entry"
	case "CARD":
		return "card"
	}
	return ""
}

// recognitionOwnerDocStage 认可入职填写步骤或换卡待核步骤，其他阶段不生成识别任务。
func recognitionOwnerDocStage(doc *ent.HcmPerDocket) bool {
	if doc == nil || doc.OwnerBindingID <= 0 || doc.OwnerMember <= 0 {
		return false
	}
	switch doc.Kind {
	case "ENTRY":
		return recognitionStage(doc.Stage) && doc.EffectiveOn != nil
	case "CARD":
		return doc.Stage == "CARD"
	}
	return false
}

// recognitionRevisionMatches 锁内复核草稿修订仍是当前原单的对应表单。
func recognitionRevisionMatches(doc *ent.HcmPerDocket, rev *ent.HcmRevision) bool {
	if doc == nil || rev == nil || rev.TenantID != doc.TenantID || rev.BookID != doc.BookID || rev.CaseID != doc.CaseID ||
		rev.FormKey != recognitionFormKey(doc) || rev.ApprovalState != "DRAFT" {
		return false
	}
	return doc.Kind != "CARD" || doc.Stage == "CARD"
}

// recognitionDay 到岗日只用于入职证件有效期；换卡单没有到岗日约束。
func recognitionDay(doc *ent.HcmPerDocket) string {
	if doc == nil || doc.EffectiveOn == nil {
		return ""
	}
	return doc.EffectiveOn.Format(time.DateOnly)
}
