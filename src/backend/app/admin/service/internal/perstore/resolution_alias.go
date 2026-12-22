// 审批使用拟生效和已生效的人员别名，禁止形成多级链或环。
package perstore

import (
	"go-wind-admin/app/admin/service/internal/roles"
	"maps"
	"strings"
)

// ResolutionAliases 建立独立映射，审批期间不改原始历史。
func ResolutionAliases(aliases map[string]string, from, to, kind string) (map[string]string, error) {
	if !validAlias(from) || !validAlias(to) || from == to || !canMap(aliases, from, to, kind) {
		return nil, roles.ErrConflict
	}
	next := map[string]string{}
	maps.Copy(next, aliases)
	// 旧关系必须与申请的处理方向一致。
	if kind == "MERGE" {
		next[from] = to
	} else {
		delete(next, to)
	}
	if !singleRoots(next) {
		return nil, roles.ErrConflict
	}
	return next, nil
}

// canMap 不允许重复合并或反向拆错归属。
func canMap(aliases map[string]string, from, to, kind string) bool {
	switch kind {
	case "MERGE":
		return aliases[from] == "" && aliases[to] == ""
	case "SPLIT":
		return aliases[to] == from && singleRoots(aliases)
	}
	return false
}

// singleRoots 同一保留人允许多个别名，但保留人不能再指向别人。
func singleRoots(aliases map[string]string) bool {
	for k, v := range aliases {
		if !validAlias(k) || !validAlias(v) || aliases[v] != "" {
			return false
		}
	}
	return true
}

// validAlias 只接受已经规范化的人员键。
func validAlias(s string) bool { return s != "" && strings.TrimSpace(s) == s && len([]rune(s)) <= 64 }
