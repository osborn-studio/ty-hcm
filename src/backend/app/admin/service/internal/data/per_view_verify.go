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
	var form FormContent
	if json.Unmarshal(d.Form, &form) != nil || form.Revision != d.RevisionID {
		return per.OriginalSet{}, errSecret
	}
	if one, ok := singleOriginal(form.Originals, asset, edition); ok {
		return one, nil
	}
	return form.otherOriginal(asset, edition)
}

// otherOriginal 工资卡与登记材料分别按当前槽位和字段引用交付。
func (form FormContent) otherOriginal(asset, edition int64) (per.OriginalSet, error) {
	card := per.OriginalSet{Files: []per.Original{form.Card}}
	if len(form.Cards) > 0 {
		var err error
		card, err = form.cardSet()
		if err != nil {
			return per.OriginalSet{}, err
		}
	}
	if one, ok := singleOriginal(card, asset, edition); ok {
		return one, nil
	}
	// 材料字段必须仍引用原件当前版本。
	for _, file := range form.Pictures {
		if file.ID == asset && file.Edition == edition && form.currentMaterial(file) {
			return singleMaterial(file), nil
		}
	}
	return per.OriginalSet{}, errSecret
}

// singleMaterial 材料核看始终按一件一键交付。
func singleMaterial(file per.Original) per.OriginalSet {
	return per.OriginalSet{Files: []per.Original{file}}
}

// currentMaterial 只识别登记表和其他材料受控引用。
func (form FormContent) currentMaterial(file per.Original) bool {
	name := materialField(file.Category)
	v := form.Fields[name]
	return name != "" && v.Ref == file.ID && v.Edition == file.Edition && file.Secret > 0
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

// EntryFieldOriginal 当前登记表或其他材料字段引用的原件，无原件时返回假。
func EntryFieldOriginal(doc *ent.HcmPerDocket, item string) (per.Original, bool) {
	if doc == nil || len(doc.Form) == 0 || item != "registration" && item != "materials" {
		return per.Original{}, false
	}
	var form FormContent
	if json.Unmarshal(doc.Form, &form) != nil {
		return per.Original{}, false
	}
	value := form.Fields[item]
	if value.Ref <= 0 || value.Edition <= 0 {
		return per.Original{}, false
	}
	// 只认同类别且与字段引用版本一致的原件。
	for _, file := range form.Pictures {
		if materialField(file.Category) == item && form.currentMaterial(file) {
			return file, true
		}
	}
	return per.Original{}, false
}

// EntryMaterialNote 仅确实没有原件的文字资料可以走说明通道，失配、错版都不能降级。
func EntryMaterialNote(doc *ent.HcmPerDocket, item string) bool {
	var f FormContent
	if doc == nil || json.Unmarshal(doc.Form, &f) != nil || f.Fields[item].Ref <= 0 {
		return false
	}
	for _, file := range f.Pictures {
		if materialField(file.Category) == item {
			return false
		}
	}
	return item == "materials" || item == "registration"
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
