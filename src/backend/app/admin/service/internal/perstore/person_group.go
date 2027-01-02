// 同一自然人的全部标识，供关联查重和双人核对使用。
package perstore

// PersonGroup 返回与给定标识同属一名自然人的保留档和历次归并档标识。映射须来自 PersonnelAliases，成环时只认自己。
func PersonGroup(key string, aliases map[string]string) []string {
	root := PolicyPerson(key, aliases)
	// 没有标识或无法核实最终身份的，不与任何人归为同一人。
	if key == "" || root == "" {
		return []string{key}
	}
	out := []string{root}
	for alias := range aliases {
		if PolicyPerson(alias, aliases) == root {
			out = append(out, alias)
		}
	}
	return out
}
