// 共用资料须由一份当前完整授权覆盖全部工作。调用方逐动作重算，不复用页面角色。
package per

import (
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// ProfileGrant 是权限层已核一份授权的结果，Works 每项代表已核公司、门店、期间和字段的工作。
type ProfileGrant struct {
	Actor          string            // 实际自然人
	Principal      string            // 被代理人，直接办理时为空
	Member         int64             // 当前成员
	Binding        int64             // 本次绑定
	Epoch          int64             // 绑定代次，已批准后不可缺失
	Delegation     ProfileDelegation // 批准时委托人的绑定及授权
	Action         string            // 完整授权动作
	Authority      string            // 授权版本依据
	Works          []int64           // 实际经办的授权范围
	PrincipalWorks []int64           // 被代理人自己的授权范围
}

// Covers 不能拼接不同角色、成员或代理的局部授权。
func (g ProfileGrant) Covers(action string, works []int64) bool {
	if g.Action != action || action == "" || g.Binding <= 0 || g.Member <= 0 || g.Authority == "" || !independentPerson(g.Actor) {
		return false
	}
	if len(works) == 0 || g.Principal != "" && !independentPerson(g.Principal) {
		return false
	}
	// 每个真实工作分别核双方。
	for _, id := range works {
		if id <= 0 || !slices.Contains(g.Works, id) || g.Principal != "" && !slices.Contains(g.PrincipalWorks, id) {
			return false
		}
	}
	return true
}

// Independent 代理双方均不得是本人、历次经办或其他需排除的自然人。
func (g ProfileGrant) Independent(aliases map[string]string, excluded []string) bool {
	if independentAliases(aliases) != nil || !independentPerson(g.Actor) || len(excluded) == 0 {
		return false
	}
	seen := excludedRoots(aliases, excluded)
	if seen == nil {
		return false
	}
	return g.outsideRoots(aliases, seen)
}

// excludedRoots 归并需要回避的全部自然人。
func excludedRoots(aliases map[string]string, excluded []string) map[string]bool {
	seen := map[string]bool{}
	// 复用审批核定别名链，出现歧义时拒绝。
	for _, key := range excluded {
		root, err := independentKey(key, aliases)
		if err != nil || !independentPerson(key) {
			return nil
		}
		seen[root] = true
	}
	return seen
}

// outsideRoots 直接办理与委托双方均对照核定根。
func (g ProfileGrant) outsideRoots(aliases map[string]string, seen map[string]bool) bool {
	actor, err := independentKey(g.Actor, aliases)
	if err != nil || seen[actor] {
		return false
	}
	if g.Principal == "" {
		return true
	}
	principal, err := independentKey(g.Principal, aliases)
	return err == nil && independentPerson(g.Principal) && !seen[principal] && principal != actor
}

// ProfileText 对资料字段按字符计长，控制符不能靠裁剪首尾变成合法值。
func ProfileText(raw string, limit int) (string, bool) {
	v := strings.TrimSpace(raw)
	return v, v != "" && utf8.ValidString(raw) && strings.IndexFunc(raw, unicode.IsControl) < 0 && utf8.RuneCountInString(v) <= limit
}

// ProfileDigits 只接受十进制文本，不把前导零转为数值。
func ProfileDigits(s string) bool {
	return s != "" && strings.Trim(s, "0123456789") == ""
}
