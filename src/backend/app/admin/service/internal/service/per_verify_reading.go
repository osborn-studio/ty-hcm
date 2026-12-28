// 入职照片核验把锁内真实比对结果转换为逐项核验规则。
package service

import (
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
	"time"
)

// recognition 仅照片比对项有机器读数，其他项目使用人工核实证据。
func (run itemApply) recognition() (string, error) {
	field, ok := directory.VerifyPhotoField(run.in.item)
	if !ok {
		return "MANUAL", nil
	}
	doc := run.work.Doc
	if doc.EffectiveOn == nil {
		return "", roles.ErrConflict
	}
	// 依据由锁内现行表单和当前入职日共同生成。
	j, err := data.CurrentPhoto(doc, field, doc.EffectiveOn.Format(time.DateOnly), "MANUAL")
	if err != nil || j.Generation != run.in.generation {
		return "", roles.ErrConflict
	}
	result, err := data.EntryPhotoResult(run.ctx, run.tx, j)
	if err != nil {
		return "", roles.ErrConflict
	}
	// 与原识别流程共用人工例外规则，退回另由逐项入口校验原因。
	if run.in.pass && run.in.photoDecision(field, result).Validate(per.PhotoHint{Field: field, Result: result}) != nil {
		return "", roles.ErrInvalid
	}
	return checkReading(field, result)
}

// checkReading 异常说明依据比对类型决定，未知组合不作为人工通过。
func checkReading(field per.PhotoField, result per.PhotoResult) (string, error) {
	switch {
	case result == per.NoReading:
		return "MANUAL", nil
	case result == per.Obscured:
		return "BLURRED", nil
	case result == per.Unprinted && field == per.CardHolder:
		return "UNNAMED", nil
	// 证件有效期有独立的当前及过期结果。
	case result == per.ExpiredID && field == per.IDExpiry:
		return "EXPIRED", nil
	case result == per.Different && field != per.IDExpiry:
		return "DIFFERENCE", nil
	case result == per.Same && field != per.IDExpiry || result == per.CurrentID && field == per.IDExpiry:
		return "MATCH", nil
	}
	return "", roles.ErrConflict
}

// photoDecision 有差异时只有经核实属于本人且说明误读才能通过，真实异人卡始终退回。
func (in itemInput) photoDecision(field per.PhotoField, result per.PhotoResult) per.PhotoDecision {
	choice := per.PhotoDecision{Checked: in.verified, Choice: "PASS", Reason: in.note}
	if field == per.CardHolder && in.ownerConfirmed && !in.otherOwner {
		choice.Owner = "CONTACTED"
		if result == per.Different {
			choice.Owner = "MISREAD"
		}
	}
	return choice
}
