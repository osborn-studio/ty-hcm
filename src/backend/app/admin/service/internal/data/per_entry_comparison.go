// 填写与人工核验共用第 3 批的逐项照片依据。审批必看集合中永远不包括卡照。
package data

import (
	"encoding/json"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
)

// freeze 原登记、发起安排、代录以及本人声明各自保留，不通过改写表单丢弃。
func (v captureValues) freeze(doc *ent.HcmPerDocket, f per.EntryForm, form map[string]json.RawMessage) ([]byte, error) {
	var previous comparisonForm
	if json.Unmarshal(doc.Form, &previous) != nil {
		return nil, roles.ErrConflict
	}
	fields := v.comparisons(f)
	for k, c := range fields {
		c.Generation = previous.Fields[k].Generation + 1
		if c.Generation <= 0 {
			return nil, roles.ErrConflict
		}
		fields[k] = c
	}
	// 姓名和对照值引用交给 0022，身份证交给 0021，手机号只供另行获权读取。
	values := map[string]any{"revision": doc.RevisionID, "originals": f.Proof, "card": f.Photos[0], "cards": f.Photos, "comparisons": fields, "phone": v.phone}
	return mergeCapture(form, values)
}

// mergeCapture 单独序列化已核准的冻结引用，保留原有业务项。
func mergeCapture(form map[string]json.RawMessage, values map[string]any) ([]byte, error) {
	for key, value := range values {
		raw, err := json.Marshal(value)
		if err != nil {
			return nil, errSecret
		}
		form[key] = raw
	}
	return json.Marshal(form)
}

// comparisons 身份证有效期核反面，姓名和号码核正面。持卡人由员工姓名共用同一份依据。
func (v captureValues) comparisons(f per.EntryForm) map[per.PhotoField]Comparison {
	front, back := proofSides(f.Proof)
	fields := map[per.PhotoField]Comparison{
		per.IDName: v.name, per.IDType: {}, per.IDNumber: v.document, per.IDExpiry: {},
		per.CardHolder: v.name, per.CardNumber: v.card, per.CardBank: v.card,
	}
	// 选取核验的这张照片，其他资料页仍保留在整套查阅清单。
	for field, c := range fields {
		switch field {
		case per.IDExpiry:
			c.Asset = back
		case per.IDName, per.IDType, per.IDNumber:
			c.Asset = front
		default:
			c.Asset = f.Photos[0].ID
		}
		fields[field] = c
	}
	return fields
}

// proofSides 合件或资料页以同一张为依据，分件只按真实槽位选取。
func proofSides(set per.OriginalSet) (int64, int64) {
	front, back := set.Files[0].ID, set.Files[0].ID
	for _, file := range set.Files {
		switch file.Category {
		case "ID_FRONT":
			front = file.ID
		case "ID_BACK":
			back = file.ID
		}
	}
	return front, back
}
