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
	j, err := data.CurrentPhoto(doc, field, doc.EffectiveOn.Format(time.DateOnly), "MANUAL")
	if err != nil || j.Generation != run.in.generation {
		return "", roles.ErrConflict
	}
	result, err := data.EntryPhotoResult(run.ctx, run.tx, j)
	if err != nil {
		return "", roles.ErrConflict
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
	case result == per.ExpiredID && field == per.IDExpiry:
		return "EXPIRED", nil
	case result == per.Different && field != per.IDExpiry:
		return "DIFFERENCE", nil
	case result == per.Same && field != per.IDExpiry || result == per.CurrentID && field == per.IDExpiry:
		return "MATCH", nil
	}
	return "", roles.ErrConflict
}
