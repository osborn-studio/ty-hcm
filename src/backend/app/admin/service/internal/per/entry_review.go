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
