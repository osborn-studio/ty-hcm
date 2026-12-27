// 核验原件只按当前办理稿取单件，不开放同集其他文件或历史版本。
package data

import (
	"encoding/json"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/per"
)

// VerifyOriginal 重建当前办理稿的单件原件，件版不一致时按拒绝处理。
func VerifyOriginal(d *ent.HcmPerDocket, asset, edition int64) (per.OriginalSet, error) {
	if d == nil || len(d.Form) == 0 || asset <= 0 || edition <= 0 {
		return per.OriginalSet{}, errSecret
	}
	var form struct {
		Originals per.OriginalSet `json:"originals"` // 身份证及他证必看件
		Card      per.Original    `json:"card"`      // 单张工资卡原件
		Revision  int64           `json:"revision"`  // 表单所属修订
	}
	if json.Unmarshal(d.Form, &form) != nil || form.Revision != d.RevisionID {
		return per.OriginalSet{}, errSecret
	}
	if one, ok := singleOriginal(form.Originals, asset, edition); ok {
		return one, nil
	}
	// 工资卡在办理稿中是单件，按同一件版要求交付。
	card := per.OriginalSet{Files: []per.Original{form.Card}}
	if one, ok := singleOriginal(card, asset, edition); ok {
		return one, nil
	}
	return per.OriginalSet{}, errSecret
}

// singleOriginal 只放行本次点名的一件，其余同集文件不得顺带交付。
func singleOriginal(set per.OriginalSet, asset, edition int64) (per.OriginalSet, bool) {
	for _, f := range set.Files {
		if f.ID == asset && f.Edition == edition && f.Category != "" && f.Secret > 0 {
			return per.OriginalSet{Document: set.Document, Confirmed: set.Confirmed, Other: set.Other, Files: []per.Original{f}}, true
		}
	}
	return per.OriginalSet{}, false
}

// ArrivalRecheckStage 待到岗及日期改动阶段开放证件查看，只服务改期有效期重核。
func ArrivalRecheckStage(stage string) bool {
	switch stage {
	case "ARRIVAL", "ARRIVAL_PLAN", "DATE_APPROVING", "DATE_PENDING", "DATE_BLOCKED", "DATE_APPROVED",
		"DATE_RETURNED", "DATE_WITHDRAWN", "DATE_STOPPED":
		return true
	}
	return false
}
