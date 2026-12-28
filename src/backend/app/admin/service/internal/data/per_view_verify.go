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
		Originals per.OriginalSet         `json:"originals"` // 身份证及他证必看件
		Cards     []per.Original          `json:"cards"`     // 同一银行卡的各页
		Card      per.Original            `json:"card"`      // 单张工资卡原件
		Pictures  map[string]per.Original `json:"pictures"`  // 登记表和其他材料原件
		Fields    map[string]FormValue    `json:"fields"`    // 各字段当前受控引用
		Revision  int64                   `json:"revision"`  // 表单所属修订
	}
	if json.Unmarshal(d.Form, &form) != nil || form.Revision != d.RevisionID {
		return per.OriginalSet{}, errSecret
	}
	if one, ok := singleOriginal(form.Originals, asset, edition); ok {
		return one, nil
	}
	// 工资卡在办理稿中是单件，按同一件版要求交付。
	card := per.OriginalSet{Files: []per.Original{form.Card}}
	if len(form.Cards) > 0 {
		card, err := EntryPhotoSet(d, "bank.photo")
		if err != nil {
			return per.OriginalSet{}, err
		}
		if one, ok := singleOriginal(card, asset, edition); ok {
			return one, nil
		}
	}
	if one, ok := singleOriginal(card, asset, edition); ok {
		return one, nil
	}
	// 登记表和其他材料按各自槽位单件交付，不复用其他槽位原件。
	for _, file := range form.Pictures {
		if file.Category != per.CategoryEntryForm && file.Category != per.CategoryOther {
			continue
		}
		// 只有当前字段仍引用该原件版本时才能打开，旧材料不随槽位残留。
		value := form.Fields[materialField(file.Category)]
		if value.Ref != file.ID || value.Edition != file.Edition {
			continue
		}
		if one, ok := singleOriginal(per.OriginalSet{Files: []per.Original{file}}, asset, edition); ok {
			return one, nil
		}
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

// EntryFieldOriginal 当前登记表或其他材料字段引用的原件，无原件时返回假。
func EntryFieldOriginal(doc *ent.HcmPerDocket, item string) (per.Original, bool) {
	if doc == nil || len(doc.Form) == 0 || item != "registration" && item != "materials" {
		return per.Original{}, false
	}
	var form struct {
		Fields   map[string]FormValue    `json:"fields"`   // 字段当前引用
		Pictures map[string]per.Original `json:"pictures"` // 上传槽位原件
	}
	if json.Unmarshal(doc.Form, &form) != nil {
		return per.Original{}, false
	}
	value := form.Fields[item]
	if value.Ref <= 0 || value.Edition <= 0 {
		return per.Original{}, false
	}
	category := per.CategoryEntryForm
	if item == "materials" {
		category = per.CategoryOther
	}
	// 只认同类别且与字段引用版本一致的原件。
	for _, file := range form.Pictures {
		if file.Category == category && file.ID == value.Ref && file.Edition == value.Edition && file.Secret > 0 {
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
