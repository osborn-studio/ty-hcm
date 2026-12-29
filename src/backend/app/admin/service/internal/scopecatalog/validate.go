// 目录各层唯一键和正整数约束。
package scopecatalog

import "strconv"

// catalogKey 是目录数组的企业账套唯一键。
type catalogKey struct {
	tenant uint32 // 企业标识
	book   string // 规范化账套标识
}

// actionKey 是事项的资源动作唯一键。
type actionKey struct {
	resource string // 业务资源
	action   string // 原子动作
}

// conditionKey 是同事项内不可重复的对象完整条件。
type conditionKey struct {
	kind  string // 对象类型
	key   string // 对象键
	group string // 可选工资组
}

// validateCatalogs 在筛选前校验整个文件，防止歧义记录进入结果。
func validateCatalogs(catalogs []Catalog) error {
	seen := make(map[catalogKey]bool)
	// 每条记录都必须独立有效，其他企业的恶意内容也不能被忽略。
	for _, catalog := range catalogs {
		key := catalogKey{tenant: catalog.TenantID, book: catalog.BookID}
		if seen[key] || validateCatalog(catalog) != nil {
			return ErrInvalid
		}
		seen[key] = true
	}
	return nil
}

// validateCatalog 核对企业账套及下属管理人和事项。
func validateCatalog(catalog Catalog) error {
	if catalog.TenantID == 0 || !validBookID(catalog.BookID) || !validText(catalog.Version, 64) {
		return ErrInvalid
	}
	if err := validateManagers(catalog.Managers); err != nil {
		return err
	}
	// 工资组与工作地点各自唯一，旧文件可省略。
	if !validLabels(catalog.PayGroups) || !validLabels(catalog.Worksites) {
		return ErrInvalid
	}
	return validateItems(catalog.Items)
}

// validBookID 只接受无符号、无前导零的 int64 正整数十进制文本。
func validBookID(book string) bool {
	id, err := strconv.ParseInt(book, 10, 64)
	return err == nil && id > 0 && strconv.FormatInt(id, 10) == book
}

// validateManagers 核对账号正整数和企业账套内用户唯一性。
func validateManagers(managers []Manager) error {
	seen := make(map[uint32]bool)
	// 同一账号不可映射到多个管理人员键。
	for _, manager := range managers {
		if manager.UserID == 0 || !validText(manager.PersonKey, 64) || seen[manager.UserID] {
			return ErrInvalid
		}
		seen[manager.UserID] = true
	}
	return nil
}

// validateItems 核对事项标识和资源动作唯一性。
func validateItems(items []Item) error {
	ids, actions := make(map[string]bool), make(map[actionKey]bool)
	// 同一目录中两种事项唯一键均不得重复。
	for _, item := range items {
		action := actionKey{resource: item.Resource, action: item.Action}
		if !validItemFields(item) || ids[item.ID] || actions[action] || validateObjects(item.Objects) != nil {
			return ErrInvalid
		}
		ids[item.ID], actions[action] = true, true
	}
	return nil
}

// validateObjects 核对同事项内对象标识和完整条件唯一性。
func validateObjects(objects []Object) error {
	ids, conditions := make(map[string]bool), make(map[conditionKey]bool)
	// 工资组参与完整条件，避免相同键被拆成歧义授权。
	for _, object := range objects {
		condition := conditionKey{kind: object.Kind, key: object.Key, group: object.Group}
		if !validObjectFields(object) || ids[object.ID] || conditions[condition] {
			return ErrInvalid
		}
		ids[object.ID], conditions[condition] = true, true
	}
	return nil
}

// validLabels 检查编号存在，禁止同类编号重复。
func validLabels(rows []Label) bool {
	seen := map[string]bool{}
	// 同一账套下逐个检查，不覆盖重复项。
	for _, v := range rows {
		if seen[v.ID] || !validText(v.ID, 128) || !validText(v.Name, 128) {
			return false
		}
		seen[v.ID] = true
	}
	return true
}
