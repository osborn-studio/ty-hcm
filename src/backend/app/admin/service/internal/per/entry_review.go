// 本人填写、代录与资料变更按同一张依赖表撤销核验。
package per

import (
	"slices"

	"go-wind-admin/app/admin/service/internal/roles"
)

// EntryReviewItems 入职必核项目和本单已有选交件。
func EntryReviewItems(registration, materials bool) []string {
	items := []string{"name", "phone", "identity.kind", "identity.number", "identity.photo", "identity.expiry", "bank.name", "bank.number", "bank.photo", "bank.holder"}
	if registration {
		items = append(items, "registration")
	}
	if materials {
		items = append(items, "materials")
	}
	return items
}

// EntryReviewFields 返回可直接核权的资料字段源；证件有效期由证件照片派生，不作为独立字段。
func EntryReviewFields(registration, materials bool) []string {
	return slices.DeleteFunc(EntryReviewItems(registration, materials), func(key string) bool { return key == "identity.expiry" })
}

// EntryRecheck 合并重复依赖，返回受影响核验项及是否须重新查重。
func EntryRecheck(fields []string) ([]string, bool, error) {
	if len(fields) == 0 {
		return nil, false, roles.ErrInvalid
	}
	var items []string
	match := false
	for _, field := range fields {
		affected, duplicate := affectedEntry(field)
		if len(affected) == 0 {
			return nil, false, roles.ErrInvalid
		}
		items = append(items, affected...)
		match = match || duplicate
	}
	// 一个字段被多项联动时仍只升级一次。
	slices.Sort(items)
	return slices.Compact(items), match, nil
}

// affectedEntry 姓名同时核对证件、整卡及本人归属，改期只复查有效期。
func affectedEntry(field string) ([]string, bool) {
	id := []string{"name", "identity.kind", "identity.number", "identity.photo", "identity.expiry"}
	card := []string{"bank.name", "bank.number", "bank.photo", "bank.holder"}
	switch field {
	case "name":
		return append(id, card...), true
	case "identity.kind", "identity.number", "identity.photo":
		return id, true
	// 银行卡按完整版本重核，不能只重核卡号。
	case "bank.name", "bank.number", "bank.photo":
		return card, false
	case "phone", "registration", "materials":
		return []string{field}, false
	case "start":
		return []string{"identity.expiry"}, false
	default:
		return nil, false
	}
}

// EntryCorrectionField 补交和异议核实共用可重交原件与本人字段的对应关系。
func EntryCorrectionField(key string) string {
	switch key {
	case "bank.holder":
		return "bank.photo"
	case "identity.expiry":
		return "identity.photo"
	default:
		return key
	}
}

// EntryCorrected 仅实际更正的项及其直接派生项可转待认可。持卡人固定为本人姓名。
func EntryCorrected(item string, changed []string) bool {
	return slices.Contains(changed, EntryCorrectionField(item)) || item == "bank.holder" && slices.Contains(changed, "name")
}

// EntryWritable 发单和切换填写方式都按门店本人填写矩阵确定初始业务范围。
func (m FieldMatrix) EntryWritable() []string {
	fields := []string{"name", "phone", "identity.kind", "identity.number", "identity.photo", "bank.name", "bank.number", "bank.photo", "registration", "materials"}
	var out []string
	for _, field := range fields {
		if m.Allows("selfFill", field, true) {
			out = append(out, field)
		}
	}
	return out
}
